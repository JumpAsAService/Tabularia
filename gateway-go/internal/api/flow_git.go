package api

// Flows written to Git (docs/specs/flow-git.md): the administrator's settings, the queue of
// commits (written in the transaction of the publication, the trash's move or the restore they
// record) and the orchestrator's loop that writes them, in order, one replica at a time.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	gopath "path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowgit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

const (
	gitLock      = 7_402_163
	gitEvery     = 5 * time.Second
	gitBatch     = 50
	gitTries     = 3 // a branch that moved: made again on its new tip
	gitWaitMax   = 10 * time.Minute
	gitTimeout   = 2 * time.Minute
	gitFileExt   = ".tabularia-flow.json"
	gitDefaultFo = "tabularia"
)

func init() {
	register("flow_git", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/admin/git", Handler: adminRole(d, "/admin/git", false, getGitSettings(d))},
			{Method: http.MethodPut, Pattern: "/admin/git", Handler: adminRole(d, "/admin/git", true, putGitSettings(d))},
			{Method: http.MethodPost, Pattern: "/admin/git/check", Handler: adminRole(d, "/admin/git/check", true, checkGit(d))},
			{Method: http.MethodPost, Pattern: "/admin/git/write-all", Handler: adminRole(d, "/admin/git/write-all", true, gitWriteAll(d))},
			{Method: http.MethodPost, Pattern: "/admin/git/retry", Handler: adminRole(d, "/admin/git/retry", true, gitRetry(d))},
			{Method: http.MethodPost, Pattern: "/admin/git/skip", Handler: adminRole(d, "/admin/git/skip", true, gitSkip(d))},
		}
	})
	RegisterJob("flow_git_loop", func(d *Deps) jobs.Job {
		return jobs.Job{Order: 15, Loop: func(ctx context.Context) { gitLoop(ctx, d) }}
	})
}

// ── the settings ─────────────────────────────────────────────────────────────────────────────

type gitSettings struct {
	Enabled        bool
	URL            string
	Branch         string
	Username       string
	TokenEncrypted *string
	Folder         string
	UpdatedAt      *time.Time
	LastCommit     *string
	LastCommitAt   *time.Time
	LastError      *string
	LastErrorAt    *time.Time
	UpdatedBy      *int64
	// write | follow (docs/specs/flow-git-follow.md)
	Mode                   string
	WebhookSecretEncrypted *string
	FollowCommit           *string
	FollowReadAt           *time.Time
	FollowCheckedAt        *time.Time
	FollowWakeAt           *time.Time
}

// writes says the published flows are written to the branch (the third step).
func (s *gitSettings) writes() bool { return s.Enabled && s.Mode != gitFollow }

// follows says the branch's flows are published here (the fourth step).
func (s *gitSettings) follows() bool { return s.Enabled && s.Mode == gitFollow }

const (
	gitWrite  = "write"
	gitFollow = "follow"
)

