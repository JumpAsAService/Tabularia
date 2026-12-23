package api

// An installation follows a branch (docs/specs/flow-git-follow.md): the flows' files at the
// branch's tip are published here, by themselves; a file that leaves the branch sends its flow to
// the trash; the flows that come from Git are read-only. The loop is flow_git_loop's, in «follow»
// mode, under the same advisory lock.

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	gopath "path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/copynames"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowgit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/openlineage"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

const (
	gitFollowEvery  = time.Minute
	gitFollowPasses = 5 // a flow that names another flow of the same commit finds it on a later pass
	gitWebhookMax   = 25 << 20
	// a wake reads the branch at most this often: a burst of pushes (every branch of the
	// repository sends one) is one read, the wakes in between are taken by it
	gitWakeGap = 10 * time.Second
	// the webhooks checked at once; the others are answered 429 (the branch is read every minute
	// anyway, so a refused call loses nothing)
	gitWebhookSlots = 4
	gitActorLabel   = "Git"
)

func init() {
	register("flow_git_follow", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/admin/git/follow", Handler: adminRole(d, "/admin/git/follow", false, getGitFollow(d))},
			{Method: http.MethodPut, Pattern: "/admin/git/map", Handler: adminRole(d, "/admin/git/map", true, putGitMap(d))},
			{Method: http.MethodPost, Pattern: "/admin/git/sync", Handler: adminRole(d, "/admin/git/sync", true, gitSync(d))},
			{Method: http.MethodPost, Pattern: "/admin/git/webhook-secret",
				Handler: adminRole(d, "/admin/git/webhook-secret", true, gitWebhookSecret(d))},
			// no session: the Git server calls it, signed with the secret
			{Method: http.MethodPost, Pattern: "/git/webhook", Handler: http.HandlerFunc(gitWebhook(d))},
		}
	})
}

// gitFollowReset forgets what was followed, in the settings' transaction: the flows that came
// from Git become ordinary ones (the new place's files adopt them again by their names).
func gitFollowReset(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `UPDATE flows SET git_managed = false WHERE git_managed`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM git_follow_files`); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE git_settings SET follow_commit = NULL, follow_read_at = NULL, follow_checked_at = NULL,
		follow_wake_at = NULL, last_error = NULL, last_error_at = NULL WHERE id = 1`)
	return err
}

// gitManagedRefused refuses a change to a flow that comes from the followed branch: only a commit
// there changes it.
func (q *request) gitManagedRefused(f *flowRow) bool {
	if f == nil || !f.GitManaged {
		return false
	}
	branch := ""
	if s, err := readGit(q.ctx, q.d.DB); err == nil {
		branch = fmt.Sprintf(" (branch «%s»)", s.Branch)
	}
	q.refuse(http.StatusConflict, fmt.Sprintf("This flow comes from Git%s: change it in the repository, with a commit", branch))
	return true
}

// ── the loop ─────────────────────────────────────────────────────────────────────────────────

// followRound reads the branch when it is time (every minute, or soon after a wake), takes in
// its files, and applies what waits. The caller holds the loop's advisory lock.
func followRound(ctx context.Context, d *Deps, conn *pgxpool.Conn, s *gitSettings, now time.Time) error {
	// the database's clock, as follow_checked_at and the webhook's wake are (the pods' may differ)
	var dbNow time.Time
	if err := conn.QueryRow(ctx, `SELECT timezone('utc', clock_timestamp())`).Scan(&dbNow); err != nil {
		return err
	}
	if !followDue(s, dbNow) {
		return nil
	}
	// the database's clock, as the webhook's wake is (the pods' clocks may differ)
	if _, err := conn.Exec(ctx, `UPDATE git_settings SET follow_checked_at = timezone('utc', clock_timestamp()) WHERE id = 1`); err != nil {
		return err
	}
	rem, err := remoteOf(d, s)
	if err != nil {
		return followFailed(ctx, conn, now, err)
	}
	cctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	head, _, err := flowgit.Check(cctx, rem)
	if err != nil {
		return followFailed(ctx, conn, now, err)
	}
	if head == "" {
		return followFailed(ctx, conn, now, fmt.Errorf("the branch «%s» is not in the repository yet: there is nothing to follow", s.Branch))
	}
	if (s.FollowCommit == nil || *s.FollowCommit != head) && followRetryDue(s, head, dbNow) {
		snap, err := flowgit.Files(cctx, rem, s.Folder, gitFileExt)
		if errors.Is(err, flowgit.ErrNoFolder) {
			err = fmt.Errorf("the folder «%s» is not on the branch «%s» at %s: nothing is applied, and no flow is sent to the trash",
				s.Folder, s.Branch, head[:min(len(head), 10)])
		}
		if err == nil {
			err = followSync(ctx, d, s, snap, now)
		}
		followTriedHead(s, head, dbNow, err)
		if err != nil {
			return followFailed(ctx, conn, now, err)
		}
	}
	if err := followApply(ctx, d, now); err != nil {
		return followFailed(ctx, conn, now, err)
	}
	_, err = conn.Exec(ctx, `UPDATE git_settings SET last_error = NULL, last_error_at = NULL WHERE id = 1`)
	return err
}

// followDue says whether it is time to read the branch: a minute after the last reading, or
// after a wake that came since, but not sooner than gitWakeGap after it.
func followDue(s *gitSettings, dbNow time.Time) bool {
	if s.FollowCheckedAt == nil || !dbNow.Before(s.FollowCheckedAt.Add(gitFollowEvery)) {
		return true
	}
	return s.FollowWakeAt != nil && !s.FollowWakeAt.Before(*s.FollowCheckedAt) &&
		!dbNow.Before(s.FollowCheckedAt.Add(gitWakeGap))
}

// followTried is the branch's tip this process could not take in, and when: the same tip is not
// cloned again every minute (a large repository, a folder missing), but after a wait that grows
// to half an hour, or sooner when someone asks (a wake: the webhook, «Sync now», the map) but
// not more than once a minute: the webhooks of a busy repository's other branches do not clone
// the same tip again and again.
var followTried struct {
	sync.Mutex
	key string
	at  time.Time
	n   int
}

