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

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// closeSemanticAggregates is what a run of a semantic model does with its aggregate files as it closes, in the
// transaction that closes it. `kept` is a run that succeeded and was not refused by the table's data contract:
//
//   - kept: the rows of each file (the task answers them) and the automatic aggregates it chose go into the record, so
//     that a question may prefer the smallest file, and the files of the previous successful run, which nothing reads any more, are queued for deletion;
//   - not kept (it failed, was stopped, or its table was refused): the files it may have written are queued for deletion,
//     since nothing will ever point at them. A file that was never written is not an error to delete.
//
// A model deleted while the run wrote has left the run (`semantic_model_id` is empty): in the trash, the files wait there as
// the ones it had when it was deleted, for a restore to find the ones of its latest run; gone for good, they are queued.
func (q *request) closeSemanticAggregates(tx pgx.Tx, run *runRow, kept bool, result pyjson.Object) error {
	if run.Kind != semanticmodels.RunKind {
		return nil
	}
	rec := semanticmodels.ParseRunRecord(run.Script)
	if rec == nil {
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
	if len(rec.Aggregates) > 0 {
		rec.Aggregates = semanticWritten(rec.Aggregates, result)
		script, err := json.Marshal(rec)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE runs SET script = $2 WHERE id = $1`, run.ID, string(script)); err != nil {
			return err
		}
	}
	// a run that wrote none replaces them too: the author took them out, or switched the automatic ones off
	var previous *string
	var err error
	if run.SemanticModelID != nil {
		err = tx.QueryRow(q.ctx, `SELECT script FROM runs WHERE semantic_model_id = $1 AND kind = 'semantic' AND status = 'SUCCESS' AND id < $2
			ORDER BY id DESC LIMIT 1`, *run.SemanticModelID, run.ID).Scan(&previous)
	} else {
		var model, item int64
		err = tx.QueryRow(q.ctx, `SELECT i.object_id, i.id FROM trash_rows l JOIN trash_items i ON i.id = l.item_id AND i.kind = 'semantic_model'
			WHERE l.op = 'link' AND l.table_name = 'runs' AND l.column_name = 'semantic_model_id' AND l.row_id = $1 LIMIT 1`, run.ID).Scan(&model, &item)
		if errors.Is(err, pgx.ErrNoRows) { // the model is gone for good
			for _, a := range rec.Aggregates {
				if err := q.dropObject(tx, run.OutputBucket, a.Key, fmt.Sprintf("the semantic model of run %d is gone", run.ID)); err != nil {
					return err
				}
			}
			return nil
		}
		if err != nil {
			return err
		}
		for _, a := range rec.Aggregates {
			if err := q.d.queueSemanticFile(q.ctx, tx, model, run.OutputBucket, a.Key, true); err != nil {
				return err
			}
		}
		err = tx.QueryRow(q.ctx, `SELECT r.script FROM trash_rows l JOIN runs r ON r.id = l.row_id
			WHERE l.item_id = $1 AND l.op = 'link' AND l.table_name = 'runs' AND l.column_name = 'semantic_model_id'
			AND r.kind = 'semantic' AND r.status = 'SUCCESS' AND r.id < $2 ORDER BY r.id DESC LIMIT 1`, item, run.ID).Scan(&previous)
	}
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
func semanticAggregateFiles(ctx context.Context, q perm.Querier, modelID int64) (string, []string, error) {
	var bucket string
	var script *string
	err := q.QueryRow(ctx, `SELECT output_bucket, script FROM runs WHERE semantic_model_id = $1 AND kind = 'semantic' AND status = 'SUCCESS'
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

// queueSemanticFile queues an aggregate file of a deleted model: in the trash it stays for the item's
// days (a restore takes them out of the queue, and a model restored without them is asked from its table until the
// next run), and then for the grace of always.
func (d *Deps) queueSemanticFile(ctx context.Context, tx pgx.Tx, modelID int64, bucket, key string, kept bool) error {
	now := time.Now().UTC()
	grace := d.blobGrace()
	if kept {
		grace += time.Duration(d.trashDays()) * 24 * time.Hour
	}
	_, err := tx.Exec(ctx, `INSERT INTO pending_blob_deletions (bucket, key, delete_after, reason, created_at, with_parts)
		VALUES ($1, $2, $3, $4, $5, false)`, bucket, key, now.Add(grace), semanticFilesReason(modelID), now)
	return err
}
