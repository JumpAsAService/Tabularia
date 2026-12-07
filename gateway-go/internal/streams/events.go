package streams

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// What happens to a consumer, for the Runs page (docs/specs/stream-consumers.md, «Piece 6»):
// its starts and stops, with who, and its failures and recoveries. Not its batches: a batch is
// not a run. A failure is written when a source (the pod's report, the cluster) turns from well
// to failing, a recovery when it turns back: a pod failing for hours is one row, not one a report.

const (
	EventStart    = "start"
	EventStop     = "stop"
	EventFailure  = "failure"
	EventRecovery = "recovery"

	// where a failure or a recovery was seen
	SourcePod     = "pod"
	SourceCluster = "cluster"
	SourceMerge   = "merge" // the merge of its datasources' small parts (stream-compaction.md)

	// EventDays is how long an event is kept.
	EventDays = 90
	// eventDetailMax is the characters an event's detail keeps.
	eventDetailMax = 2000
)

// Event is a row of stream_events.
type Event struct {
	ID         int64     `json:"id"`
	ConsumerID int64     `json:"consumer_id"`
	Kind       string    `json:"kind"`
	Source     string    `json:"source"`
	ActorID    *int64    `json:"actor_id"`
	Detail     string    `json:"detail"`
	At         time.Time `json:"at"`
}

// AddEvent writes an event; actor is who started or stopped the consumer (nil for the rest).
func AddEvent(ctx context.Context, q Querier, consumer int64, kind, source string, actor *int64, detail string, at time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO stream_events (consumer_id, kind, source, actor_id, detail, at)
		SELECT $1, $2, $3, $4, $5, $6 WHERE EXISTS (SELECT 1 FROM stream_consumers WHERE id = $1)`,
		consumer, kind, source, actor, cutDetail(detail), at.UTC())
	return err
}

// Failing is what is wrong in a report: its error, or why it stopped reading; "" when nothing.
// A pod that stops because it is being stopped (its last report, «stopped» with no reason) is
// not failing.
func (r *Report) Failing() string {
	switch {
	case r.Error != "":
		return r.Error
	case r.Stopped != nil && r.Stopped.Reason != "":
		return r.Stopped.Reason
	}
	return ""
}

// Working says whether a report shows the pod at work: reading or committing a batch.
func (r *Report) Working() bool {
	return r.Failing() == "" && (r.Doing == "reading" || r.Doing == "committing")
}

// NoteHealth writes a failure when the source turns from well to failing (failing ≠ ""), a
// recovery when a failing source is at work again; nothing otherwise. The source's last failure
// or recovery says which way it was, and a start or a stop since begins afresh: a failure before
// a stop is closed by it. Only for a consumer that is on: one stopped meanwhile fails no more.
func NoteHealth(ctx context.Context, q Querier, consumer int64, source, failing string, working bool, at time.Time) error {
	var last string
	err := q.QueryRow(ctx, `SELECT kind FROM stream_events WHERE consumer_id = $1
		AND (source = $2 AND kind IN ($3, $4) OR kind IN ($5, $6)) ORDER BY at DESC, id DESC LIMIT 1`,
		consumer, source, EventFailure, EventRecovery, EventStart, EventStop).Scan(&last)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	kind, detail := "", ""
	switch {
	case failing != "" && last != EventFailure:
		kind, detail = EventFailure, failing
	case failing == "" && working && last == EventFailure:
		kind = EventRecovery
	default:
		return nil
	}
	_, err = q.Exec(ctx, `INSERT INTO stream_events (consumer_id, kind, source, actor_id, detail, at)
		SELECT $1, $2, $3, NULL, $4, $5 WHERE EXISTS (SELECT 1 FROM stream_consumers WHERE id = $1 AND state = $6)`,
		consumer, kind, source, cutDetail(detail), at.UTC(), Active)
	return err
}

// PruneEvents removes the events older than EventDays.
func PruneEvents(ctx context.Context, q Querier, now time.Time) (int64, error) {
	tag, err := q.Exec(ctx, `DELETE FROM stream_events WHERE at < $1`, now.UTC().AddDate(0, 0, -EventDays))
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func cutDetail(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "�")
	if r := []rune(s); len(r) > eventDetailMax {
		return string(r[:eventDetailMax])
	}
	return s
}