func followKey(s *gitSettings, head string) string {
	return s.URL + "\x00" + s.Branch + "\x00" + s.Folder + "\x00" + head
}

func followRetryDue(s *gitSettings, head string, now time.Time) bool {
	followTried.Lock()
	defer followTried.Unlock()
	if followTried.key != followKey(s, head) {
		return true
	}
	if s.FollowWakeAt != nil && s.FollowWakeAt.After(followTried.at) && !now.Before(followTried.at.Add(gitFollowEvery)) {
		return true
	}
	wait := gitFollowEvery << min(followTried.n, 5)
	if wait > 30*time.Minute {
		wait = 30 * time.Minute
	}
	return !now.Before(followTried.at.Add(wait))
}

func followTriedHead(s *gitSettings, head string, now time.Time, err error) {
	followTried.Lock()
	defer followTried.Unlock()
	if err == nil {
		followTried.key, followTried.n = "", 0
		return
	}
	if k := followKey(s, head); followTried.key == k {
		followTried.n++
	} else {
		followTried.key, followTried.n = k, 0
	}
	followTried.at = now
}

func followFailed(ctx context.Context, conn *pgxpool.Conn, now time.Time, cause error) error {
	why := scClip(flowgit.Explain(cause).Error(), 1000)
	if _, err := conn.Exec(context.WithoutCancel(ctx), `UPDATE git_settings SET last_error = $1, last_error_at = $2 WHERE id = 1`,
		why, now); err != nil {
		return err
	}
	return cause
}

// followActor is who the loop works as: the administrator who saved the settings (the flows it
// makes are theirs, the folders it makes too). The audit names Git.
func followActor(ctx context.Context, d *Deps, s *gitSettings) (*request, error) {
	var u *auth.User
	var err error
	if s.UpdatedBy != nil {
		if u, err = loadUser(ctx, d.DB, *s.UpdatedBy); err != nil {
			return nil, err
		}
	}
	if u != nil && u.IsActive {
		if admin, err := perm.For(d.DB, u).IsAdmin(ctx); err != nil {
			return nil, err
		} else if admin {
			return d.jobRequest(ctx, u), nil
		}
	}
	return nil, errors.New("the administrator who saved the Git settings is no longer one: an administrator saves them again")
}

type followRow struct {
	id              int64
	path            string
	blob            string
	content         string
	flowID          *int64
	commit, subject *string
	problem         *string // why the file cannot be read, kept as its error
}

// origin is where a file was written: the installation (exported_from.installation, "" in a
// file that does not say) and the flow's id there (exported_from.flow_id).
type origin struct{ inst, id string }

func (o origin) known() bool { return o.id != "" }

// key is the origin as a map's key: an id is an installation's own (two installations' flow 5
// are two flows).
func (o origin) key() string { return o.inst + "\x00" + o.id }

// fileOrigin is where a file was written; the zero origin when the file does not say.
func fileOrigin(content string) origin {
	var head struct {
		ExportedFrom map[string]any `json:"exported_from"`
	}
	if json.Unmarshal([]byte(content), &head) != nil {
		return origin{}
	}
	o := origin{}
	o.id, _ = head.ExportedFrom["flow_id"].(string)
	o.inst, _ = head.ExportedFrom["installation"].(string)
	return o
}

// followSync takes in the tip's files: a new or changed file waits to be applied; a file gone
// sends its flow to the trash, unless a new file comes from the same flow (it was renamed or
// moved where it was written: the same flow follows its file).
func followSync(ctx context.Context, d *Deps, s *gitSettings, snap *flowgit.Snapshot, now time.Time) error {
	q, err := followActor(ctx, d, s)
	if err != nil {
		return err
	}
	type trashed struct {
		f    *flowRow
		path string
	}
	var gone []trashed
	err = pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
		if err := gitQueueLocked(ctx, tx); err != nil {
			return err
		}
		cur, err := readGitForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		if !cur.follows() || cur.URL != s.URL || cur.Branch != s.Branch || cur.Folder != s.Folder {
			return nil // the settings changed meanwhile: the next round reads the new place
		}
		rows, err := tx.Query(ctx, `SELECT id, path, blob, content, flow_id, commit, subject, error FROM git_follow_files
			ORDER BY path FOR UPDATE`)
		if err != nil {
			return err
		}
		known := map[string]*followRow{}
		for rows.Next() {
			var r followRow
			if err := rows.Scan(&r.id, &r.path, &r.blob, &r.content, &r.flowID, &r.commit, &r.subject, &r.problem); err != nil {
				rows.Close()
				return err
			}
			known[r.path] = &r
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// the flows whose file is gone, or whose path now holds another flow's file (it came from
		// another flow where it was written): by the id they had there, so that a file that
		// moved finds its flow; what no file finds goes to the trash
		var leaving []*followRow
		replaced := map[string]bool{}
		byOrigin := map[string]*followRow{}
		// files written before files named their installation: known by the id alone
		byOldID := map[string]*followRow{}
		for p, r := range known {
			f, still := snap.Files[p]
			switch {
			case !still:
				leaving = append(leaving, r)
			case r.blob != f.Blob && r.flowID != nil:
				// another flow's file only when the same installation says so: written by
				// another one (development rebuilt, its flows imported again), the path is the
				// same flow, and its schedule and history stay
				was, is := fileOrigin(r.content), fileOrigin(string(f.Content))
				if !was.known() || !is.known() || was.inst != is.inst || was.id == is.id {
					continue
				}
				replaced[p] = true
				leaving = append(leaving, r)
			default:
				continue
			}
			if o := fileOrigin(r.content); o.known() && r.flowID != nil {
				byOrigin[o.key()] = r
				if o.inst == "" {
					byOldID[o.id] = r
				}
			}
		}
		paths := make([]string, 0, len(snap.Files))
		for p := range snap.Files {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		taken := map[int64]bool{}
		for _, p := range paths {
			f := snap.Files[p]
			problem := nilIfBlank(f.Problem)
			r, ok := known[p]
			if ok && !replaced[p] {
				if r.blob != f.Blob {
					if _, err := tx.Exec(ctx, `UPDATE git_follow_files SET blob = $2, content = $3, updated_at = $4, commit = $5,
						subject = $6, error = $7, missing = NULL WHERE id = $1`,
						r.id, f.Blob, string(f.Content), now, snap.Commit, snap.Subject, problem); err != nil {
						return err
					}
				}
				continue
			}
			var flowID *int64
			if o := fileOrigin(string(f.Content)); o.known() {
				v := byOrigin[o.key()]
				if v == nil {
					v = byOldID[o.id]
				}
				if v != nil && !taken[*v.flowID] {
					flowID, taken[*v.flowID] = v.flowID, true
				}
			}
			if ok { // the path holds another flow's file now: it starts again, with that flow
				if _, err := tx.Exec(ctx, `UPDATE git_follow_files SET blob = $2, content = $3, updated_at = $4, commit = $5,
					subject = $6, error = $7, missing = NULL, flow_id = $8, applied_blob = NULL, applied_at = NULL WHERE id = $1`,
					r.id, f.Blob, string(f.Content), now, snap.Commit, snap.Subject, problem, flowID); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO git_follow_files (path, blob, content, flow_id, updated_at, commit, subject, error)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, p, f.Blob, string(f.Content), flowID, now, snap.Commit, snap.Subject, problem); err != nil {
				return err
			}
		}
		for _, r := range leaving {
			if !replaced[r.path] {
				if _, err := tx.Exec(ctx, `DELETE FROM git_follow_files WHERE id = $1`, r.id); err != nil {
					return err
				}
			}
			if r.flowID == nil || taken[*r.flowID] {
				continue
			}
			f, err := scanFlow(tx.QueryRow(ctx, `SELECT `+flowColumns+` FROM flows WHERE id = $1 AND git_managed FOR UPDATE`, *r.flowID))
			if err != nil {
				return err
			}
			if f == nil {
				continue
			}
			if err := q.trashFlowTx(tx, nil, f); err != nil {
				return err
			}
			gone = append(gone, trashed{f, r.path})
		}
		_, err = tx.Exec(ctx, `UPDATE git_settings SET follow_commit = $1, follow_read_at = $2 WHERE id = 1`, snap.Commit, now)
		return err
	})
	if err != nil {
		return err
	}
	for _, g := range gone {
		audit.Record(ctx, d.DB, d.Log, audit.Event{ActorLabel: gitActorLabel, Action: "flow.delete", TargetType: strp("flow"),
			TargetID: &g.f.ID, TargetLabel: &g.f.Name, Detail: pyjson.Object{{Key: "git_path", Value: g.path},
				{Key: "git_commit", Value: snap.Commit}}})
	}
	return nil
}