// readGitForUpdate is readGit holding the row until the transaction ends.
func readGitForUpdate(ctx context.Context, tx pgx.Tx) (*gitSettings, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM git_settings WHERE id = 1 FOR UPDATE`); err != nil {
		return nil, err
	}
	return readGit(ctx, tx)
}

// readGit is the settings' row; an installation that never configured Git has none: off.
func readGit(ctx context.Context, q pgxQuerier) (*gitSettings, error) {
	s := &gitSettings{Branch: "main", Username: "git", Folder: gitDefaultFo, Mode: gitWrite}
	err := q.QueryRow(ctx, `SELECT enabled, url, branch, username, token_encrypted, folder, updated_at, last_commit,
		last_commit_at, last_error, last_error_at, updated_by, mode, webhook_secret_encrypted, follow_commit, follow_read_at,
		follow_checked_at, follow_wake_at FROM git_settings WHERE id = 1`).Scan(&s.Enabled, &s.URL, &s.Branch,
		&s.Username, &s.TokenEncrypted, &s.Folder, &s.UpdatedAt, &s.LastCommit, &s.LastCommitAt, &s.LastError, &s.LastErrorAt,
		&s.UpdatedBy, &s.Mode, &s.WebhookSecretEncrypted, &s.FollowCommit, &s.FollowReadAt, &s.FollowCheckedAt, &s.FollowWakeAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	return s, err
}

type pgxQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// GitSettingsOut is what the panel reads: never the token, only whether one is kept.
type GitSettingsOut struct {
	Enabled         bool       `json:"enabled"`
	URL             string     `json:"url"`
	Branch          string     `json:"branch"`
	Username        string     `json:"username"`
	TokenSet        bool       `json:"token_set"`
	Folder          string     `json:"folder"`
	UpdatedAt       *time.Time `json:"updated_at"`
	LastCommit      *string    `json:"last_commit"`
	LastCommitAt    *time.Time `json:"last_commit_at"`
	LastError       *string    `json:"last_error"`
	LastErrorAt     *time.Time `json:"last_error_at"`
	Waiting         int64      `json:"waiting"`
	OldestWaitingAt *time.Time `json:"oldest_waiting_at"`
	NextTryAt       *time.Time `json:"next_try_at"`
	AllowHTTP       bool       `json:"allow_http"`
	// the semantic models that have a file in the repository (the published ones), and the commits of a model's file waiting
	// (docs/specs/semantic-model-git.md): the queue is shared with the flows'
	ModelsPublished int64 `json:"models_published"`
	ModelsWaiting   int64 `json:"models_waiting"`
	// following a branch (docs/specs/flow-git-follow.md)
	Mode             string     `json:"mode"`
	WebhookSecretSet bool       `json:"webhook_secret_set"`
	FollowCommit     *string    `json:"follow_commit"`
	FollowReadAt     *time.Time `json:"follow_read_at"`
	FollowCheckedAt  *time.Time `json:"follow_checked_at"`
	FilesApplied     int64      `json:"files_applied"`
	FilesWaiting     int64      `json:"files_waiting"`
	// the commit the queue waits on (the others wait behind it)
	FirstWaiting *GitWaitingOut `json:"first_waiting"`
}

// GitWaitingOut is the first commit waiting.
type GitWaitingOut struct {
	ID        int64   `json:"id"`
	Kind      string  `json:"kind"`
	Path      *string `json:"path"`
	Message   string  `json:"message"`
	LastError *string `json:"last_error"`
	Attempts  int64   `json:"attempts"`
}

func gitAllowHTTP() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("GIT__ALLOW_HTTP")), "true")
}

func gitOut(ctx context.Context, d *Deps) (*GitSettingsOut, error) {
	s, err := readGit(ctx, d.DB)
	if err != nil {
		return nil, err
	}
	out := &GitSettingsOut{Enabled: s.Enabled, URL: s.URL, Branch: s.Branch, Username: s.Username,
		TokenSet: s.TokenEncrypted != nil && *s.TokenEncrypted != "", Folder: s.Folder, UpdatedAt: utcp(s.UpdatedAt),
		LastCommit: s.LastCommit, LastCommitAt: utcp(s.LastCommitAt), LastError: s.LastError, LastErrorAt: utcp(s.LastErrorAt),
		AllowHTTP: gitAllowHTTP(), Mode: s.Mode, WebhookSecretSet: s.WebhookSecretEncrypted != nil && *s.WebhookSecretEncrypted != "",
		FollowCommit: s.FollowCommit, FollowReadAt: utcp(s.FollowReadAt), FollowCheckedAt: utcp(s.FollowCheckedAt)}
	err = d.DB.QueryRow(ctx, `SELECT count(*), min(created_at), min(next_try_at) FROM git_outbox WHERE done_at IS NULL`).
		Scan(&out.Waiting, &out.OldestWaitingAt, &out.NextTryAt)
	if err != nil {
		return nil, err
	}
	out.OldestWaitingAt, out.NextTryAt = utcp(out.OldestWaitingAt), utcp(out.NextTryAt)
	err = d.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM semantic_models WHERE published_version IS NOT NULL),
		(SELECT count(*) FROM git_outbox WHERE done_at IS NULL AND kind IN ('write', 'remove') AND path LIKE '%' || $1)`, gitModelExt).
		Scan(&out.ModelsPublished, &out.ModelsWaiting)
	if err != nil {
		return nil, err
	}
	err = d.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE applied_blob = blob), count(*) FILTER (WHERE applied_blob IS DISTINCT FROM blob)
		FROM git_follow_files`).Scan(&out.FilesApplied, &out.FilesWaiting)
	if err != nil {
		return nil, err
	}
	var first GitWaitingOut
	err = d.DB.QueryRow(ctx, `SELECT id, kind, path, message, last_error, attempts FROM git_outbox WHERE done_at IS NULL
		ORDER BY id LIMIT 1`).Scan(&first.ID, &first.Kind, &first.Path, &first.Message, &first.LastError, &first.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err == nil {
		first.Message = scClip(first.Message, 300)
		out.FirstWaiting = &first
	}
	return out, err
}

// utcp says a naive UTC time of the catalog as UTC.
func utcp(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC)
	return &u
}

func getGitSettings(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		out, err := gitOut(r.Context(), d)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		server.JSON(w, http.StatusOK, out)
	}
}

type gitSettingsIn struct {
	Enabled  bool    `json:"enabled"`
	URL      string  `json:"url"`
	Branch   string  `json:"branch"`
	Username string  `json:"username"`
	Token    *string `json:"token"`
	Folder   string  `json:"folder"`
	Mode     string  `json:"mode"`
}

var gitRefPart = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// checkGitIn cleans the form and says what is wrong with it, "" when nothing is.
func checkGitIn(in *gitSettingsIn) string {
	in.URL, in.Branch, in.Username = strings.TrimSpace(in.URL), strings.TrimSpace(in.Branch), strings.TrimSpace(in.Username)
	in.Folder = strings.Trim(strings.TrimSpace(in.Folder), "/")
	if in.Branch == "" {
		in.Branch = "main"
	}
	if in.Username == "" {
		in.Username = "git"
	}
	if in.Folder == "" {
		in.Folder = gitDefaultFo
	}
	switch in.Mode = strings.TrimSpace(in.Mode); in.Mode {
	case "":
		in.Mode = gitWrite
	case gitWrite, gitFollow:
	default:
		return "The mode is «write» or «follow»"
	}
	if in.URL == "" {
		if in.Enabled {
			return "Git cannot be switched on without the repository's URL"
		}
	} else {
		u, err := url.Parse(in.URL)
		switch {
		case err != nil || u.Host == "":
			return "The repository's URL is not a URL"
		case u.User != nil:
			return "The URL must not hold a user name or a token: put them in their own fields"
		case u.RawQuery != "" || u.Fragment != "":
			return "The URL must not hold a query or a fragment: the token goes in its own field"
		case u.Scheme == "http" && !gitAllowHTTP():
			return "The repository's URL must begin with https://"
		case u.Scheme != "https" && u.Scheme != "http":
			return "The repository's URL must begin with https://"
		}
	}
	for _, part := range strings.Split(in.Branch, "/") {
		if !gitRefPart.MatchString(part) || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") || strings.HasSuffix(part, ".lock") || strings.Contains(part, "..") {
			return "The branch's name is not a branch name"
		}
	}
	for _, part := range strings.Split(in.Folder, "/") {
		if !gitRefPart.MatchString(part) || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return "The folder must be a path of names (letters, digits, «.», «_», «-»), not beginning with a dot"
		}
	}
	if len(in.URL) > 500 || len(in.Branch) > 200 || len(in.Username) > 200 || len(in.Folder) > 200 {
		return "A value is too long"
	}
	if in.Token != nil && len(*in.Token) > 4000 {
		return "The token is too long"
	}
	return ""
}

func putGitSettings(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		var in gitSettingsIn
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			adminDetail(w, http.StatusUnprocessableEntity, "The request is not valid JSON")
			return
		}
		if why := checkGitIn(&in); why != "" {
			adminDetail(w, http.StatusUnprocessableEntity, why)
			return
		}
		ctx := r.Context()
		before, err := readGit(ctx, d.DB)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		token := before.TokenEncrypted
		tokenChanged := false
		if why := tokenFollows(before, in); why != "" {
			adminDetail(w, http.StatusUnprocessableEntity, why)
			return
		}
		if in.Token != nil && strings.TrimSpace(*in.Token) != "" {
			enc, err := d.Fernet.Encrypt(strings.TrimSpace(*in.Token))
			if err != nil {
				adminFail(d, w, "git: encrypting the token", err)
				return
			}
			token, tokenChanged = &enc, true
		}
		// another place, or switched on: what waits is for the old one; every flow is written anew
		moved := before.URL != in.URL || before.Branch != in.Branch || before.Folder != in.Folder || before.Mode != in.Mode
		writes := in.Enabled && in.Mode == gitWrite
		// not when it followed a branch: «every flow» would make the branch it followed hold this
		// installation's flows; the button does it when meant
		writeAll := writes && (!before.writes() || moved) && !before.follows()
		// following starts again from nothing when it starts, moves or stops: the flows it made
		// become ordinary (or are adopted again by the new place's files)
		followAgain := before.follows() != (in.Enabled && in.Mode == gitFollow) || before.follows() && moved
		q := d.req(w, r, p)
		err = pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
			if err := gitQueueLocked(ctx, tx); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO git_settings (id, enabled, url, branch, username, token_encrypted, folder, updated_at,
				updated_by, mode)
				VALUES (1, $1, $2, $3, $4, $5, $6, $7, $8, $9)
				ON CONFLICT (id) DO UPDATE SET enabled = $1, url = $2, branch = $3, username = $4, token_encrypted = $5,
				folder = $6, updated_at = $7, updated_by = $8, mode = $9`,
				in.Enabled, in.URL, in.Branch, in.Username, token, in.Folder, nowNaive(), p.User.ID, in.Mode); err != nil {
				return err
			}
			if followAgain {
				if err := gitFollowReset(ctx, tx); err != nil {
					return err
				}
			}
			if moved {
				if _, err := tx.Exec(ctx, `UPDATE git_outbox SET done_at = $1, last_error = 'not written: the repository changed',
					content = NULL WHERE done_at IS NULL`, nowNaive()); err != nil {
					return err
				}
				// the paths were the old place's: the new one's are given by «every flow»
				if _, err := tx.Exec(ctx, `UPDATE flows SET git_path = NULL WHERE git_path IS NOT NULL`); err != nil {
					return err
				}
				// the old place's error and commit say nothing of the new one
				if _, err := tx.Exec(ctx, `UPDATE git_settings SET last_error = NULL, last_error_at = NULL, last_commit = NULL,
					last_commit_at = NULL WHERE id = 1`); err != nil {
					return err
				}
			} else if tokenChanged {
				// a new token: what waits is tried at once, not after the wait the old one earned
				if _, err := tx.Exec(ctx, `UPDATE git_outbox SET next_try_at = NULL WHERE done_at IS NULL`); err != nil {
					return err
				}
			}
			if writeAll {
				return q.gitQueueAll(tx, in.Folder, "Tabularia: every published flow and semantic model")
			}
			return nil
		})
		if err != nil {
			adminFail(d, w, "git: saving the settings", err)
			return
		}
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "git.settings", TargetType: strp("git"),
			Detail: pyjson.Object{{Key: "enabled", Value: in.Enabled}, {Key: "url", Value: in.URL}, {Key: "branch", Value: in.Branch},
				{Key: "folder", Value: in.Folder}, {Key: "mode", Value: in.Mode}, {Key: "token_changed", Value: tokenChanged},
				{Key: "write_all", Value: writeAll}}})
		out, err := gitOut(ctx, d)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		server.JSON(w, http.StatusOK, out)
	}
}

