// Package trash keeps what a deletion removes, for the days it can still be taken back
// (docs/specs/trash-map.md, trash-core.md).
//
// A deletion stays what it was, a few statements in one transaction. Each is run through a
// Keeper, which writes what the statement removes into the trash's own two tables as it
// leaves: what is kept is, by construction, what was removed. With the trash off the Keeper
// runs the statements bare, as they were before it existed.
//
// Nothing but a restore reads a kept row, and a deleted object is in none of its tables: no
// list, permission, schedule or loop of the product has to know the trash exists.
package trash

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

// Item is a deleted object as the trash lists it.
type Item struct {
	Kind     string
	ObjectID int64
	Name     string
	// ProjectID is the folder it was in (a folder's parent); nil: none
	ProjectID *int64
	// By and ByLabel are who deleted it: their id and their e-mail then
	By      *int64
	ByLabel string
}

// Keeper runs the statements of one deletion, keeping what they remove.
type Keeper struct {
	tx   pgx.Tx
	item int64 // 0: the trash is off
}

// Open starts the deletion of an object in its transaction. days is the setting: 0, and the
// Keeper keeps nothing.
func Open(ctx context.Context, tx pgx.Tx, days int64, now time.Time, revision string, it Item) (*Keeper, error) {
	k := &Keeper{tx: tx}
	if days <= 0 {
		return k, nil
	}
	if _, known := kinds[it.Kind]; !known {
		return nil, fmt.Errorf("trash: no kind %q", it.Kind)
	}
	now = now.UTC()
	// An object is in the trash once. The same deletion asked twice at the same moment (a double
	// click): the second waits here for the first and finds the item there; it then keeps
	// nothing, and its statements find nothing left to remove, as a second deletion always did.
	err := tx.QueryRow(ctx, `INSERT INTO trash_items (kind, object_id, name, project_id, deleted_by, deleted_by_label, deleted_at,
			purge_at, revision) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT ON CONSTRAINT uq_trash_item_object DO NOTHING RETURNING id`,
		it.Kind, it.ObjectID, it.Name, it.ProjectID, it.By, it.ByLabel, now, now.Add(time.Duration(days)*24*time.Hour), revision).Scan(&k.item)
	if errors.Is(err, pgx.ErrNoRows) {
		return k, nil
	}
	if err != nil {
		return nil, fmt.Errorf("trash: opening the item of %s %d: %w", it.Kind, it.ObjectID, err)
	}
	return k, nil
}

// On says whether what is removed is kept.
func (k *Keeper) On() bool { return k.item != 0 }

// ItemID is the item's id; 0 with the trash off.
func (k *Keeper) ItemID() int64 { return k.item }

var identifier = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// named refuses anything that is not a plain name: tables and columns come from the code, and
// this makes a statement built from anything else impossible.
func named(names ...string) error {
	for _, n := range names {
		if !identifier.MatchString(n) {
			return fmt.Errorf("trash: %q is not a name", n)
		}
	}
	return nil
}

// Delete is `DELETE FROM table WHERE where`, the rows kept. It answers how many it removed.
func (k *Keeper) Delete(ctx context.Context, table, where string, args ...any) (int64, error) {
	if err := named(table); err != nil {
		return 0, err
	}
	if k.item == 0 {
		tag, err := k.tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+where, args...)
		return tag.RowsAffected(), err
	}
	sql := fmt.Sprintf(`WITH gone AS (DELETE FROM %[1]s WHERE %[2]s RETURNING to_jsonb(%[1]s.*) AS r)
		INSERT INTO trash_rows (item_id, table_name, op, row_id, data)
		SELECT $%[3]d, '%[1]s', 'row', CASE WHEN jsonb_typeof(r->'id') = 'number' THEN (r->>'id')::bigint END, r::text FROM gone`,
		table, where, len(args)+1)
	tag, err := k.tx.Exec(ctx, sql, append(append([]any{}, args...), k.item)...)
	return tag.RowsAffected(), err
}

// Cut is `UPDATE table SET column = NULL WHERE where`, with what the column was kept for each
// row. The table has an `id`.
func (k *Keeper) Cut(ctx context.Context, table, column, where string, args ...any) (int64, error) {
	if err := named(table, column); err != nil {
		return 0, err
	}
	if k.item == 0 {
		tag, err := k.tx.Exec(ctx, `UPDATE `+table+` SET `+column+` = NULL WHERE `+where, args...)
		return tag.RowsAffected(), err
	}
	sql := fmt.Sprintf(`WITH cut AS (UPDATE %[1]s x SET %[2]s = NULL
			FROM (SELECT id, %[2]s AS was FROM %[1]s WHERE %[3]s FOR UPDATE) o WHERE x.id = o.id RETURNING x.id, o.was)
		INSERT INTO trash_rows (item_id, table_name, op, column_name, row_id, data)
		SELECT $%[4]d, '%[1]s', 'link', '%[2]s', id, jsonb_build_object('id', id, 'was', was)::text FROM cut`,
		table, column, where, len(args)+1)
	tag, err := k.tx.Exec(ctx, sql, append(append([]any{}, args...), k.item)...)
	return tag.RowsAffected(), err
}

// Drop is `DELETE FROM table WHERE where` for what is of the moment (a session, a pod's
// state): deleted and never kept, whether the trash is on or off.
func (k *Keeper) Drop(ctx context.Context, table, where string, args ...any) (int64, error) {
	if err := named(table); err != nil {
		return 0, err
	}
	tag, err := k.tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+where, args...)
	return tag.RowsAffected(), err
}

// Close ends the deletion: how much is kept for the item is written on it.
func (k *Keeper) Close(ctx context.Context) error {
	if k.item == 0 {
		return nil
	}
	_, err := k.tx.Exec(ctx, countKept, k.item)
	return err
}

// countKept writes on an item how many rows are kept for it and their size.
const countKept = `UPDATE trash_items i SET kept_rows = s.n, kept_bytes = s.b
	FROM (SELECT count(*) AS n, coalesce(sum(octet_length(data)), 0) AS b FROM trash_rows WHERE item_id = $1) s
	WHERE i.id = $1`