// followApply applies every file not applied yet, each in its own transaction, in passes.
func followApply(ctx context.Context, d *Deps, now time.Time) error {
	s, err := readGit(ctx, d.DB)
	if err != nil || !s.follows() || s.FollowCommit == nil {
		return err
	}
	// a flow made from a file and gone since (its folder deleted, say) is made again: the branch
	// says what is here
	if _, err := d.DB.Exec(ctx, `UPDATE git_follow_files SET applied_blob = NULL, flow_id = NULL WHERE flow_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM flows WHERE flows.id = git_follow_files.flow_id)`); err != nil {
		return err
	}
	rows, err := d.DB.Query(ctx, `SELECT id, path, blob, content, flow_id, commit, subject, error FROM git_follow_files
		WHERE applied_blob IS DISTINCT FROM blob ORDER BY path`)
	if err != nil {
		return err
	}
	var waiting []*followRow
	for rows.Next() {
		var r followRow
		if err := rows.Scan(&r.id, &r.path, &r.blob, &r.content, &r.flowID, &r.commit, &r.subject, &r.problem); err != nil {
			rows.Close()
			return err
		}
		waiting = append(waiting, &r)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(waiting) == 0 {
		return err
	}
	q, err := followActor(ctx, d, s)
	if err != nil {
		return err
	}
	mapped, err := q.gitReferenceMap()
	if err != nil {
		return err
	}
	print, err := gitMapPrint(ctx, d.DB)
	if err != nil {
		return err
	}
	var failed error
	for pass := 0; pass < gitFollowPasses && len(waiting) > 0; pass++ {
		// read again at each pass: a flow the previous pass made is a candidate now
		cat, err := q.gitCatalog()
		if err != nil {
			return err
		}
		// the flows the files waiting make: a reference to one is not matched by its name to
		// another flow before it is made (a commit adding a flow and one that runs it)
		pending := map[string]int64{}
		for _, r := range waiting {
			if k := followFlowKey(s, r); k != "" {
				pending[k] = r.id
			}
		}
		var next []*followRow
		for _, r := range waiting {
			applied, err := q.followApplyFile(s, r, now, cat, mapped, print, pending)
			if err != nil {
				if ctx.Err() != nil {
					return err
				}
				// kept on the file; the others go on
				if _, serr := q.stopFile(r, "Not applied: "+err.Error(), nil); serr != nil {
					return err
				}
				if failed == nil {
					failed = fmt.Errorf("«%s»: %w", r.path, err)
				}
				continue
			}
			if !applied {
				next = append(next, r)
			}
		}
		if len(next) == len(waiting) {
			break // no progress: what stops them is not another file
		}
		waiting = next
	}
	return failed
}

// followFlowKey is the flow a waiting file makes, as a map's key; "" when it cannot be read.
func followFlowKey(s *gitSettings, r *followRow) string {
	var head struct {
		Flow struct {
			Name string `json:"name"`
		} `json:"flow"`
	}
	if r.content == "" || json.Unmarshal([]byte(r.content), &head) != nil {
		return ""
	}
	name := strings.TrimSpace(head.Flow.Name)
	if name == "" {
		name = strings.TrimSuffix(gopath.Base(r.path), gitFileExt)
	}
	folders := followFolders(s.Folder, r.path)
	if len(folders) == 0 {
		return ""
	}
	return gitMapKey("flow", name, folders)
}

// gitMapPrint is the map as it is now, to see it did not change while a file was applied.
func gitMapPrint(ctx context.Context, db pgxQuerier) (string, error) {
	var print string
	err := db.QueryRow(ctx, `SELECT coalesce(md5(string_agg(kind || '|' || name || '|' || folder || '|' || target_id, ';'
		ORDER BY kind, name, folder)), '') FROM git_reference_map`).Scan(&print)
	return print, err
}

// stopFile keeps why a file is not applied (and what it names that is not here), written only
// when it changed: the files waiting are tried every round.
func (q *request) stopFile(r *followRow, why string, missing []FollowMissing) (bool, error) {
	var m any
	if len(missing) > 0 {
		b, _ := json.Marshal(missing)
		m = string(b)
	}
	_, err := q.d.DB.Exec(q.ctx, `UPDATE git_follow_files SET error = $2, missing = $3 WHERE id = $1 AND blob = $4
		AND (error IS DISTINCT FROM $2 OR missing IS DISTINCT FROM $3)`, r.id, scClip(why, 1000), m, r.blob)
	return false, err
}

// FollowMissing is a reference of a followed file not matched here.
type FollowMissing struct {
	Kind   string   `json:"kind"`
	Name   string   `json:"name"`
	Folder []string `json:"folder" openapi:"nullable"`
	Type   string   `json:"type,omitempty"`
	Note   string   `json:"note,omitempty"`
}

// gitMapKey is a reference's key in the map: its kind, its name, its folder path.
func gitMapKey(kind, name string, folder []string) string {
	if folder == nil {
		folder = []string{}
	}
	b, _ := json.Marshal(folder)
	return kind + "\x00" + name + "\x00" + string(b)
}

func folderJSON(folder []string) string {
	if folder == nil {
		folder = []string{}
	}
	b, _ := json.Marshal(folder)
	return string(b)
}

// followFolders is the flow's folder path, from its file's path under the repository's folder.
func followFolders(root, p string) []string {
	rel := strings.TrimPrefix(p, strings.Trim(root, "/")+"/")
	dir := gopath.Dir(rel)
	if dir == "." || dir == "" {
		return nil
	}
	return strings.Split(dir, "/")
}

// errFollowStale rolls back an application whose file or settings changed meanwhile: the next
// round applies what is there then.
var errFollowStale = errors.New("the followed file or the settings changed meanwhile")

// followApplyFile applies one file: its references matched (the map first), its flow found
// (the one it made, or one of that name in that folder not from Git) or made, its definition
// made the draft and the published version, in one transaction that checks the settings and the
// file are still the ones read. false with the reason kept on the file when it cannot be applied;
// an error only for what is not the file's (the database).
func (q *request) followApplyFile(s *gitSettings, r *followRow, now time.Time, cat *flowCatalog, mapped map[string]int64,
	mapPrint string, pending map[string]int64) (bool, error) {
	ctx := q.ctx
	stop := func(why string, missing []FollowMissing) (bool, error) { return q.stopFile(r, why, missing) }
	if r.content == "" {
		if r.problem != nil && *r.problem != "" {
			return stop(*r.problem, nil)
		}
		return stop("The file is empty: it is not a flow's file", nil)
	}
	file, ref := checkFlowFile([]byte(r.content))
	if ref != nil {
		return stop(ref.Detail, nil)
	}
	flow := file["flow"].(map[string]any)
	def := flow["definition"]
	name, _ := flow["name"].(string)
	if name = strings.TrimSpace(name); name == "" {
		name = strings.TrimSuffix(gopath.Base(r.path), gitFileExt)
	}
	if ref := checkFlowName(name); ref != nil {
		return stop(ref.Detail, nil)
	}
	folders := followFolders(s.Folder, r.path)
	if len(folders) == 0 {
		return stop("A flow's file is in a folder under the repository's folder: this one is at its top", nil)
	}
	// a reference the file names without a name (an object gone where it was written, or a file
	// written by hand) is never matched by its number: ids of two installations say nothing of
	// each other. Only the map may say what stands for it, by the reference itself
	first := func(label FlowFileRef, cands []catObj) (*catObj, string) {
		id, ok := mapped[gitMapKey(label.Kind, derefOr(label.Name, label.Ref), label.Folder)]
		if ok {
			for i := range cands {
				if cands[i].ID == id {
					return &cands[i], "map"
				}
			}
		}
		if label.Name == nil {
			return &catObj{ID: -1}, "unmatched"
		}
		// by its name in a folder of the same path, or the only one of its name: never by its id,
		// which says nothing of an object of another installation
		var named []*catObj
		for i := range cands {
			if cands[i].Name != *label.Name {
				continue
			}
			if sameFolder(cands[i].Folder, label.Folder) {
				return &cands[i], "path"
			}
			named = append(named, &cands[i])
		}
		// a flow another file waiting makes there: that one, once made, not another of its name
		if id, ok := pending[gitMapKey(label.Kind, *label.Name, label.Folder)]; ok && id != r.id {
			return &catObj{ID: -1}, "unmatched"
		}
		if len(named) == 1 {
			return named[0], "name"
		}
		return &catObj{ID: -1}, "unmatched"
	}
	plan, byRef, err := q.planWith(cat, file, def, first)
	if err != nil {
		return false, err
	}
	if len(plan.Uploads) > 0 {
		return stop(fmt.Sprintf("The flow reads an uploaded file («%s»), which does not travel in Git: make it a datasource "+
			"where the flow is written, and publish it again", plan.Uploads[0]), nil)
	}
	var missing []FollowMissing
	chosen := map[string]*catObj{}
	for key, pr := range byRef {
		if pr.Match != nil && pr.How != "unmatched" {
			chosen[key] = pr.Match
		}
	}
	for _, pr := range plan.References {
		if pr.Match == nil || pr.How == "unmatched" {
			m := FollowMissing{Kind: pr.Kind, Name: derefOr(pr.Name, pr.Ref), Folder: pr.Folder, Type: pr.Type, Note: pr.Note}
			if m.Folder == nil {
				m.Folder = []string{}
			}
			missing = append(missing, m)
		}
	}
	if len(missing) > 0 {
		return stop(fmt.Sprintf("%d object(s) it names are not in this installation: choose what stands for them", len(missing)), missing)
	}
	if err := q.rewrite(def, chosen, byRef); err != nil {
		return false, err
	}
	raw, err := json.Marshal(def)
	if err != nil {
		return false, err
	}
	definition := string(raw)

	// the flow: the one this file made, or one of that name in that folder not from Git
	folderID, err := q.findFolder(folders)
	if err != nil {
		return false, err
	}
	var f *flowRow
	how := "updated"
	if r.flowID != nil {
		if f, err = q.reread(*r.flowID); err != nil {
			return false, err
		}
		if f != nil && !f.GitManaged {
			f = nil // it left Git meanwhile: adopted again below, by its name
		}
	}
	if f == nil && folderID != nil {
		if f, err = scanFlow(q.d.DB.QueryRow(ctx, `SELECT `+flowColumns+` FROM flows WHERE project_id = $1 AND name = $2
			AND NOT git_managed ORDER BY id LIMIT 1`, *folderID, name)); err != nil {
			return false, err
		}
		how = "adopted"
	}
	before := ""
	if f != nil {
		before = f.Definition
	}
	if ref, err := q.authorizeDefinitionKeys(definition); ref != nil || err != nil {
		if err != nil {
			return false, err
		}
		return stop(ref.Detail, nil)
	}
	if ref, err := q.checkSave(before, definition); ref != nil || err != nil {
		if err != nil {
			return false, err
		}
		return stop(ref.Detail, nil)
	}
	// the file's engines where this installation offers them, its defaults otherwise
	engine, prod, replaced, ref, err := q.fileEngines(flow)
	if err != nil {
		return false, err
	}
	if ref != nil {
		return stop(ref.Detail, nil)
	}
	// kept in `missing`, which an applied file has no other use for: what it names that is not here
	var enginesMissing *string
	if len(replaced) > 0 {
		b, _ := json.Marshal(replaced)
		enginesMissing = strp(string(b))
	}
	description, _ := flow["description"].(string)
	description = strings.ReplaceAll(strings.ToValidUTF8(description, "?"), "\x00", "") // a text column holds neither
	if folderID == nil {
		if folderID, err = q.makeFolders(folders); err != nil {
			return false, err
		}
	}
	// the name in its folder: another flow of that name there takes «name (2)» (two files of one
	// name in a folder, where they were written); a flow that has such a name already keeps it
	switch {
	case f != nil && f.ProjectID == *folderID && (f.Name == name || copynames.BaseName(f.Name) == name):
		name = f.Name
	default:
		var other bool
		var self int64
		if f != nil {
			self = f.ID
		}
		if err := q.d.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM flows WHERE project_id = $1 AND name = $2 AND id <> $3)`,
			*folderID, name, self).Scan(&other); err != nil {
			return false, err
		}
		if other {
			if name, err = copynames.Free(ctx, q.d.DB, "flows", *folderID, name); err != nil {
				return false, err
			}
		}
	}
	var lineageNames openlineage.Names
	if f != nil && (f.Name != name || f.ProjectID != *folderID) {
		if lineageNames, err = q.d.Lineage.CatalogNames(ctx, q.d.DB, openlineage.Ref{Kind: openlineage.KindFlow, ID: f.ID,
			ProjectID: f.ProjectID, Name: f.Name}); err != nil {
			return false, err
		}
	}
	if f == nil {
		how = "created"
	}
	commit := derefOr(r.commit, derefOr(s.FollowCommit, ""))
	var subject any
	if r.subject != nil && strings.TrimSpace(*r.subject) != "" {
		subject = scClip(*r.subject, publishMessageMax)
	}
	var version int64
	pinned, err := q.writePinned(before, definition, func(tx pgx.Tx) error {
		// the settings and the file are still the ones read: otherwise nothing is written
		if err := gitQueueLocked(ctx, tx); err != nil {
			return err
		}
		cur, err := readGitForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		if !cur.follows() || cur.URL != s.URL || cur.Branch != s.Branch || cur.Folder != s.Folder {
			return errFollowStale
		}
		var current string
		var applied *string
		if err := tx.QueryRow(ctx, `SELECT blob, applied_blob FROM git_follow_files WHERE id = $1 FOR UPDATE`, r.id).Scan(&current,
			&applied); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return errFollowStale
			}
			return err
		}
		// applied meanwhile (another replica, its lock lost), or the map changed (an object chosen
		// for a reference): what was read is not what is there
		if current != r.blob || applied != nil && *applied == r.blob {
			return errFollowStale
		}
		if now, err := gitMapPrint(ctx, tx); err != nil {
			return err
		} else if now != mapPrint {
			return errFollowStale
		}
		if f == nil {
			g, err := q.insertFlowTx(tx, &flowRow{Name: name, Description: description, Definition: definition, ProjectID: *folderID,
				OwnerID: &q.p.User.ID, Engine: engine, ProductionEngine: prod})
			if err != nil {
				return err
			}
			f = g
		} else {
			// still the flow it was: the one this file made, or one not from Git to adopt
			var managed bool
			if err := tx.QueryRow(ctx, `SELECT git_managed FROM flows WHERE id = $1 FOR UPDATE`, f.ID).Scan(&managed); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return errFollowStale
				}
				return err
			}
			if managed != (how == "updated") {
				return errFollowStale
			}
			if _, err := tx.Exec(ctx, `UPDATE flows SET name = $2, description = $3, project_id = $4, engine = $5,
				production_engine = $6, definition = $7, updated_at = $8 WHERE id = $1`,
				f.ID, name, description, *folderID, engine, prod, definition, time.Now().UTC()); err != nil {
				return err
			}
		}
		if _, err := q.snapshotVersionTx(tx, f.ID, "from Git "+commit[:min(len(commit), 10)]); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT version FROM flow_versions WHERE flow_id = $1 AND definition = $2
			ORDER BY version DESC LIMIT 1`, f.ID, definition).Scan(&version); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE flows SET published_definition = $2, published_version = $3, published_at = $4,
			published_by = NULL, git_managed = true WHERE id = $1`, f.ID, definition, version, now); err != nil {
			return err
		}
		// a version published before (by a person, or from an earlier commit) keeps what it says
		if _, err := tx.Exec(ctx, `UPDATE flow_versions SET published_at = $3, published_by = NULL, publish_message = $5,
			git_commit = $4 WHERE flow_id = $1 AND version = $2 AND published_at IS NULL`,
			f.ID, version, now, nilIfBlank(commit), subject); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE git_follow_files SET flow_id = $2, applied_blob = $3, error = NULL, missing = $5,
			applied_at = $4 WHERE id = $1`, r.id, f.ID, r.blob, now, enginesMissing)
		return err
	})
	if errors.Is(err, errFollowStale) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if pinned != nil {
		return stop(pinned.Detail, nil)
	}
	q.d.Lineage.Renamed(ctx, q.d.DB, lineageNames)
	r.flowID = &f.ID
	audit.Record(ctx, q.d.DB, q.d.Log, audit.Event{ActorLabel: gitActorLabel, Action: "flow.publish", TargetType: strp("flow"),
		TargetID: &f.ID, TargetLabel: &name, Detail: pyjson.Object{{Key: "version", Value: version}, {Key: "git_commit", Value: commit},
			{Key: "git_path", Value: r.path}, {Key: "how", Value: how}, {Key: "engines_replaced", Value: replacedDetail(replaced)}}})
	return true, nil
}