// tokenFollows says why the kept token may not be used for the form's URL: it is sent only to
// the server it was entered for (the same scheme and host), never to another one an
// administrator types; "" when it may, or when the form brings its own.
func tokenFollows(kept *gitSettings, in gitSettingsIn) string {
	if in.Token != nil && strings.TrimSpace(*in.Token) != "" || kept.TokenEncrypted == nil || *kept.TokenEncrypted == "" {
		return ""
	}
	a, errA := url.Parse(kept.URL)
	b, errB := url.Parse(in.URL)
	if in.URL == "" || errA == nil && errB == nil && strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host) {
		return ""
	}
	return "The URL is on another server than the kept token's: enter the token again"
}

// remoteOf is the repository the settings say, with the token decrypted.
func remoteOf(d *Deps, s *gitSettings) (flowgit.Remote, error) {
	rem := flowgit.Remote{URL: s.URL, Branch: s.Branch, Username: s.Username,
		CommitterName: os.Getenv("GIT__COMMITTER_NAME"), CommitterEmail: os.Getenv("GIT__COMMITTER_EMAIL")}
	// kept from when plain http was allowed: the token is never sent in clear once it is not
	if u, err := url.Parse(s.URL); err == nil && strings.EqualFold(u.Scheme, "http") && !gitAllowHTTP() {
		return rem, errors.New("the repository's URL begins with http://, which this installation no longer allows (git.allowHttp): " +
			"enter an https:// URL")
	}
	// a server with a private authority: its certificate, mounted by the chart (git.caBundle)
	if file := strings.TrimSpace(os.Getenv("GIT__CA_FILE")); file != "" {
		ca, err := os.ReadFile(file)
		if err != nil {
			return rem, fmt.Errorf("the Git server's authority (GIT__CA_FILE) cannot be read: %w", err)
		}
		rem.CABundle = ca
	}
	if s.TokenEncrypted != nil && *s.TokenEncrypted != "" {
		tok, err := d.Fernet.Decrypt(*s.TokenEncrypted)
		if err != nil {
			return rem, errors.New("the kept token cannot be read with this installation's key: enter it again")
		}
		rem.Token = tok
	}
	return rem, nil
}

