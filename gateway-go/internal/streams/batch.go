package streams

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
)

// A batch (docs/specs/stream-consumers.md, «A batch»). The pod begins one, and gets a link to
// upload its Parquet file as the part of a list of parts whose keys the gateway chose; then it
// commits it, saying the offsets the batch started at and the first ones after it. The commit
// moves the datasource onto the list with the part AND the consumer's offsets in one
// transaction: a batch is in the datasource and its offsets are recorded, or neither.

// BatchLife is how long a batch that was begun may wait for its commit. Its part and its list
// are queued for deletion that far away when it begins, and leave the queue in the commit's
// own transaction: a batch never committed is deleted by the sweep of always.
const BatchLife = 6 * time.Hour

// expiryMargin is how close to its deletion a batch is refused: the sweep takes the rows that
// are due, and a commit must never be removing from the queue a part the sweep already took.
const expiryMargin = 10 * time.Minute

// uploadSeconds is how long the link to upload the part holds.
const uploadSeconds = 900

// Why a commit, or a begin, is refused with a 409. Each comes with the recorded offsets.
const (
	Busy     = "busy"    // a compaction of the datasource is running: try again, with the same file
	IsPaused = "paused"  // the consumer is not on
	Expired  = "expired" // the batch waited too long: begin another, upload again
	Stale    = "stale"   // the batch did not start at the recorded offsets: start again from them
)

// Refusal is a batch refused: a 409 with its Code and the recorded Offsets, or a 4xx with the
// sentence of what is wrong with the batch itself.
type Refusal struct {
	Status  int
	Code    string
	Detail  string
	Offsets map[int32]int64
}

// Beginner is a pool, or a transaction (whose Begin is a savepoint): what a batch is written in.
type Beginner interface {
	Querier
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Env is what a batch is begun and committed with.
type Env struct {
	DB     Beginner
	Engine *engine.Client
	Bucket string // the engine's bucket
	// Grace is how long after it was replaced a list of parts is deleted: the gateway's own
	// grace for every replaced object, longer than any run.
	Grace time.Duration
	Now   func() time.Time
}

func (e Env) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}

// Begun is a batch the pod may now upload.
type Begun struct {
	Batch     string `json:"batch"`
	UploadURL string `json:"upload_url"`
	ExpiresIn int    `json:"expires_in"`
}

var batchName = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}$`)

// keysOf are the list and the part of the batch `name` of the datasource.
func keysOf(dsID int64, name string) (manifest, part string) {
	manifest = fmt.Sprintf("datasets/%d/%s.parts.json", dsID, name)
	return manifest, runlaunch.PartKeyOf(manifest)
}

func queuedReason(c *Consumer, name string) string {
	return fmt.Sprintf("stream consumer %d: batch %s not committed", c.ID, name)
}

// Begin opens a batch of the consumer: its keys are chosen and queued for deletion a BatchLife
// away, and the engine signs the link to upload the part.
func Begin(ctx context.Context, env Env, c *Consumer) (*Begun, *Refusal, error) {
	if c.DatasourceID == nil {
		return nil, &Refusal{Status: http.StatusConflict, Code: IsPaused, Detail: "The consumer has no datasource to feed"}, nil
	}
	if c.State != Active {
		offsets, err := Offsets(ctx, env.DB, c.ID)
		if err != nil {
			return nil, nil, err
		}
		return nil, &Refusal{Status: http.StatusConflict, Code: IsPaused, Detail: "The consumer is not on", Offsets: offsets}, nil
	}
	manifest := runlaunch.ManifestKey(*c.DatasourceID)
	part := runlaunch.PartKeyOf(manifest)
	name := strings.TrimSuffix(manifest[strings.LastIndex(manifest, "/")+1:], ".parts.json")
	now := env.now()
	// queued before anything can be uploaded: whatever happens to the pod, the sweep finds them
	for _, key := range []string{part, manifest} {
		if _, err := env.DB.Exec(ctx, `INSERT INTO pending_blob_deletions (bucket, key, reason, delete_after, created_at, with_parts)
			VALUES ($1, $2, $3, $4, $5, false)`, env.Bucket, key, queuedReason(c, name), now.Add(BatchLife), now); err != nil {
			return nil, nil, err
		}
	}
	cctx, cancel := context.WithTimeout(ctx, engine.Check)
	defer cancel()
	res, raw, err := env.Engine.JSON(cctx, http.MethodPost, "/files/upload-link",
		map[string]any{"bucket": env.Bucket, "key": part, "expires": uploadSeconds})
	if err != nil {
		return nil, nil, fmt.Errorf("the engine did not sign the upload: %w", err)
	}
	var link struct {
		URL string `json:"url"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(raw, &link) != nil || link.URL == "" {
		return nil, nil, fmt.Errorf("the engine did not sign the upload (%d): %s", res.StatusCode, cut(raw, 300))
	}
	return &Begun{Batch: name, UploadURL: link.URL, ExpiresIn: uploadSeconds}, nil, nil
}