// gitReferenceMap is the map by key.
func (q *request) gitReferenceMap() (map[string]int64, error) {
	rows, err := q.d.DB.Query(q.ctx, `SELECT kind, name, folder, target_id FROM git_reference_map`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var kind, name, folder string
		var target int64
		if err := rows.Scan(&kind, &name, &folder, &target); err != nil {
			return nil, err
		}
		var parts []string
		_ = json.Unmarshal([]byte(folder), &parts)
		out[gitMapKey(kind, name, parts)] = target
	}
	return out, rows.Err()
}

// findFolder is the folder at that path from a root, nil when one of them is not there.
func (q *request) findFolder(path []string) (*int64, error) {
	var parent *int64
	for _, name := range path {
		var id int64
		err := q.d.DB.QueryRow(q.ctx, `SELECT id FROM projects WHERE parent_id IS NOT DISTINCT FROM $1 AND name = $2
			ORDER BY id LIMIT 1`, parent, name).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		parent = &id
	}
	return parent, nil
}

// makeFolders makes the folders of the path that are not there, the loop's administrator their
// owner (a folder inherits its parent's rights).
func (q *request) makeFolders(path []string) (*int64, error) {
	var parent *int64
	for _, name := range path {
		var id int64
		err := q.d.DB.QueryRow(q.ctx, `SELECT id FROM projects WHERE parent_id IS NOT DISTINCT FROM $1 AND name = $2
			ORDER BY id LIMIT 1`, parent, name).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			if err = q.d.DB.QueryRow(q.ctx, `INSERT INTO projects (name, description, parent_id, owner_id, created_at)
				VALUES ($1, '', $2, $3, $4) RETURNING id`, name, parent, q.p.User.ID, time.Now().UTC()).Scan(&id); err != nil {
				return nil, err
			}
			audit.Record(q.ctx, q.d.DB, q.d.Log, audit.Event{ActorLabel: gitActorLabel, Action: "folder.create",
				TargetType: strp("folder"), TargetID: &id, TargetLabel: &name, Detail: pyjson.Object{{Key: "parent_id", Value: parent}}})
		} else if err != nil {
			return nil, err
		}
		parent = &id
	}
	return parent, nil
}