// gitCheckOut is the answer of «Check the connection»: always a 200, ok says how it went (its keys
// in the order a map would write them, so the JSON is what it was).
type gitCheckOut struct {
	Detail string `json:"detail"`
	Empty  bool   `json:"empty,omitempty"`
	Head   string `json:"head,omitempty"`
	OK     bool   `json:"ok"`
}

// checkGit is POST /admin/git/check: the form's values (a token left empty: the kept one),
// connected to and the branch read.
func checkGit(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		var in gitSettingsIn
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			adminDetail(w, http.StatusUnprocessableEntity, "The request is not valid JSON")
			return
		}
		in.Enabled = true
		if why := checkGitIn(&in); why != "" {
			adminDetail(w, http.StatusUnprocessableEntity, why)
			return
		}
		kept, err := readGit(r.Context(), d.DB)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		if why := tokenFollows(kept, in); why != "" {
			adminDetail(w, http.StatusUnprocessableEntity, why)
			return
		}
		s := *kept
		s.URL, s.Branch, s.Username = in.URL, in.Branch, in.Username
		var rem flowgit.Remote
		if in.Token != nil && strings.TrimSpace(*in.Token) != "" {
			s.TokenEncrypted = nil // the form's token: the kept one, unreadable or not, is not used
			rem, err = remoteOf(d, &s)
			rem.Token = strings.TrimSpace(*in.Token)
		} else {
			rem, err = remoteOf(d, &s)
		}
		if err != nil {
			server.JSON(w, http.StatusOK, gitCheckOut{OK: false, Detail: err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		head, from, err := flowgit.Check(ctx, rem)
		switch {
		case err != nil:
			server.JSON(w, http.StatusOK, gitCheckOut{OK: false, Detail: scClip(err.Error(), 500)})
		case head == "" && in.Mode == gitFollow:
			server.JSON(w, http.StatusOK, gitCheckOut{OK: false, Empty: true,
				Detail: fmt.Sprintf("The repository answers, but it has no branch «%s» yet: there is nothing to follow", in.Branch)})
		case head == "" && from != "":
			server.JSON(w, http.StatusOK, gitCheckOut{OK: true, Empty: true,
				Detail: fmt.Sprintf("The repository answers; the branch «%s» is not there yet: the first commit makes it from «%s»",
					in.Branch, from)})
		case head == "":
			server.JSON(w, http.StatusOK, gitCheckOut{OK: true, Empty: true,
				Detail: fmt.Sprintf("The repository answers; the branch «%s» has no commit yet: the first commit makes it", in.Branch)})
		default:
			server.JSON(w, http.StatusOK, gitCheckOut{OK: true, Head: head,
				Detail: fmt.Sprintf("The branch «%s» is at %s", in.Branch, head[:min(len(head), 10)])})
		}
	}
}

// gitWriteAll is POST /admin/git/write-all: one commit makes the folder hold exactly the
// published flows.
func gitWriteAll(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		s, err := readGit(ctx, d.DB)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		if !s.Enabled {
			adminDetail(w, http.StatusConflict, "Git is off: switch it on first")
			return
		}
		if !s.writes() {
			adminDetail(w, http.StatusConflict, "This installation follows a branch: it writes nothing to it")
			return
		}
		q := d.req(w, r, p)
		if err := pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
			if err := gitQueueLocked(ctx, tx); err != nil {
				return err
			}
			return q.gitQueueAll(tx, s.Folder, "Tabularia: every published flow and semantic model")
		}); err != nil {
			adminFail(d, w, "git: queueing every flow", err)
			return
		}
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "git.write_all", TargetType: strp("git")})
		out, err := gitOut(ctx, d)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		server.JSON(w, http.StatusOK, out)
	}
}

// gitRetry is POST /admin/git/retry: what waits is tried at the loop's next round.
func gitRetry(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		if _, err := d.DB.Exec(r.Context(), `UPDATE git_outbox SET next_try_at = NULL WHERE done_at IS NULL`); err != nil {
			adminFail(d, w, "git: retrying", err)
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

// gitSkip is POST /admin/git/skip: the first commit waiting is not written (the server refuses
// it for good: a hook, a protected branch, a secret scanner); the ones behind it go on.
func gitSkip(d *Deps) adminHandler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		var id int64
		var path *string
		err := pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
			if err := gitQueueLocked(ctx, tx); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `UPDATE git_outbox SET done_at = $1, last_error = 'not written: skipped by an administrator',
				content = NULL, next_try_at = NULL WHERE id = (SELECT min(id) FROM git_outbox WHERE done_at IS NULL)
				RETURNING id, path`, nowNaive()).Scan(&id, &path)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			adminDetail(w, http.StatusConflict, "No commit is waiting")
			return
		}
		if err != nil {
			adminFail(d, w, "git: skipping", err)
			return
		}
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "git.skip", TargetType: strp("git"),
			Detail: pyjson.Object{{Key: "entry", Value: id}, {Key: "path", Value: optAny(path)}}})
		out, err := gitOut(ctx, d)
		if err != nil {
			adminFail(d, w, "git: reading the settings", err)
			return
		}
		server.JSON(w, http.StatusOK, out)
	}
}

// ── what is queued ───────────────────────────────────────────────────────────────────────────

