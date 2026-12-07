package streams

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
)

// A consumer's small parts merged (docs/specs/stream-compaction.md). In two steps: the engine
// writes the merged file without touching the datasource (as long as it takes, batches keep
// arriving); then, in the datasource's line as a batch's commit, the list is written again with
// the merged parts replaced by it. Batches committed between the two only added parts after
// them, and stay; a compaction, or anything else that changed those parts, drops the merged file.

// MergeWait is how long the engine may take to write a merged file.
const MergeWait = 30 * time.Minute

// MergeLock is the advisory lock (MergeLock, datasource) one merge of a datasource holds.
const MergeLock = 7_402_165

// Merge merges the newest small parts of the datasource dsID, when there are enough of them by
// the consumer's settings. It answers whether the datasource changed.
func Merge(ctx context.Context, env Env, dsID int64, s Settings) (bool, error) {
	var key string
	if err := env.DB.QueryRow(ctx, `SELECT key FROM datasources WHERE id = $1`, dsID).Scan(&key); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if !runlaunch.InParts(key) {
		return false, nil
	}
	manifest := runlaunch.ManifestKey(dsID)
	part := runlaunch.PartKeyOf(manifest)
	now := env.now()
	// queued before anything is written: a merge that never ends leaves nothing behind
	var queued []int64
	for _, k := range []string{part, manifest} {
		var id int64
		if err := env.DB.QueryRow(ctx, `INSERT INTO pending_blob_deletions (bucket, key, reason, delete_after, created_at, with_parts)
			VALUES ($1, $2, $3, $4, $5, false) RETURNING id`, env.Bucket, k, fmt.Sprintf("datasource %d: a merge of its parts not swapped", dsID),
			now.Add(BatchLife), now).Scan(&id); err != nil {
			return false, err
		}
		queued = append(queued, id)
	}
	unqueue := func() {
		_, _ = env.DB.Exec(context.WithoutCancel(ctx), `DELETE FROM pending_blob_deletions WHERE id = ANY($1)`, queued)
	}
	mctx, cancel := context.WithTimeout(ctx, MergeWait)
	res, raw, err := env.Engine.JSON(mctx, http.MethodPost, "/files/merge-tail", map[string]any{"bucket": env.Bucket, "key": key,
		"part_key": part, "below_bytes": s.MergeBelowMB << 20, "at_least": s.MergeParts})
	cancel()
	if err != nil {
		return false, fmt.Errorf("the engine did not merge the parts: %w", err)
	}
	var merged struct {
		Merged   bool     `json:"merged"`
		Replaced []string `json:"replaced"`
		Part     struct {
			Key   string `json:"key"`
			Rows  int64  `json:"rows"`
			Bytes int64  `json:"bytes"`
		} `json:"part"`
	}
	if res.StatusCode != http.StatusOK || json.Unmarshal(raw, &merged) != nil {
		return false, fmt.Errorf("the engine did not merge the parts (%d): %s", res.StatusCode, cut(raw, 300))
	}
	if !merged.Merged {
		unqueue() // nothing was written
		return false, nil
	}
	if merged.Part.Key != part || len(merged.Replaced) < 2 {
		return false, fmt.Errorf("the engine merged into another part than asked: %s", merged.Part.Key)
	}

	swapped := false
	err = pgx.BeginFunc(ctx, env.DB, func(tx pgx.Tx) error {
		if err := runlaunch.InLine(ctx, tx, dsID); err != nil {
			return err
		}
		if live, _, err := runlaunch.LiveWriter(ctx, tx, dsID); err != nil || live != 0 {
			return err // a compaction is writing it: the merged file goes with the queue
		}
		var bucket, now string
		if err := tx.QueryRow(ctx, `SELECT bucket, key FROM datasources WHERE id = $1 FOR UPDATE`, dsID).Scan(&bucket, &now); err != nil {
			return err
		}
		if bucket != env.Bucket || !runlaunch.InParts(now) {
			return nil
		}
		cctx, cancel := context.WithTimeout(ctx, engine.Check)
		res, raw, err := env.Engine.JSON(cctx, http.MethodPost, "/files/replace-parts", map[string]any{"bucket": env.Bucket, "key": now,
			"replaced": merged.Replaced, "part": merged.Part, "manifest_key": manifest})
		cancel()
		if err != nil {
			return fmt.Errorf("the engine did not replace the parts: %w", err)
		}
		if res.StatusCode == http.StatusConflict {
			return nil // the parts are no longer a run of the list: the merged file goes with the queue
		}
		var written struct {
			Key  string `json:"key"`
			Rows int64  `json:"rows"`
		}
		if res.StatusCode != http.StatusOK || json.Unmarshal(raw, &written) != nil || written.Key != manifest {
			return fmt.Errorf("the engine did not replace the parts (%d): %s", res.StatusCode, cut(raw, 300))
		}
		at := env.now()
		if _, err := tx.Exec(ctx, `UPDATE datasources SET key = $2, rows = $3, updated_at = $4 WHERE id = $1`,
			dsID, manifest, written.Rows, at); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM pending_blob_deletions WHERE id = ANY($1)`, queued); err != nil {
			return err
		}
		// the list before, alone (its other parts are the new list's), and each part merged
		for _, gone := range append([]string{now}, merged.Replaced...) {
			if _, err := tx.Exec(ctx, `INSERT INTO pending_blob_deletions (bucket, key, reason, delete_after, created_at, with_parts)
				VALUES ($1, $2, $3, $4, $5, false)`, env.Bucket, gone, fmt.Sprintf("datasource %d: replaced by a merge of its parts", dsID),
				at.Add(env.Grace), at); err != nil {
				return err
			}
		}
		swapped = true
		return nil
	})
	return swapped, err
}