// ── the routes ───────────────────────────────────────────────────────────────────────────────

// FollowFileOut is one file of the branch's tip as the panel shows it.
type FollowFileOut struct {
	Path      string     `json:"path"`
	Commit    *string    `json:"commit"`
	FlowID    *int64     `json:"flow_id"`
	FlowName  *string    `json:"flow_name"`
	State     string     `json:"state"` // applied | waiting | error
	Error     *string    `json:"error"`
	AppliedAt *time.Time `json:"applied_at"`
	UpdatedAt *time.Time `json:"updated_at"`
	// Engines are the engines it names that were not here when it was applied, and the ones used in their place
	Engines []EngineReplaced `json:"engines"`
}

// FollowMissingOut is a reference to match, the files that need it and what may stand for it.
type FollowMissingOut struct {
	FollowMissing
	Files      []string `json:"files" openapi:"nullable"`
	Candidates []catObj `json:"candidates" openapi:"nullable"`
}

// FollowMapOut is an entry of the map.
type FollowMapOut struct {
	Kind         string   `json:"kind"`
	Name         string   `json:"name"`
	Folder       []string `json:"folder" openapi:"nullable"`
	TargetID     int64    `json:"target_id"`
	TargetName   *string  `json:"target_name"`
	TargetFolder []string `json:"target_folder" openapi:"nullable"`
}