// gitName is a folder's or a flow's name as a path can hold it.
func gitName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			b.WriteRune('_')
			continue
		}
		b.WriteRune(r)
	}
	s := b.String()
	if strings.HasPrefix(s, ".") {
		s = "_" + s[1:]
	}
	// a file's name holds 255 bytes: room is left for « (id)» and the extension
	for len(s) > gitNameMax {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	if s == "" {
		s = "_"
	}
	return s
}

const gitNameMax = 200

const gitOutboxDays = 90

// gitQueueLock is taken, for its transaction, by every transaction that queues an entry or
// changes where flows' files are (a publication, a flow to the trash or back, the settings,
// «every flow»): taken first, it makes the entries commit in the order of their ids, and each
// sees the paths the others gave.
const gitQueueLock = 7_402_164

func gitQueueLocked(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(gitQueueLock))
	return err
}

// gitPaths are where a flow's file goes: the folder, the flow's folders, its name; and the same
// with its id, for when another flow's file is there already.
func gitPaths(folder string, cat *flowCatalog, f *flowRow) (plain, withID string) {
	parts := []string{folder}
	for _, name := range cat.path(&f.ProjectID) {
		parts = append(parts, gitName(name))
	}
	plain = gopath.Join(append(parts, gitName(f.Name)+gitFileExt)...)
	withID = gopath.Join(append(parts, fmt.Sprintf("%s (%d)%s", gitName(f.Name), f.ID, gitFileExt))...)
	return plain, withID
}

// gitCatalog is the catalog the files are written with: every object by its name and folder,
// whoever publishes (the file is the same whoever writes it, and another installation matches
// its objects by those names).
func (q *request) gitCatalog() (*flowCatalog, error) { return q.gitCatalogOn(q.d.DB) }

// gitCatalogOn is gitCatalog read through `db`: a transaction sees the folders as it has changed them.
func (q *request) gitCatalogOn(db gitQueryer) (*flowCatalog, error) {
	c := &flowCatalog{q: q, parents: map[int64]*int64{}, names: map[int64]string{}, readable: map[int64]bool{}, editable: map[int64]bool{}}
	rows, err := db.Query(q.ctx, `SELECT id, name, parent_id FROM projects`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		var parent *int64
		if err := rows.Scan(&id, &name, &parent); err != nil {
			return nil, err
		}
		c.names[id], c.parents[id], c.readable[id], c.editable[id] = name, parent, true, true
	}
	return c, rows.Err()
}

// gitFile is the flow's file as Export writes it, for its published definition.
func (q *request) gitFile(cat *flowCatalog, f *flowRow, published string) ([]byte, error) {
	g := *f
	g.Definition = published
	file, err := q.flowFileWith(&g, cat)
	if err != nil {
		return nil, err
	}
	body, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(body, '\n'), nil
}

// gitQueueWrite queues the commit of a flow's published version, in the caller's transaction
// (which holds gitQueueLock); nothing when Git is off. onlyIfMoved: only when the file's place
// changed (a flow renamed or moved, published again with no change). Says whether it queued.
func (q *request) gitQueueWrite(tx pgx.Tx, f *flowRow, published, message string, onlyIfMoved bool) (bool, error) {
	s, err := readGit(q.ctx, tx)
	if err != nil || !s.writes() {
		return false, err
	}
	cat, err := q.gitCatalog()
	if err != nil {
		return false, err
	}
	var old *string
	if err := tx.QueryRow(q.ctx, `SELECT git_path FROM flows WHERE id = $1 FOR UPDATE`, f.ID).Scan(&old); err != nil {
		return false, err
	}
	plain, withID := gitPaths(s.Folder, cat, f)
	p := plain
	if old != nil && *old == withID {
		p = withID // it keeps the place it has
	} else {
		var other bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM flows WHERE git_path = $1 AND id <> $2)`, plain, f.ID).Scan(&other); err != nil {
			return false, err
		}
		if other {
			p = withID
		}
	}
	if onlyIfMoved && old != nil && *old == p {
		return false, nil
	}
	// the old place is removed only while it is still this flow's
	if old != nil {
		var other bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM flows WHERE git_path = $1 AND id <> $2)`, *old, f.ID).Scan(&other); err != nil {
			return false, err
		}
		if other || *old == p {
			old = nil
		}
	}
	content, err := q.gitFile(cat, f, published)
	if err != nil {
		return false, err
	}
	message = strings.TrimRight(message, "\n") + "\nFile: " + p + "\n"
	if _, err := tx.Exec(q.ctx, `INSERT INTO git_outbox (kind, flow_id, path, old_path, content, message, author_name, author_email, created_at)
		VALUES ('write', $1, $2, $3, $4, $5, $6, $7, $8)`, f.ID, p, old, string(content), message,
		authorName(&q.p.User), signatureText(q.p.User.Email), nowNaive()); err != nil {
		return false, err
	}
	_, err = tx.Exec(q.ctx, `UPDATE flows SET git_path = $2 WHERE id = $1`, f.ID, p)
	return err == nil, err
}

// gitQueueRemove queues the removal of a flow's file (moved to the trash), in the caller's
// transaction (which holds gitQueueLock). The flow forgets the path: restored later, it takes
// the place free then, and never removes the file of a flow that took its place meanwhile.
func (q *request) gitQueueRemove(tx pgx.Tx, f *flowRow, message string) error {
	var old *string
	if err := tx.QueryRow(q.ctx, `SELECT git_path FROM flows WHERE id = $1 FOR UPDATE`, f.ID).Scan(&old); err != nil {
		return err
	}
	if old == nil || *old == "" {
		return nil // never written
	}
	if _, err := tx.Exec(q.ctx, `UPDATE flows SET git_path = NULL WHERE id = $1`, f.ID); err != nil {
		return err
	}
	s, err := readGit(q.ctx, tx)
	if err != nil || !s.writes() {
		return err
	}
	_, err = tx.Exec(q.ctx, `INSERT INTO git_outbox (kind, flow_id, path, message, author_name, author_email, created_at)
		VALUES ('remove', $1, $2, $3, $4, $5, $6)`, f.ID, *old, message, authorName(&q.p.User), signatureText(q.p.User.Email), nowNaive())
	return err
}

