package api

// A flow's draft and its published version (docs/specs/flow-publish.md): saving changes the
// draft; publishing makes the draft what the schedule, the flow groups and «Run now» run.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// neverPublished is what a schedule or a run of a flow never published is refused with.
const neverPublished = "This flow has never been published: open it in the editor and publish it first"

const publishMessageMax = 500

// errPublishRaced rolls back a publication another one overtook.
var errPublishRaced = errors.New("published meanwhile by someone else")

func init() {
	register("flows_publish", func(d *Deps) []server.Route {
		return []server.Route{{Method: http.MethodPost, Pattern: "/flows/{flow_id}/publish",
			Handler: server.Authed(d.Auth, "/flows/{flow_id}/publish", d.publishFlow)}}
	})
}

// publishFlow is POST /flows/{flow_id}/publish {message}: the draft becomes the published
// version. EDIT on the folder (the owner: no right of its own), and the checks of a save.
func (d *Deps) publishFlow(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "flow_id")
	if !ok {
		return
	}
	var body publishBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		server.Refuse(w, &auth.Refusal{Status: 422, Detail: "The request is not JSON"})
		return
	}
	message := strings.TrimSpace(body.Message)
	if len([]rune(message)) > publishMessageMax {
		server.Refuse(w, &auth.Refusal{Status: 422, Detail: "The message is longer than 500 characters"})
		return
	}
	q := d.req(w, r, p)
	f := q.flow(ids[0])
	if f == nil || !q.ensure(f.ProjectID, perm.Edit) || q.refused(q.acc.EnsureCanOpen(q.ctx, f.Definition)) || q.gitManagedRefused(f) {
		return
	}
	if f.PublishedDefinition != nil && *f.PublishedDefinition == f.Definition {
		// already what runs: nothing to publish. With Git on, a flow renamed or moved since moves
		// its file (docs/specs/flow-git.md)
		err := pgx.BeginFunc(q.ctx, d.DB, func(tx pgx.Tx) error {
			if err := gitQueueLocked(q.ctx, tx); err != nil {
				return err
			}
			_, err := q.gitQueueWrite(tx, f, f.Definition, fmt.Sprintf("Move «%s»\n\nFlow: %s", f.Name, f.Name), true)
			return err
		})
		if err != nil {
			q.fail(err)
			return
		}
		server.JSON(w, http.StatusOK, f.detail())
		return
	}
	draft := f.Definition
	// against what runs: a flow never published runs nothing, so all its scripts are new here
	if q.refused(q.authorizeDefinitionKeys(draft)) || q.refused(q.checkSave(f.running(), draft)) {
		return
	}
	// the flow's tests, on the draft (docs/specs/flow-tests.md): a failure stops the publication,
	// unless an administrator publishes all the same with a reason
	outcomes, err := q.runTests(f, draft, nil)
	if err != nil {
		q.fail(err)
		return
	}
	failed := 0
	for _, o := range outcomes {
		if !o.Passed {
			failed++
		}
	}
	forced := strings.TrimSpace(body.ForceReason)
	if len([]rune(forced)) > publishMessageMax {
		server.Refuse(w, &auth.Refusal{Status: 422, Detail: "The reason is longer than 500 characters"})
		return
	}
	if failed > 0 {
		admin, err := q.c.IsAdmin(q.ctx)
		if err != nil {
			q.fail(err)
			return
		}
		if forced == "" || !admin {
			server.JSON(w, http.StatusConflict, publishRefused{
				Detail: fmt.Sprintf("%d of the flow's %d tests failed: the draft is not published", failed, len(outcomes)),
				Tests:  outcomes, CanForce: admin})
			return
		}
	} else {
		forced = ""
	}
	// the draft is a version (the latest one when it was saved last)
	if _, err := q.snapshotVersion(f.ID, "edited"); err != nil {
		q.fail(err)
		return
	}
	// someone else's schedule: what runs now reads or writes more than what ran
	before := *f
	before.Definition = f.running()
	schedule := f.RunSchedule
	off := q.guardSomeoneElsesSchedule(&before, &draft, false)
	now := time.Now().UTC()
	var version int64
	raced := false
	var pinRefused *auth.Refusal
	err = pgx.BeginFunc(q.ctx, d.DB, func(tx pgx.Tx) error {
		// the Bayesian models the draft pins, as a save checks them, under their locks: taken
		// before the Git queue's, as a followed file's application takes them (writePinned)
		if ref, err := q.lockPins(tx, f.running(), draft); err != nil {
			return err
		} else if ref != nil {
			pinRefused = ref
			return errPinRefused
		}
		// then the Git queue's: its order is the order its transactions commit in
		if err := gitQueueLocked(q.ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT version FROM flow_versions WHERE flow_id = $1 AND definition = $2
			ORDER BY version DESC LIMIT 1`, f.ID, draft).Scan(&version); err != nil {
			return err
		}
		// what was published when the tests began is still what is published: two publications
		// that cross do not undo each other (the second one is asked again)
		tag, err := tx.Exec(q.ctx, `UPDATE flows SET published_definition = $2, published_version = $3, published_at = $4,
			published_by = $5 WHERE id = $1 AND published_version IS NOT DISTINCT FROM $6`,
			f.ID, draft, version, now, p.User.ID, f.PublishedVersion)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			raced = true
			return errPublishRaced
		}
		// the schedule is turned off only as it was when it was judged: a change made meanwhile
		// (its owner's, the scheduler's next slot) is kept
		if off != nil {
			tag, err := tx.Exec(q.ctx, `UPDATE flows SET run_schedule = NULL, run_scheduled_by = NULL, next_run_at = NULL
				WHERE id = $1 AND run_schedule IS NOT DISTINCT FROM $2`, f.ID, schedule)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				off = nil // changed meanwhile: not turned off, not said to be
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE flow_versions SET published_at = $3, published_by = $4, publish_message = $5,
			publish_forced_reason = $6 WHERE flow_id = $1 AND version = $2`, f.ID, version, now, p.User.ID, nilIfBlank(message),
			nilIfBlank(forced)); err != nil {
			return err
		}
		// with Git on, the publication's commit waits in the same transaction (docs/specs/flow-git.md)
		_, err = q.gitQueueWrite(tx, f, draft, publishCommitMessage(f, version, message, forced), false)
		return err
	})
	if raced {
		q.refuse(http.StatusConflict, "Someone else published this flow meanwhile: reopen it, check the draft and publish again")
		return
	}
	if pinRefused != nil {
		server.Refuse(w, pinRefused)
		return
	}
	if err != nil {
		q.fail(err)
		return
	}
	detail := pyjson.Object{{Key: "version", Value: version}, {Key: "message", Value: message},
		{Key: "tests", Value: int64(len(outcomes))}}
	if forced != "" {
		detail = append(detail, pyjson.KV{Key: "forced", Value: true}, pyjson.KV{Key: "forced_reason", Value: forced},
			pyjson.KV{Key: "tests_failed", Value: int64(failed)})
	}
	q.audit(audit.Event{Action: "flow.publish", TargetType: strp("flow"), TargetID: &f.ID, TargetLabel: &f.Name, Detail: detail})
	q.recordScheduleOff(f, off)
	if f, err = q.reread(f.ID); err != nil {
		q.fail(err)
		return
	}
	server.JSON(w, http.StatusOK, f.detail())
}

// publishBody is the body of a publication (named so that the reference draws its schema from it).
type publishBody struct {
	Message     string `json:"message"`
	ForceReason string `json:"force_reason"`
}

// publishRefused is the answer to a publication whose tests failed: what failed, and whether the
// person may publish all the same (an administrator, with a reason).
type publishRefused struct {
	Detail   string        `json:"detail"`
	Tests    []TestOutcome `json:"tests"`
	CanForce bool          `json:"can_force"`
}

func nilIfBlank(s string) any {
	if s == "" {
		return nil
	}
	return s
}