type FollowOut struct {
	Files   []FollowFileOut    `json:"files"`
	Missing []FollowMissingOut `json:"missing"`
	Map     []FollowMapOut     `json:"map"`
}

// getGitFollow is GET /admin/git/follow: the files followed, what they miss, the map.
func getGitFollow(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		q := d.jobRequest(ctx, &p.User)
		cat, err := q.gitCatalog()
		if err != nil {
			adminFail(d, w, "git: the catalog", err)
			return
		}
		out := FollowOut{Files: []FollowFileOut{}, Missing: []FollowMissingOut{}, Map: []FollowMapOut{}}
		rows, err := d.DB.Query(ctx, `SELECT g.path, g.commit, g.flow_id, f.name, g.applied_blob = g.blob, g.error, g.missing, g.applied_at,
			g.updated_at FROM git_follow_files g LEFT JOIN flows f ON f.id = g.flow_id ORDER BY g.path`)
		if err != nil {
			adminFail(d, w, "git: the files", err)
			return
		}
		byKey := map[string]*FollowMissingOut{}
		var order []string
		for rows.Next() {
			f := FollowFileOut{Engines: []EngineReplaced{}}
			var applied *bool
			var missing *string
			if err := rows.Scan(&f.Path, &f.Commit, &f.FlowID, &f.FlowName, &applied, &f.Error, &missing, &f.AppliedAt, &f.UpdatedAt); err != nil {
				rows.Close()
				adminFail(d, w, "git: the files", err)
				return
			}
			f.AppliedAt, f.UpdatedAt = utcp(f.AppliedAt), utcp(f.UpdatedAt)
			switch {
			case applied != nil && *applied:
				f.State, f.Error = "applied", nil
			case f.Error != nil:
				f.State = "error"
			default:
				f.State = "waiting"
			}
			if f.State == "applied" && missing != nil {
				_ = json.Unmarshal([]byte(*missing), &f.Engines)
			}
			out.Files = append(out.Files, f)
			if f.State == "applied" || missing == nil {
				continue
			}
			var ms []FollowMissing
			_ = json.Unmarshal([]byte(*missing), &ms)
			for _, m := range ms {
				key := gitMapKey(m.Kind, m.Name, m.Folder)
				if x := byKey[key]; x != nil {
					x.Files = append(x.Files, f.Path)
					continue
				}
				byKey[key] = &FollowMissingOut{FollowMissing: m, Files: []string{f.Path}}
				order = append(order, key)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			adminFail(d, w, "git: the files", err)
			return
		}
		for _, key := range order {
			m := byKey[key]
			if m.Kind == "upload" {
				continue
			}
			cands, err := cat.candidates(m.Kind, m.Type)
			if err != nil {
				adminFail(d, w, "git: the candidates", err)
				return
			}
			if len(cands) > flowCandidates {
				cands = cands[:flowCandidates]
			}
			m.Candidates = cands
			out.Missing = append(out.Missing, *m)
		}
		mrows, err := d.DB.Query(ctx, `SELECT kind, name, folder, target_id FROM git_reference_map ORDER BY kind, name, folder`)
		if err != nil {
			adminFail(d, w, "git: the map", err)
			return
		}
		var entries []FollowMapOut
		for mrows.Next() {
			var e FollowMapOut
			var folder string
			if err := mrows.Scan(&e.Kind, &e.Name, &folder, &e.TargetID); err != nil {
				mrows.Close()
				adminFail(d, w, "git: the map", err)
				return
			}
			_ = json.Unmarshal([]byte(folder), &e.Folder)
			if e.Folder == nil {
				e.Folder = []string{}
			}
			entries = append(entries, e)
		}
		mrows.Close()
		if err := mrows.Err(); err != nil {
			adminFail(d, w, "git: the map", err)
			return
		}
		for _, e := range entries {
			if _, known := flowKindTables[e.Kind]; known {
				o, err := cat.one(e.Kind, e.TargetID)
				if err != nil {
					adminFail(d, w, "git: the map", err)
					return
				}
				if o != nil {
					name := o.Name
					e.TargetName, e.TargetFolder = &name, o.Folder
				}
			}
			out.Map = append(out.Map, e)
		}
		server.JSON(w, http.StatusOK, out)
	}
}