// gitQueueAll queues one commit making the folder hold exactly every published flow and semantic model, in the
// caller's transaction (which holds gitQueueLock). A flow keeps the place it has when it is
// still its own: two flows of one name do not swap their files.
func (q *request) gitQueueAll(tx pgx.Tx, folder string, message string) error {
	cat, err := q.gitCatalog()
	if err != nil {
		return err
	}
	rows, err := tx.Query(q.ctx, `SELECT `+flowColumns+`, git_path FROM flows WHERE published_definition IS NOT NULL ORDER BY id FOR UPDATE`)
	if err != nil {
		return err
	}
	type placed struct {
		f             *flowRow
		had           *string
		plain, withID string
		at            string
	}
	var all []*placed
	for rows.Next() {
		var had *string
		f, err := scanFlowWith(rows, &had)
		if err != nil {
			rows.Close()
			return err
		}
		x := &placed{f: f, had: had}
		x.plain, x.withID = gitPaths(folder, cat, f)
		all = append(all, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	taken := map[string]bool{}
	for _, x := range all { // first the ones that keep their name with their id
		if x.had != nil && *x.had == x.withID {
			x.at, taken[x.withID] = x.withID, true
		}
	}
	for _, x := range all { // then the ones that keep the plain name they have: two flows never swap files
		if x.at == "" && x.had != nil && *x.had == x.plain && !taken[x.plain] {
			x.at, taken[x.plain] = x.plain, true
		}
	}
	for _, x := range all {
		if x.at != "" {
			continue
		}
		x.at = x.plain
		if taken[x.plain] {
			x.at = x.withID
		}
		taken[x.at] = true
	}
	files := map[string]string{}
	for _, x := range all {
		content, err := q.gitFile(cat, x.f, *x.f.PublishedDefinition)
		if err != nil {
			return err
		}
		files[x.at] = string(content)
		if _, err := tx.Exec(q.ctx, `UPDATE flows SET git_path = $2 WHERE id = $1`, x.f.ID, x.at); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(q.ctx, `UPDATE flows SET git_path = NULL WHERE published_definition IS NULL AND git_path IS NOT NULL`); err != nil {
		return err
	}
	// the published semantic models are in the same folder (docs/specs/semantic-model-git.md): the entry makes it
	// hold exactly both kinds of file
	models, err := q.gitModelFiles(tx, folder, cat)
	if err != nil {
		return err
	}
	for p, content := range models {
		files[p] = content
	}
	body, err := json.Marshal(files)
	if err != nil {
		return err
	}
	_, err = tx.Exec(q.ctx, `INSERT INTO git_outbox (kind, path, content, message, author_name, author_email, created_at)
		VALUES ('all', $1, $2, $3, $4, $5, $6)`, folder, string(body), message, authorName(&q.p.User), signatureText(q.p.User.Email), nowNaive())
	return err
}

// authorName is who a commit is by: the person's name (their email when they have none).
func authorName(u *auth.User) string {
	if strings.TrimSpace(u.FullName) != "" {
		return signatureText(u.FullName)
	}
	return signatureText(u.Email)
}

// signatureText is a name or an email as a commit's header can hold it: no «<», «>» or
// control character (a line break would add a line to the header).
func signatureText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '<' || r == '>' || unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// publishCommitMessage is a publication's commit message (gitQueueWrite adds the file's path).
func publishCommitMessage(f *flowRow, version int64, message, forced string) string {
	first := strings.TrimSpace(message)
	if first == "" {
		first = fmt.Sprintf("Publish «%s»", f.Name)
	}
	body := fmt.Sprintf("\n\nFlow: %s\nVersion: %d", f.Name, version)
	if forced != "" {
		body += "\nPublished although its tests failed: " + forced
	}
	return first + body + "\n"
}

// gitFolderMoved queues the move of the files of the published flows under a folder renamed or
// moved; nothing when Git does not write. (The models' files move in the transaction of the folder's own change.)
func (q *request) gitFolderMoved(folder int64, name string) error {
	return pgx.BeginFunc(q.ctx, q.d.DB, func(tx pgx.Tx) error {
		if err := gitQueueLocked(q.ctx, tx); err != nil {
			return err
		}
		if s, err := readGit(q.ctx, tx); err != nil || !s.writes() {
			return err
		}
		rows, err := tx.Query(q.ctx, `WITH RECURSIVE tree AS (SELECT id FROM projects WHERE id = $1
			UNION ALL SELECT p.id FROM projects p JOIN tree t ON p.parent_id = t.id)
			SELECT `+flowColumns+` FROM flows WHERE project_id IN (SELECT id FROM tree) AND published_definition IS NOT NULL
			ORDER BY id`, folder)
		if err != nil {
			return err
		}
		var flows []*flowRow
		for rows.Next() {
			f, err := scanFlow(rows)
			if err != nil {
				rows.Close()
				return err
			}
			flows = append(flows, f)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, f := range flows {
			if _, err := q.gitQueueWrite(tx, f, *f.PublishedDefinition, fmt.Sprintf("Move «%s» (its folder «%s» renamed or moved)\n\nFlow: %s",
				f.Name, name, f.Name), true); err != nil {
				return err
			}
		}
		return nil
	})
}

// gitRestoredTx queues, in the restore's transaction, the file of a flow back from the trash,
// if it was published.
func (q *request) gitRestoredTx(tx pgx.Tx, id int64) error {
	f, err := scanFlow(tx.QueryRow(q.ctx, `SELECT `+flowColumns+` FROM flows WHERE id = $1`, id))
	if err != nil || f == nil || f.PublishedDefinition == nil {
		return err
	}
	_, err = q.gitQueueWrite(tx, f, *f.PublishedDefinition, fmt.Sprintf("Restore «%s» from the trash\n\nFlow: %s", f.Name, f.Name), false)
	return err
}

// ── the loop ─────────────────────────────────────────────────────────────────────────────────

type gitEntry struct {
	id                      int64
	kind                    string
	path, oldPath, content  *string
	message                 string
	authorName, authorEmail *string
	createdAt               time.Time
	attempts                int
}

func gitLoop(ctx context.Context, d *Deps) {
	flowgit.RemoveStale(time.Hour) // clones of a process killed while it wrote
	var pruned time.Time
	for ctx.Err() == nil {
		if time.Since(pruned) > time.Hour {
			pruned = time.Now()
			// what was written stays as a record for 90 days
			if _, err := d.DB.Exec(ctx, `DELETE FROM git_outbox WHERE done_at IS NOT NULL AND done_at < $1`,
				nowNaive().AddDate(0, 0, -gitOutboxDays)); err != nil && ctx.Err() == nil {
				d.Log.Warn("git: pruning the written commits", "err", err)
			}
		}
		if err := gitRound(ctx, d, time.Now().UTC()); err != nil && !errors.Is(err, context.Canceled) {
			d.Log.Warn("git: the commits not written", "err", err)
		}
		if !jobs.Sleep(ctx, gitEvery) {
			break
		}
	}
}

// gitRound writes what waits, if this replica holds the lock and Git is on. An error of the
// repository is kept on the settings and the first entry, which waits longer each time.
func gitRound(ctx context.Context, d *Deps, now time.Time) error {
	conn, err := d.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, int64(gitLock)).Scan(&mine); err != nil {
		return err
	}
	if !mine {
		return nil
	}
	defer func() { _, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, int64(gitLock)) }()
	naive := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute(), now.Second(), 0, time.UTC)
	if s, err := readGit(ctx, conn); err != nil || !s.Enabled {
		return err
	} else if s.follows() {
		return followRound(ctx, d, conn, s, naive)
	}
	// a flow the assistant published (it has no route to the queue) is written now
	if err := gitCatchUp(ctx, d); err != nil {
		return err
	}
	// the settings and the queue as one moment: entries queued for a new place are never pushed
	// to the old one
	snap, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer snap.Rollback(context.WithoutCancel(ctx)) //nolint:errcheck
	s, err := readGit(ctx, snap)
	if err != nil || !s.writes() {
		return err
	}
	rows, err := snap.Query(ctx, `SELECT id, kind, path, old_path, content, message, author_name, author_email, created_at,
		attempts, next_try_at FROM git_outbox WHERE done_at IS NULL ORDER BY id LIMIT $1`, gitBatch)
	if err != nil {
		return err
	}
	var entries []gitEntry
	var firstNext *time.Time
	for rows.Next() {
		var e gitEntry
		var next *time.Time
		if err := rows.Scan(&e.id, &e.kind, &e.path, &e.oldPath, &e.content, &e.message, &e.authorName, &e.authorEmail,
			&e.createdAt, &e.attempts, &next); err != nil {
			rows.Close()
			return err
		}
		if len(entries) == 0 {
			firstNext = next
		}
		entries = append(entries, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(entries) == 0 {
		return err
	}
	if err := snap.Commit(ctx); err != nil { // read: the connection writes again below
		return err
	}
	// in order: the first one waiting holds the others back
	if firstNext != nil && firstNext.After(naive) {
		return nil
	}
	changes := make([]flowgit.Change, 0, len(entries))
	for i, e := range entries {
		c, err := changeOf(e)
		if err != nil {
			if i == 0 {
				return gitFailed(ctx, conn, e, naive, err)
			}
			entries = entries[:i] // the ones before it are written; it waits first next time
			break
		}
		changes = append(changes, c)
	}
	rem, err := remoteOf(d, s)
	if err != nil {
		return gitFailed(ctx, conn, entries[0], naive, err)
	}
	rem.Folder, rem.Writer, rem.Also = s.Folder, gitWriter(d), gitWriterAlso(d)
	write := func(changes []flowgit.Change) (shas []string, err error) {
		for try := 1; ; try++ {
			wctx, cancel := context.WithTimeout(ctx, gitTimeout)
			shas, err = flowgit.Apply(wctx, rem, changes, now)
			cancel()
			if !errors.Is(err, flowgit.ErrMoved) || try >= gitTries {
				return shas, err
			}
		}
	}
	shas, err := write(changes)
	if err != nil && len(changes) > 1 && !errors.Is(err, flowgit.ErrMoved) && ctx.Err() == nil {
		// the push as a whole is refused (a hook, a secret scanner): the first one alone says
		// whether it is the one refused; when it is not, it is written and the next round
		// tries the others, so the error stays on the commit it is about, the one skipped
		entries, changes = entries[:1], changes[:1]
		shas, err = write(changes)
	}
	if err != nil {
		return gitFailed(ctx, conn, entries[0], naive, err)
	}
	// pushed: recorded even when the orchestrator is stopping (else they would be made again)
	ctx = context.WithoutCancel(ctx)
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// the settings changed while the commits were written (another repository, branch or
		// folder): what waited was dropped for it, and «every flow» waits for the new place
		cur, err := readGitForUpdate(ctx, tx)
		if err != nil || !cur.writes() || cur.URL != s.URL || cur.Branch != s.Branch || cur.Folder != s.Folder {
			return err
		}
		for i, e := range entries {
			// written: the entry stays as a record, without the file
			if _, err := tx.Exec(ctx, `UPDATE git_outbox SET done_at = $2, commit_sha = $3, last_error = NULL, next_try_at = NULL,
				content = NULL WHERE id = $1 AND done_at IS NULL`, e.id, naive, nilIfBlank(shas[i])); err != nil {
				return err
			}
		}
		last := shas[len(shas)-1]
		_, err = tx.Exec(ctx, `UPDATE git_settings SET last_commit = coalesce($1, last_commit), last_commit_at = $2,
			last_error = NULL, last_error_at = NULL WHERE id = 1`, nilIfBlank(last), naive)
		return err
	})
}

func changeOf(e gitEntry) (flowgit.Change, error) {
	c := flowgit.Change{Kind: e.kind, Message: e.message}
	if e.authorName != nil && *e.authorName != "" {
		c.Author = object.Signature{Name: *e.authorName}
		if e.authorEmail != nil {
			c.Author.Email = *e.authorEmail
		}
	}
	str := func(s *string) string {
		if s == nil {
			return ""
		}
		return *s
	}
	switch e.kind {
	case "write":
		c.Path, c.OldPath, c.Content = str(e.path), str(e.oldPath), []byte(str(e.content))
	case "remove":
		c.Path = str(e.path)
	case "all":
		c.Folder = str(e.path)
		var files map[string]string
		if err := json.Unmarshal([]byte(str(e.content)), &files); err != nil {
			return c, fmt.Errorf("entry %d: its files cannot be read: %w", e.id, err)
		}
		c.Files = make(map[string][]byte, len(files))
		for p, body := range files {
			c.Files[p] = []byte(body)
		}
	default:
		return c, fmt.Errorf("entry %d: no such kind %q", e.id, e.kind)
	}
	return c, nil
}

// gitFailed keeps the error on the settings and on the first entry, which waits longer each
// time: 15 s, 30 s, 1 min… up to 10 minutes.
func gitFailed(ctx context.Context, conn *pgxpool.Conn, first gitEntry, now time.Time, cause error) error {
	wait := 15 * time.Second << min(first.attempts, 10)
	if wait > gitWaitMax || wait <= 0 {
		wait = gitWaitMax
	}
	why := scClip(cause.Error(), 1000)
	ctx = context.WithoutCancel(ctx)
	if _, err := conn.Exec(ctx, `UPDATE git_outbox SET attempts = attempts + 1, next_try_at = $2, last_error = $3 WHERE id = $1`,
		first.id, now.Add(wait), why); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, `UPDATE git_settings SET last_error = $1, last_error_at = $2 WHERE id = 1`, why, now); err != nil {
		return err
	}
	return cause
}

