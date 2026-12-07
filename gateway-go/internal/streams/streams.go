// Package streams is the gateway's side of the consumers of a stream
// (docs/specs/stream-consumers.md): a topic of a Kafka connection read by a pod of its own
// and added, a batch at a time, to a datasource. Here are the consumer as the catalog keeps
// it, the token its pod speaks with, and a batch: begun, uploaded by the pod, committed.
package streams

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapiwire"
)

// PodTokenPrefix starts the token of a consumer's pod: random, kept only as its sha-256, good
// for that consumer's own routes and nothing else.
const PodTokenPrefix = "tsp_"

// The states of a consumer.
const (
	Draft  = "draft"
	Active = "active"
	Paused = "paused"
)

// Querier is what reads and writes the catalog: a pool, a connection or a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Consumer is a row of stream_consumers, as a batch needs it.
type Consumer struct {
	ID, ProjectID int64
	Name, State   string
	DatasourceID  *int64
	// the datasource of the messages it sets aside (docs/specs/stream-rejects.md)
	RejectsDatasourceID *int64
}

// Get is the consumer `id`, nil when there is none.
func Get(ctx context.Context, q Querier, id int64) (*Consumer, error) {
	var c Consumer
	err := q.QueryRow(ctx, `SELECT id, project_id, name, state, datasource_id, rejects_datasource_id FROM stream_consumers WHERE id = $1`, id).
		Scan(&c.ID, &c.ProjectID, &c.Name, &c.State, &c.DatasourceID, &c.RejectsDatasourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ErrNotOn is a consumer that is not on (or no longer there): its pod gets no token.
var ErrNotOn = errors.New("the consumer is not on")

// RotatePodToken makes a new token for the pod of a consumer that is on and keeps its sha-256:
// the token before stops at once. It is returned to be put in the pod's Secret, and never kept.
func RotatePodToken(ctx context.Context, q Querier, id int64) (string, error) {
	token, err := dataapiwire.Random(PodTokenPrefix)
	if err != nil {
		return "", err
	}
	tag, err := q.Exec(ctx, `UPDATE stream_consumers SET pod_token_hash = $2 WHERE id = $1 AND state = $3`, id, dataapiwire.Hash(token), Active)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() != 1 {
		return "", fmt.Errorf("stream consumer %d: %w", id, ErrNotOn)
	}
	return token, nil
}

// ByPodToken is the consumer `id` when `token` is its pod's token; nil otherwise (no such
// consumer, no token yet, another one's, or not a token at all).
func ByPodToken(ctx context.Context, q Querier, id int64, token string) (*Consumer, error) {
	if !dataapiwire.WellFormed(token, PodTokenPrefix) {
		return nil, nil
	}
	var hash *string
	err := q.QueryRow(ctx, `SELECT pod_token_hash FROM stream_consumers WHERE id = $1`, id).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if hash == nil || !dataapiwire.SameHash(*hash, dataapiwire.Hash(token)) {
		return nil, nil
	}
	return Get(ctx, q, id)
}

// Offsets are the offsets recorded for the consumer: for each partition, the first offset that
// is not in its datasource yet. A partition with no row has none recorded.
func Offsets(ctx context.Context, q Querier, id int64) (map[int32]int64, error) {
	rows, err := q.Query(ctx, `SELECT partition, next_offset FROM stream_offsets WHERE consumer_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int32]int64{}
	for rows.Next() {
		var p int32
		var o int64
		if err := rows.Scan(&p, &o); err != nil {
			return nil, err
		}
		out[p] = o
	}
	return out, rows.Err()
}
