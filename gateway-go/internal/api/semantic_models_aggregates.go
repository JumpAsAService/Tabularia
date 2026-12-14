package api

// The aggregate files of a model's run (docs/specs/semantic-models.md, «Aggregates»): what the run does with them when
// it closes. The task writes them beside the table (`side_outputs`); the run's record (`runs.script`) says where each is,
// and the question asks the files of the run the materialized table comes from (semanticmodels.FlatFor).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// closeSemanticAggregates is what a run of a semantic model does with its aggregate files as it closes, in the
// transaction that closes it. `kept` is a run that succeeded and was not refused by the table's data contract:
//
//   - kept: the rows of each file (the task answers them) go into the record, so that a question may prefer the smallest
//     file, and the files of the previous successful run, which nothing reads any more, are queued for deletion;
//   - not kept (it failed, was stopped, or its table was refused): the files it may have written are queued for deletion,
//     since nothing will ever point at them. A file that was never written is not an error to delete.
func (q *request) closeSemanticAggregates(tx pgx.Tx, run *runRow, kept bool, result pyjson.Object) error {
	if run.Kind != "semantic" || run.SemanticModelID == nil {
		return nil
	}
	rec := semanticmodels.ParseRunRecord(run.Script)
	if rec == nil || len(rec.Aggregates) == 0 {
		return nil
	}
	if !kept {
		for _, a := range rec.Aggregates {
			if err := q.dropObject(tx, run.OutputBucket, a.Key, fmt.Sprintf("run %d of a semantic model did not succeed", run.ID)); err != nil {
				return err
			}
		}
		return nil
	}
	rows := map[string]int64{}
	if list, ok := result.Value("side_outputs").([]any); ok {
		for _, item := range list {
			if o, ok := item.(pyjson.Object); ok {
				if key, isStr := o.Value("key").(string); isStr {
					if n, isInt := o.Value("rows").(int64); isInt {
						rows[key] = n
					}
				}
			}
		}
	}
	for i := range rec.Aggregates {
		if n, ok := rows[rec.Aggregates[i].Key]; ok {
			rec.Aggregates[i].Rows = &n
		}
	}
	script, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE runs SET script = $2 WHERE id = $1`, run.ID, string(script)); err != nil {
		return err
	}
	var previous *string
	err = tx.QueryRow(q.ctx, `SELECT script FROM runs WHERE semantic_model_id = $1 AND kind = 'semantic' AND status = 'SUCCESS' AND id < $2
		ORDER BY id DESC LIMIT 1`, *run.SemanticModelID, run.ID).Scan(&previous)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if old := semanticmodels.ParseRunRecord(previous); old != nil {
		for _, a := range old.Aggregates {
			if err := q.dropObject(tx, run.OutputBucket, a.Key, fmt.Sprintf("replaced by the aggregates of run %d", run.ID)); err != nil {
				return err
			}
		}
	}
	return nil
}

// semanticFilesReason is how the queue of the files to delete names the aggregate files of a deleted model: by it a
// restore takes them out of the queue, and «delete now» of the trash makes them due.
func semanticFilesReason(model int64) string {
	return "semantic model " + strconv.FormatInt(model, 10) + " deleted"
}

// semanticAggregateFiles are the aggregate files the model's latest successful run wrote (the ones a question reads),
// with their bucket: what nothing points at once the model is gone.
func (d *Deps) semanticAggregateFiles(ctx context.Context, modelID int64) (string, []string, error) {
	var bucket string
	var script *string
	err := d.DB.QueryRow(ctx, `SELECT output_bucket, script FROM runs WHERE semantic_model_id = $1 AND kind = 'semantic' AND status = 'SUCCESS'
		ORDER BY id DESC LIMIT 1`, modelID).Scan(&bucket, &script)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	var keys []string
	if rec := semanticmodels.ParseRunRecord(script); rec != nil {
		for _, a := range rec.Aggregates {
			keys = append(keys, a.Key)
		}
	}
	return bucket, keys, nil
}

// queueSemanticFiles queues the aggregate files of a model that was just deleted: in the trash they stay for the item's
// days (a restore takes them out of the queue, and a model restored without them is asked from its table until the
// next run), and then for the grace of always.
func (d *Deps) queueSemanticFiles(ctx context.Context, modelID int64, bucket string, keys []string, kept bool) error {
	now := time.Now().UTC()
	grace := d.blobGrace()
	if kept {
		grace += time.Duration(d.trashDays()) * 24 * time.Hour
	}
	for _, key := range keys {
		if _, err := d.DB.Exec(ctx, `INSERT INTO pending_blob_deletions (bucket, key, delete_after, reason, created_at, with_parts)
			VALUES ($1, $2, $3, $4, $5, false)`, bucket, key, now.Add(grace), semanticFilesReason(modelID), now); err != nil {
			return err
		}
	}
	return nil
}