// gitWriter is this installation as the folder it writes names it (flowgit.WriterFile), and as
// a flow's file says where it was exported (exported_from.installation): set by GIT__WRITER_ID,
// or a print of the installation's first key (two installations with their own keys never share
// one; a copy of the database run with the same key does: docs/integrations/git.md).
func gitWriter(d *Deps) string {
	if id := strings.TrimSpace(os.Getenv("GIT__WRITER_ID")); id != "" {
		return id
	}
	prints := keyPrints(d)
	if len(prints) == 0 {
		return ""
	}
	return prints[0]
}

// gitWriterAlso are the other names this installation had: the prints of its other keys (the
// key rotated, «new,old», the folder written with the old one is still its own).
func gitWriterAlso(d *Deps) []string {
	prints := keyPrints(d)
	if strings.TrimSpace(os.Getenv("GIT__WRITER_ID")) == "" && len(prints) > 0 {
		return prints[1:]
	}
	return prints
}

func keyPrints(d *Deps) []string {
	var out []string
	for _, key := range strings.Split(d.Config.FernetKey, ",") {
		if key = strings.TrimSpace(key); key != "" {
			sum := sha256.Sum256([]byte("tabularia git writer\x00" + key))
			out = append(out, "tabularia-"+hex.EncodeToString(sum[:8]))
		}
	}
	return out
}