// CommitInput is what the pod says of the batch it uploaded: its rows, the offsets it started
// at (From) and the first ones after it (To), by partition.
type CommitInput struct {
	Rows int64           `json:"rows"`
	From map[int32]int64 `json:"from"`
	To   map[int32]int64 `json:"to"`
}

// Committed is a batch that is in the datasource.
type Committed struct {
	Rows    int64           `json:"rows"`  // the datasource's, now
	Parts   int64           `json:"parts"` // the parts it is kept in, now
	Offsets map[int32]int64 `json:"offsets"`
}

func (in CommitInput) wrong() string {
	if in.Rows <= 0 {
		return "a batch has rows"
	}
	if len(in.From) == 0 || len(in.From) != len(in.To) {
		return "a batch says the offsets it starts at and the ones after it, for the same partitions"
	}
	moved := false
	for p, from := range in.From {
		to, ok := in.To[p]
		if !ok || from < 0 || to < from {
			return "a batch says the offsets it starts at and the ones after it, for the same partitions"
		}
		moved = moved || to > from
	}
	if !moved {
		return "a batch moves at least one partition"
	}
	return ""
}

var errRefused = errors.New("refused") // rolls the transaction back; the refusal is the answer

// Commit adds the batch's part to the consumer's datasource and moves its offsets, in one
// transaction, in line with every other writer of the datasource. A refusal changes nothing.
func Commit(ctx context.Context, env Env, consumerID int64, batch string, in CommitInput) (*Committed, *Refusal, error) {
	if !batchName.MatchString(batch) {
		return nil, &Refusal{Status: http.StatusNotFound, Detail: "No such batch"}, nil
	}
	if said := in.wrong(); said != "" {
		return nil, &Refusal{Status: http.StatusUnprocessableEntity, Detail: said}, nil
	}
	// the datasource's id is needed to take its place in line; the consumer is read again, locked, once there
	first, err := Get(ctx, env.DB, consumerID)
	if err != nil {
		return nil, nil, err
	}
	if first == nil || first.DatasourceID == nil {
		return nil, &Refusal{Status: http.StatusNotFound, Detail: "No such consumer"}, nil
	}
	dsID := *first.DatasourceID
	manifest, part := keysOf(dsID, batch)

	var done *Committed
	var refusal *Refusal
	refuse := func(tx pgx.Tx, status int, code, detail string) error {
		offsets, err := Offsets(ctx, tx, consumerID)
		if err != nil {
			return err
		}
		refusal = &Refusal{Status: status, Code: code, Detail: detail, Offsets: offsets}
		return errRefused
	}
	tx, err := env.DB.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	err = func() error {
		if err := runlaunch.InLine(ctx, tx, dsID); err != nil {
			return err
		}
		if live, _, err := runlaunch.LiveWriter(ctx, tx, dsID); err != nil {
			return err
		} else if live != 0 {
			return refuse(tx, http.StatusConflict, Busy, "The datasource is being compacted")
		}
		var state string
		var consumerDS *int64
		if err := tx.QueryRow(ctx, `SELECT state, datasource_id FROM stream_consumers WHERE id = $1 FOR UPDATE`, consumerID).
			Scan(&state, &consumerDS); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				refusal = &Refusal{Status: http.StatusNotFound, Detail: "No such consumer"}
				return errRefused
			}
			return err
		}
		if consumerDS == nil || *consumerDS != dsID {
			refusal = &Refusal{Status: http.StatusNotFound, Detail: "No such batch"}
			return errRefused
		}
		if state != Active {
			return refuse(tx, http.StatusConflict, IsPaused, "The consumer is not on")
		}
		// the batch's two rows in the deletion queue: they are what says it was begun, and is still in time
		now := env.now()
		rows, err := tx.Query(ctx, `SELECT id, delete_after FROM pending_blob_deletions WHERE bucket = $1 AND key IN ($2, $3) FOR UPDATE`,
			env.Bucket, part, manifest)
		if err != nil {
			return err
		}
		var queued []int64
		inTime := true
		for rows.Next() {
			var id int64
			var due time.Time
			if err := rows.Scan(&id, &due); err != nil {
				rows.Close()
				return err
			}
			queued = append(queued, id)
			inTime = inTime && due.After(now.Add(expiryMargin))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(queued) != 2 || !inTime {
			return refuse(tx, http.StatusConflict, Expired, "The batch waited too long to be committed: begin another")
		}
		recorded := map[int32]int64{}
		orows, err := tx.Query(ctx, `SELECT partition, next_offset FROM stream_offsets WHERE consumer_id = $1 FOR UPDATE`, consumerID)
		if err != nil {
			return err
		}
		for orows.Next() {
			var p int32
			var o int64
			if err := orows.Scan(&p, &o); err != nil {
				orows.Close()
				return err
			}
			recorded[p] = o
		}
		orows.Close()
		if err := orows.Err(); err != nil {
			return err
		}
		for p, from := range in.From {
			// a partition with no row yet is wherever the consumer starts it
			if at, known := recorded[p]; known && at != from {
				return refuse(tx, http.StatusConflict, Stale, fmt.Sprintf("Partition %d is at offset %d, and the batch starts at %d", p, at, from))
			}
		}
		var bucket, key string
		if err := tx.QueryRow(ctx, `SELECT bucket, key FROM datasources WHERE id = $1 FOR UPDATE`, dsID).Scan(&bucket, &key); err != nil {
			return err
		}
		if key != "" && bucket != env.Bucket {
			refusal = &Refusal{Status: http.StatusUnprocessableEntity, Detail: "The datasource is not in the engine's bucket"}
			return errRefused
		}
		// the engine checks the part against the datasource and writes the next list: here, in
		// line, because the list is the version the datasource points at NOW plus this part
		cctx, cancel := context.WithTimeout(ctx, engine.Check)
		res, raw, err := env.Engine.JSON(cctx, http.MethodPost, "/files/append-part",
			map[string]any{"bucket": env.Bucket, "key": key, "part_key": part, "manifest_key": manifest})
		cancel()
		if err != nil {
			return fmt.Errorf("the engine did not add the part: %w", err)
		}
		if res.StatusCode == http.StatusUnprocessableEntity || res.StatusCode == http.StatusNotFound {
			refusal = &Refusal{Status: http.StatusUnprocessableEntity, Detail: engineDetail(raw)}
			return errRefused
		}
		var added struct {
			Appended bool            `json:"appended"`
			Key      string          `json:"key"`
			Rows     int64           `json:"rows"`
			Added    int64           `json:"rows_added"`
			Parts    int64           `json:"parts"`
			Columns  json.RawMessage `json:"columns"`
		}
		if res.StatusCode != http.StatusOK || json.Unmarshal(raw, &added) != nil || !added.Appended || added.Key != manifest {
			return fmt.Errorf("the engine did not add the part (%d): %s", res.StatusCode, cut(raw, 300))
		}
		if added.Added != in.Rows {
			refusal = &Refusal{Status: http.StatusUnprocessableEntity,
				Detail: fmt.Sprintf("The part holds %d rows and the batch says %d", added.Added, in.Rows)}
			return errRefused
		}
		if _, err := tx.Exec(ctx, `UPDATE datasources SET bucket = $2, key = $3, rows = $4, columns = $5, refreshed_at = $6, updated_at = $6
			WHERE id = $1`, dsID, env.Bucket, manifest, added.Rows, pyColumns(added.Columns), now); err != nil {
			return err
		}
		for p, to := range in.To {
			if _, err := tx.Exec(ctx, `INSERT INTO stream_offsets (consumer_id, partition, next_offset, updated_at) VALUES ($1, $2, $3, $4)
				ON CONFLICT (consumer_id, partition) DO UPDATE SET next_offset = EXCLUDED.next_offset, updated_at = EXCLUDED.updated_at`,
				consumerID, p, to, now); err != nil {
				return err
			}
			recorded[p] = to
		}
		// the batch is the datasource's now: its part and its list leave the deletion queue
		if _, err := tx.Exec(ctx, `DELETE FROM pending_blob_deletions WHERE id = ANY($1)`, queued); err != nil {
			return err
		}
		if runlaunch.InParts(key) {
			// the list before: its parts are the new list's too, so it goes alone
			if _, err := tx.Exec(ctx, `INSERT INTO pending_blob_deletions (bucket, key, reason, delete_after, created_at, with_parts)
				VALUES ($1, $2, $3, $4, $5, false)`, bucket, key, fmt.Sprintf("datasource %d: list of parts replaced by a batch", dsID),
				now.Add(env.Grace), now); err != nil {
				return err
			}
		}
		last, _ := json.Marshal(map[string]any{"batch": batch, "rows": in.Rows, "from": in.From, "to": in.To})
		if _, err := tx.Exec(ctx, `INSERT INTO stream_status (consumer_id, batches, rows, last_batch_at, last_batch) VALUES ($1, 1, $2, $3, $4)
			ON CONFLICT (consumer_id) DO UPDATE SET batches = stream_status.batches + 1, rows = stream_status.rows + EXCLUDED.rows,
				last_batch_at = EXCLUDED.last_batch_at, last_batch = EXCLUDED.last_batch`, consumerID, in.Rows, now, string(last)); err != nil {
			return err
		}
		done = &Committed{Rows: added.Rows, Parts: added.Parts, Offsets: recorded}
		return tx.Commit(ctx)
	}()
	if errors.Is(err, errRefused) {
		return nil, refusal, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return done, nil, nil
}

// pyColumns is the engine's list of columns as the catalog keeps it: the text Python's json.dumps
// writes, as every import leaves it in datasources.columns.
func pyColumns(raw json.RawMessage) string {
	v, err := pyjson.Loads(string(raw))
	if err != nil {
		return "[]"
	}
	if _, isList := v.([]any); !isList {
		return "[]"
	}
	s, err := pyjson.Dumps(v, pyjson.Options{EnsureASCII: true})
	if err != nil {
		return "[]"
	}
	return s
}

// engineDetail is the sentence of an engine's refusal ({"detail": "…"}).
func engineDetail(raw []byte) string {
	var d struct {
		Detail string `json:"detail"`
	}
	if json.Unmarshal(raw, &d) == nil && d.Detail != "" {
		return d.Detail
	}
	return cut(raw, 500)
}

func cut(raw []byte, n int) string {
	s := strings.ToValidUTF8(string(raw), "�")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