// gitMapIn is the body of PUT /admin/git/map (named so that the reference draws its schema from it).
type gitMapIn struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	Folder   []string `json:"folder"`
	TargetID *int64   `json:"target_id"`
}

// putGitMap is PUT /admin/git/map {kind, name, folder, target_id}: which object stands for one
// the files name; target_id null removes the entry. The loop tries the files again at once.
func putGitMap(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		var in gitMapIn
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			adminDetail(w, http.StatusUnprocessableEntity, "The request is not valid JSON")
			return
		}
		if _, known := flowKindTables[in.Kind]; !known {
			adminDetail(w, http.StatusUnprocessableEntity, "No such kind of object")
			return
		}
		if strings.TrimSpace(in.Name) == "" || len(in.Name) > 500 || len(in.Folder) > 50 {
			adminDetail(w, http.StatusUnprocessableEntity, "The object's name is missing or too long")
			return
		}
		ctx := r.Context()
		folder := folderJSON(in.Folder)
		detail := pyjson.Object{{Key: "kind", Value: in.Kind}, {Key: "name", Value: in.Name}, {Key: "folder", Value: in.Folder}}
		if in.TargetID == nil {
			if _, err := d.DB.Exec(ctx, `DELETE FROM git_reference_map WHERE kind = $1 AND name = $2 AND folder = $3`,
				in.Kind, in.Name, folder); err != nil {
				adminFail(d, w, "git: the map", err)
				return
			}
		} else {
			q := d.jobRequest(ctx, &p.User)
			cat, err := q.gitCatalog()
			if err != nil {
				adminFail(d, w, "git: the catalog", err)
				return
			}
			o, err := cat.one(in.Kind, *in.TargetID)
			if err != nil {
				adminFail(d, w, "git: the map", err)
				return
			}
			if o == nil {
				adminDetail(w, http.StatusUnprocessableEntity, "The object chosen is not in this installation")
				return
			}
			if _, err := d.DB.Exec(ctx, `INSERT INTO git_reference_map (kind, name, folder, target_id, updated_at, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (kind, name, folder) DO UPDATE SET target_id = $4, updated_at = $5,
				updated_by = $6`, in.Kind, in.Name, folder, *in.TargetID, nowNaive(), p.User.ID); err != nil {
				adminFail(d, w, "git: the map", err)
				return
			}
			detail = append(detail, pyjson.KV{Key: "target_id", Value: *in.TargetID})
		}
		// the files that name it are applied again, those applied already too: an object chosen
		// wrongly is corrected here, not only at the file's next commit
		if err := followFilesNaming(ctx, d, gitMapKey(in.Kind, in.Name, in.Folder)); err != nil {
			adminFail(d, w, "git: the map", err)
			return
		}
		if _, err := d.DB.Exec(ctx, `UPDATE git_settings SET follow_wake_at = timezone('utc', clock_timestamp()) WHERE id = 1`); err != nil {
			adminFail(d, w, "git: the map", err)
			return
		}
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "git.map", TargetType: strp("git"), Detail: detail})
		w.WriteHeader(http.StatusNoContent)
	}
}