// gitCatchUp queues the file of a flow the assistant created and published (Python, which writes
// no queue entry: services/agent/flow_tools.py _publish_new), as a publication would have.
func gitCatchUp(ctx context.Context, d *Deps) error {
	rows, err := d.DB.Query(ctx, `SELECT f.id, f.published_by FROM flows f JOIN flow_versions v ON v.flow_id = f.id
		AND v.version = f.published_version WHERE f.git_path IS NULL AND NOT f.git_managed AND f.published_definition IS NOT NULL
		AND v.publish_message = 'created by the assistant' ORDER BY f.id LIMIT 20`)
	if err != nil {
		return err
	}
	type due struct {
		id int64
		by *int64
	}
	var all []due
	for rows.Next() {
		var x due
		if err := rows.Scan(&x.id, &x.by); err != nil {
			rows.Close()
			return err
		}
		all = append(all, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, x := range all {
		u, err := loadUserOpt(ctx, d.DB, x.by)
		if err != nil {
			return err
		}
		q := d.jobRequest(ctx, u)
		err = pgx.BeginFunc(ctx, d.DB, func(tx pgx.Tx) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := gitQueueLocked(ctx, tx); err != nil {
				return err
			}
			f, err := scanFlow(tx.QueryRow(ctx, `SELECT `+flowColumns+` FROM flows WHERE id = $1 AND git_path IS NULL FOR UPDATE`, x.id))
			if err != nil || f == nil || f.PublishedDefinition == nil {
				return err
			}
			_, err = q.gitQueueWrite(tx, f, *f.PublishedDefinition, fmt.Sprintf("Publish «%s» (created by the assistant)\n\nFlow: %s",
				f.Name, f.Name), false)
			return err
		})
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			// that flow's file is not written; the queue goes on, and the panel says why
			why := scClip(fmt.Sprintf("the file of flow %d (created by the assistant) cannot be made: %v", x.id, err), 1000)
			if _, err := d.DB.Exec(ctx, `UPDATE git_settings SET last_error = $1, last_error_at = $2 WHERE id = 1`, why, nowNaive()); err != nil {
				return err
			}
		}
	}
	return nil
}