// followFilesNaming makes the files that name a reference (by its kind, name and folder, as
// their references say) wait to be applied again.
func followFilesNaming(ctx context.Context, d *Deps, key string) error {
	rows, err := d.DB.Query(ctx, `SELECT id, content FROM git_follow_files`)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		var content string
		if err := rows.Scan(&id, &content); err != nil {
			rows.Close()
			return err
		}
		var file map[string]any
		if json.Unmarshal([]byte(content), &file) != nil {
			continue
		}
		for _, l := range fileLabels(file) {
			if gitMapKey(l.Kind, derefOr(l.Name, l.Ref), l.Folder) == key {
				ids = append(ids, id)
				break
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return err
	}
	_, err = d.DB.Exec(ctx, `UPDATE git_follow_files SET applied_blob = NULL WHERE id = ANY($1)`, ids)
	return err
}

// gitSync is POST /admin/git/sync: the branch is read at the loop's next round (within seconds).
func gitSync(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		s, err := readGit(r.Context(), d.DB)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		if !s.follows() {
			adminDetail(w, http.StatusConflict, "This installation follows no branch")
			return
		}
		if _, err := d.DB.Exec(r.Context(), `UPDATE git_settings SET follow_wake_at = timezone('utc', clock_timestamp()) WHERE id = 1`); err != nil {
			adminFail(d, w, "git: waking the loop", err)
			return
		}
		out, err := gitOut(r.Context(), d)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		server.JSON(w, http.StatusOK, out)
	}
}

// gitWebhookSecretOut is the secret a new webhook secret is: shown this once.
type gitWebhookSecretOut struct {
	Secret string `json:"secret"`
}

// gitWebhookSecret is POST /admin/git/webhook-secret: a new secret, answered this once.
func gitWebhookSecret(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			adminFail(d, w, "git: making the secret", err)
			return
		}
		secret := hex.EncodeToString(raw)
		enc, err := d.Fernet.Encrypt(secret)
		if err != nil {
			adminFail(d, w, "git: encrypting the secret", err)
			return
		}
		ctx := r.Context()
		if _, err := d.DB.Exec(ctx, `INSERT INTO git_settings (id, updated_at, updated_by, webhook_secret_encrypted) VALUES (1, $1, $2, $3)
			ON CONFLICT (id) DO UPDATE SET webhook_secret_encrypted = $3`, nowNaive(), p.User.ID, enc); err != nil {
			adminFail(d, w, "git: saving the secret", err)
			return
		}
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "git.webhook_secret", TargetType: strp("git")})
		server.JSON(w, http.StatusOK, gitWebhookSecretOut{Secret: secret})
	}
}

// gitWebhook is POST /git/webhook: the Git server says the branch moved. Its body is not read for
// anything but the signature (streamed: a push of many commits is large): the round reads the
// branch itself. Whether this installation follows a branch is not said to an unsigned request.
func gitWebhook(d *Deps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		select {
		case gitWebhookBusy <- struct{}{}:
			defer func() { <-gitWebhookBusy }()
		default:
			w.Header().Set("Retry-After", strconv.Itoa(int(gitWakeGap/time.Second)))
			adminDetail(w, http.StatusTooManyRequests, "Too many requests at once: the branch is read every minute anyway")
			return
		}
		refused := func() {
			adminDetail(w, http.StatusUnauthorized, "The request is not signed with this installation's secret")
		}
		s, err := readGit(ctx, d.DB)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		if !s.follows() || s.WebhookSecretEncrypted == nil || *s.WebhookSecretEncrypted == "" {
			refused()
			return
		}
		secret, err := d.Fernet.Decrypt(*s.WebhookSecretEncrypted)
		if err != nil {
			refused()
			return
		}
		mac := hmac.New(sha256.New, []byte(secret))
		if _, err := io.Copy(mac, http.MaxBytesReader(w, r.Body, gitWebhookMax)); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				adminDetail(w, http.StatusRequestEntityTooLarge, "The request is larger than 25 MB")
				return
			}
			adminDetail(w, http.StatusBadRequest, "The request's body could not be read")
			return
		}
		if !webhookSigned(r.Header, mac.Sum(nil), secret) {
			adminDetail(w, http.StatusUnauthorized, "The request is not signed with this installation's secret")
			return
		}
		if _, err := d.DB.Exec(ctx, `UPDATE git_settings SET follow_wake_at = timezone('utc', clock_timestamp()) WHERE id = 1`); err != nil {
			adminFail(d, w, "git: waking the loop", err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// gitWebhookBusy holds a place for each webhook being checked: reading and signing a body of up
// to 25 MB is work an unsigned caller must not be able to multiply.
var gitWebhookBusy = make(chan struct{}, gitWebhookSlots)

// webhookSigned checks the signature the Git servers send: an HMAC-SHA256 of the body, want
// (X-Hub-Signature-256 «sha256=…»; X-Hub-Signature «sha256=…» of some servers; X-Gitea-Signature),
// or the secret itself (X-Gitlab-Token).
func webhookSigned(h http.Header, want []byte, secret string) bool {
	sameHex := func(v string) bool {
		got, err := hex.DecodeString(strings.TrimSpace(v))
		return err == nil && hmac.Equal(got, want)
	}
	for _, name := range []string{"X-Hub-Signature-256", "X-Hub-Signature"} {
		if v := h.Get(name); v != "" {
			hexsig, ok := strings.CutPrefix(strings.TrimSpace(v), "sha256=")
			if ok {
				return sameHex(hexsig)
			}
			if name == "X-Hub-Signature-256" {
				return false
			}
		}
	}
	if v := h.Get("X-Gitea-Signature"); v != "" {
		return sameHex(v)
	}
	if v := h.Get("X-Gitlab-Token"); v != "" {
		return subtle.ConstantTimeCompare([]byte(v), []byte(secret)) == 1
	}
	return false
}
