package trash

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Refusal is a restore that cannot be done, with the sentence that says why. Whoever called
// rolls the transaction back: a refusal leaves everything as it was.
type Refusal struct {
	Status int
	Detail string
}

func refuse(format string, args ...any) *Refusal {
	return &Refusal{Status: http.StatusConflict, Detail: fmt.Sprintf(format, args...)}
}

// Listed is an item as the trash lists it.
type Listed struct {
	ID        int64
	Kind      string
	ObjectID  int64
	Name      string
	ProjectID *int64
	ByLabel   string
	DeletedAt time.Time
	PurgeAt   time.Time
	KeptRows  int64
	KeptBytes int64
	// Revision is the schema's when it was deleted
	Revision string
}

const listedColumns = `id, kind, object_id, name, project_id, deleted_by_label, deleted_at, purge_at, kept_rows, kept_bytes, revision`

func scanListed(row pgx.Row) (*Listed, error) {
	var l Listed
	err := row.Scan(&l.ID, &l.Kind, &l.ObjectID, &l.Name, &l.ProjectID, &l.ByLabel, &l.DeletedAt, &l.PurgeAt, &l.KeptRows, &l.KeptBytes, &l.Revision)
	return &l, err
}

// Querier is a pool or a transaction.
type Querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// List is the trash, the newest first. project (what was in that folder), top (what was in no
// folder) and kind narrow it when given.
func List(ctx context.Context, q Querier, project *int64, top bool, kind string) ([]*Listed, error) {
	rows, err := q.Query(ctx, `SELECT `+listedColumns+` FROM trash_items
		WHERE ($1::integer IS NULL OR project_id = $1) AND (NOT $2 OR project_id IS NULL) AND ($3 = '' OR kind = $3)
		ORDER BY deleted_at DESC, id DESC`, project, top, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Listed{}
	for rows.Next() {
		l, err := scanListed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Options are what a restore is asked with.
type Options struct {
	// Name, when not empty, is the name the object comes back under
	Name string
	Now  time.Time
	// NextFire is a schedule's next time after a moment; false: it has none
	NextFire func(spec string, after time.Time) (time.Time, bool)
	// What deleting a user does to rows no key ties to them (the caller's list, the one the
	// deletion of a user runs): GoneWithUser is, by table, the column that names the user a row
	// is deleted with; EmptiedWithUser, by table, the columns emptied. A row kept while its
	// user was deleted comes back as if it had been there then.
	GoneWithUser    map[string]string
	EmptiedWithUser map[string][]string
}

// restoring is one restore under way: the items, beside its own, that it handed something to.
type restoring struct {
	it      *Listed
	kind    *Kind
	o       Options
	touched map[int64]bool
}

// touch notes the items a statement handed something to (it returns their ids).
func (r *restoring) touch(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		r.touched[id] = true
	}
	return nil
}

// reference is a key of a table to another, as the schema declares it.
type reference struct {
	column, refTable, refColumn string
	// cascade: the row is deleted with its target; required: the column cannot be empty
	cascade, required bool
}

func referencesOf(ctx context.Context, tx pgx.Tx, table string) ([]reference, error) {
	rows, err := tx.Query(ctx, `SELECT a.attname, c.confrelid::regclass::text, fa.attname, c.confdeltype = 'c', a.attnotnull
		FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		JOIN pg_attribute fa ON fa.attrelid = c.confrelid AND fa.attnum = c.confkey[1]
		WHERE c.contype = 'f' AND c.conrelid = $1::regclass AND array_length(c.conkey, 1) = 1 ORDER BY a.attname`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []reference
	for rows.Next() {
		var r reference
		if err := rows.Scan(&r.column, &r.refTable, &r.refColumn, &r.cascade, &r.required); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func hasID(ctx context.Context, tx pgx.Tx, table string) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema()
		AND table_name = $1 AND column_name = 'id')`, table).Scan(&found)
	return found, err
}

// batch is the temporary table the kept rows of one table are laid out in, as rows of that
// table, to be looked at and corrected before they go back.
const batch = "trash_batch"

// Restore puts an item's object back: its rows, the last removed first, then its links. It
// answers a refusal when the catalog of now cannot take it; the caller then rolls back.
func Restore(ctx context.Context, tx pgx.Tx, itemID int64, o Options) (*Listed, *Refusal, error) {
	it, err := scanListed(tx.QueryRow(ctx, `SELECT `+listedColumns+` FROM trash_items WHERE id = $1 FOR UPDATE`, itemID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &Refusal{Status: http.StatusNotFound, Detail: "Not in the trash"}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	kind := kinds[it.Kind]
	if kind == nil {
		return nil, nil, fmt.Errorf("trash: item %d is of a kind nobody keeps: %q", it.ID, it.Kind)
	}
	// its days have ended: the scheduler's round takes it, and what it left behind (a file in
	// the storage) is already on its way out
	if !it.PurgeAt.After(o.Now.UTC()) {
		return nil, refuse("It can no longer be restored: its days in the trash have ended"), nil
	}
	r := &restoring{it: it, kind: kind, o: o, touched: map[int64]bool{}}
	// the tables, the last removed first: a row goes back after the ones it refers to
	rows, err := tx.Query(ctx, `SELECT table_name FROM trash_rows WHERE item_id = $1 AND op = 'row' GROUP BY table_name
		ORDER BY max(id) DESC`, it.ID)
	if err != nil {
		return nil, nil, err
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, nil, err
	}
	for _, table := range tables {
		if err := named(table); err != nil {
			return nil, nil, err
		}
		if refusal, err := r.restoreTable(ctx, tx, table); refusal != nil || err != nil {
			return nil, refusal, err
		}
	}
	// the object itself must be back: an item that kept nothing of it (its row left by another
	// way while it was being deleted) restores nothing
	var back bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM `+kind.Table+` WHERE id = $1)`, it.ObjectID).Scan(&back); err != nil {
		return nil, nil, err
	}
	if !back {
		return nil, refuse("It cannot be restored: nothing of it was kept"), nil
	}
	if err := r.tieLinks(ctx, tx); err != nil {
		return nil, nil, err
	}
	for _, stmt := range kind.Tidy {
		if _, err := tx.Exec(ctx, stmt, it.ObjectID); err != nil {
			return nil, nil, fmt.Errorf("trash: tidying the restored %s: %w", kind.Name, err)
		}
	}
	if kind.Runs != "" {
		// a run still open when the object was deleted did not go on: it comes back closed
		if err := named(kind.Runs); err != nil {
			return nil, nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE runs SET status = 'FAILURE', error = $2, finished_at = $3
			WHERE `+kind.Runs+` = $1 AND status NOT IN ('SUCCESS', 'FAILURE')`, it.ObjectID,
			"Interrupted: the "+kind.Label+" was deleted while this run was open", o.Now.UTC()); err != nil {
			return nil, nil, err
		}
	}
	for _, sch := range kind.Schedules {
		if err := reschedule(ctx, tx, kind.Table, sch, it.ObjectID, o); err != nil {
			return nil, nil, err
		}
	}
	if o.Name != "" {
		it.Name = o.Name
	}
	if _, err := tx.Exec(ctx, `DELETE FROM trash_items WHERE id = $1`, it.ID); err != nil {
		return nil, nil, err
	}
	// the items this restore handed a link or a row to keep more than they did
	for id := range r.touched {
		if _, err := tx.Exec(ctx, countKept, id); err != nil {
			return nil, nil, err
		}
	}
	return it, nil, nil
}

// inTrash is the join that finds, for the rows of the batch whose reference is not there, the
// kept row it points at in another item: by the table's name and the row's id, which are
// indexed together. A reference is always to an id.
func inTrash(ref reference) string {
	return fmt.Sprintf(`JOIN trash_rows o ON o.table_name = '%s' AND o.op = 'row' AND o.row_id = b.%s AND o.item_id <> $1`, ref.refTable, ref.column)
}

// restoreTable puts back the item's rows of one table.
func (r *restoring) restoreTable(ctx context.Context, tx pgx.Tx, table string) (*Refusal, error) {
	it, kind, o := r.it, r.kind, r.o
	own := table == kind.Table
	// the rows as rows of the table, read once by their columns' names
	if _, err := tx.Exec(ctx, fmt.Sprintf(`CREATE TEMP TABLE %s ON COMMIT DROP AS
		SELECT tr.id AS trash_row, p.* FROM trash_rows tr CROSS JOIN LATERAL jsonb_populate_record(NULL::%s, tr.data::jsonb) p
		WHERE tr.item_id = %d AND tr.table_name = '%s' AND tr.op = 'row'`, batch, table, it.ID, table)); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (strings.HasPrefix(pg.Code, "22") || pg.Code == "42804" || pg.Code == "42846") {
			// a kept value no longer fits its column: the table changed since (docs/database-migrations.md)
			return refuse("It cannot be restored: the catalog has changed since it was deleted (it was kept at revision %s)", it.Revision), nil
		}
		return nil, fmt.Errorf("trash: laying out the rows of %s: %w", table, err)
	}
	defer func() { _, _ = tx.Exec(ctx, `DROP TABLE IF EXISTS `+batch) }()
	// a temporary table has no statistics until asked: with them the checks below are planned
	// for the rows there are
	if _, err := tx.Exec(ctx, `ANALYZE `+batch); err != nil {
		return nil, err
	}
	if own && o.Name != "" {
		if _, err := tx.Exec(ctx, `UPDATE `+batch+` SET name = $1`, o.Name); err != nil {
			return nil, err
		}
	}
	withID, err := hasID(ctx, tx, table)
	if err != nil {
		return nil, err
	}
	// what deleting a user does to rows no key ties to them, done to the ones kept meanwhile
	if col, ok := o.GoneWithUser[table]; ok && !own {
		if err := named(col); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`DELETE FROM %[1]s b WHERE b.%[2]s IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = b.%[2]s)`, batch, col)); err != nil {
			return nil, err
		}
	}
	for _, col := range o.EmptiedWithUser[table] {
		if err := named(col); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %[1]s b SET %[2]s = NULL WHERE b.%[2]s IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM users u WHERE u.id = b.%[2]s)`, batch, col)); err != nil {
			return nil, err
		}
	}
	refs, err := referencesOf(ctx, tx, table)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if err := named(ref.column, ref.refTable, ref.refColumn); err != nil {
			return nil, err
		}
		pair := table + "." + ref.column
		// the rows whose target is not there: neither in its table nor, for a table that refers
		// to itself, among the rows going back with it
		absent := fmt.Sprintf(`b.%[1]s IS NOT NULL AND NOT EXISTS (SELECT 1 FROM %[2]s r WHERE r.%[3]s = b.%[1]s)`,
			ref.column, ref.refTable, ref.refColumn)
		if ref.refTable == table {
			absent += fmt.Sprintf(` AND b.%[1]s NOT IN (SELECT s.%[2]s FROM %[3]s s WHERE s.%[2]s IS NOT NULL)`, ref.column, ref.refColumn, batch)
		}
		var missing *string
		err := tx.QueryRow(ctx, `SELECT b.`+ref.column+`::text FROM `+batch+` b WHERE `+absent+` LIMIT 1`).Scan(&missing)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		// a kept row is found by its id: what refers to anything else is never «in the trash»
		byID := ref.refColumn == "id"
		// what the target's own deletion does with a row like this one: when it refuses while the
		// row is there, the row was deleted first, and its target after it because nothing held it
		// any more. The row cannot come back before its target does.
		if byID && holds(ref.refTable, pair) {
			var name string
			err := tx.QueryRow(ctx, `SELECT i.name FROM `+batch+` b `+inTrash(ref)+` JOIN trash_items i ON i.id = o.item_id
				WHERE `+absent+` LIMIT 1`, it.ID).Scan(&name)
			if err == nil {
				return refuse("The %s «%s» %s is in the trash: restore it first", labelOf(ref.refTable), name, needs(ref.refTable)), nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		// a row that is deleted with its target: by its key, or by the handler that deletes both
		cascade := ref.cascade
		for _, f := range kind.Follows {
			cascade = cascade || f == pair
		}
		switch {
		case !ref.required:
			// as if its target had been deleted while the row was there: the column empty. A
			// target that is itself in the trash is handed the link, and ties it at its restore.
			if withID && byID {
				if err := r.touch(ctx, tx, fmt.Sprintf(`INSERT INTO trash_rows (item_id, table_name, op, column_name, row_id, data)
					SELECT o.item_id, '%[1]s', 'link', '%[2]s', b.id, jsonb_build_object('id', b.id, 'was', b.%[2]s)::text
					FROM %[3]s b %[4]s WHERE %[5]s RETURNING item_id`, table, ref.column, batch, inTrash(ref), absent), it.ID); err != nil {
					return nil, err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE `+batch+` b SET `+ref.column+` = NULL WHERE `+absent); err != nil {
				return nil, err
			}
		case cascade && !own:
			// a row that is deleted with its target would not be there. A target that is in the
			// trash takes the row into its own item: it comes back with it.
			if byID {
				if err := r.touch(ctx, tx, fmt.Sprintf(`UPDATE trash_rows tr SET item_id = o.item_id
					FROM %[1]s b %[2]s WHERE tr.id = b.trash_row AND %[3]s RETURNING tr.item_id`, batch, inTrash(ref), absent), it.ID); err != nil {
					return nil, err
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM `+batch+` b WHERE `+absent); err != nil {
				return nil, err
			}
		default:
			return missingTarget(ctx, tx, it, ref, *missing, byID)
		}
	}
	// the columns the kept rows and the table of now both have: one the table gained since
	// takes its default
	var columns []string
	err = tx.QueryRow(ctx, `SELECT coalesce(array_agg(quote_ident(c.column_name) ORDER BY c.ordinal_position), '{}')
		FROM information_schema.columns c
		WHERE c.table_schema = current_schema() AND c.table_name = $1
			AND (SELECT data::jsonb FROM trash_rows WHERE item_id = $2 AND table_name = $1 AND op = 'row' ORDER BY id LIMIT 1) ? c.column_name`,
		table, it.ID).Scan(&columns)
	if err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		// every row of the table went to another item, with what it is deleted with
		return nil, nil
	}
	list := strings.Join(columns, ", ")
	if _, err := tx.Exec(ctx, `INSERT INTO `+table+` (`+list+`) SELECT `+list+` FROM `+batch); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			switch {
			case pg.Code == "23505" && own:
				for part, sentence := range kind.Taken {
					if strings.Contains(pg.ConstraintName, part) {
						return refuse("%s", sentence), nil
					}
				}
				name := it.Name
				if o.Name != "" {
					name = o.Name
				}
				return refuse("A %s named «%s» is there now: restore this one under another name", kind.Label, name), nil
			case pg.Code == "23505" || pg.Code == "23503":
				return refuse("It cannot be restored: what is there now is in its way (%s)", pg.ConstraintName), nil
			}
		}
		return nil, fmt.Errorf("trash: putting the rows of %s back: %w", table, err)
	}
	return nil, nil
}

// holds says whether the deletion of an object of the kind whose table is refTable is refused
// while a row names it through pair («table.column»).
func holds(refTable, pair string) bool {
	for _, k := range kinds {
		if k.Table != refTable {
			continue
		}
		for _, list := range [][]string{k.Refuses, k.Restricted} {
			for _, p := range list {
				if p == pair {
					return true
				}
			}
		}
	}
	return false
}

// needs is how a sentence says what an object is to the one it cannot be without.
func needs(refTable string) string {
	if refTable == "projects" {
		return "it was in"
	}
	return "it needs"
}

// missingTarget is the refusal of a row that cannot be without its target: in the trash, with
// its name, or gone.
func missingTarget(ctx context.Context, tx pgx.Tx, it *Listed, ref reference, value string, byID bool) (*Refusal, error) {
	label := labelOf(ref.refTable)
	gone := refuse("It cannot be restored: the %s %s no longer exists", label, needs(ref.refTable))
	if !byID {
		return gone, nil
	}
	var name string
	err := tx.QueryRow(ctx, `SELECT i.name FROM trash_rows o JOIN trash_items i ON i.id = o.item_id
		WHERE o.item_id <> $1 AND o.table_name = $2 AND o.op = 'row' AND o.row_id = $3::bigint LIMIT 1`,
		it.ID, ref.refTable, value).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return gone, nil
	}
	if err != nil {
		return nil, err
	}
	return refuse("The %s «%s» %s is in the trash: restore it first", label, name, needs(ref.refTable)), nil
}

// tieLinks ties again every column the deletion emptied, where the row is still there and
// still empty and what it pointed at is there. A row that went to the trash itself since is
// corrected where it is kept: it comes back tied.
func (r *restoring) tieLinks(ctx context.Context, tx pgx.Tx) error {
	item := r.it.ID
	rows, err := tx.Query(ctx, `SELECT table_name, column_name, count(*) FROM trash_rows WHERE item_id = $1 AND op = 'link'
		GROUP BY table_name, column_name ORDER BY 1, 2`, item)
	if err != nil {
		return err
	}
	type link struct {
		table, column string
		n             int64
	}
	links, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (link, error) {
		var l link
		err := r.Scan(&l.table, &l.column, &l.n)
		return l, err
	})
	if err != nil {
		return err
	}
	for _, l := range links {
		if err := named(l.table, l.column); err != nil {
			return err
		}
		refs, err := referencesOf(ctx, tx, l.table)
		if err != nil {
			return err
		}
		there := ""
		for _, ref := range refs {
			if ref.column == l.column {
				there = fmt.Sprintf(` AND EXISTS (SELECT 1 FROM %s r WHERE r.%s = (l.data::jsonb->>'was')::bigint)`, ref.refTable, ref.refColumn)
			}
		}
		// «still empty» is written as num_nulls(…) = 1, not IS NULL: the rows are found by their
		// ids, one each. With IS NULL and the trash's rows just written (no statistics yet), the
		// planner read every row with an empty column once for each link: 50,000 links took minutes.
		tag, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %[1]s x SET %[2]s = (l.data::jsonb->>'was')::bigint
			FROM trash_rows l
			WHERE l.item_id = $1 AND l.op = 'link' AND l.table_name = '%[1]s' AND l.column_name = '%[2]s'
				AND x.id = l.row_id AND num_nulls(x.%[2]s) = 1`+there, l.table, l.column), item)
		if err != nil {
			return fmt.Errorf("trash: tying %s.%s again: %w", l.table, l.column, err)
		}
		if tag.RowsAffected() == l.n {
			continue
		}
		if err := r.touch(ctx, tx, fmt.Sprintf(`UPDATE trash_rows o SET data = jsonb_set(o.data::jsonb, ARRAY['%[2]s'], l.data::jsonb->'was')::text
			FROM trash_rows l
			WHERE l.item_id = $1 AND l.op = 'link' AND l.table_name = '%[1]s' AND l.column_name = '%[2]s'
				AND o.table_name = '%[1]s' AND o.op = 'row' AND o.row_id = l.row_id AND o.item_id <> $1
				AND o.data::jsonb->'%[2]s' = 'null'::jsonb
			RETURNING o.item_id`, l.table, l.column), item); err != nil {
			return fmt.Errorf("trash: tying %s.%s again where it is kept: %w", l.table, l.column, err)
		}
	}
	return nil
}

// reschedule counts a schedule's next time again from now when the one it had has passed:
// the times missed in the trash are not run.
func reschedule(ctx context.Context, tx pgx.Tx, table string, s Schedule, id int64, o Options) error {
	if err := named(table, s.Spec, s.Next); err != nil {
		return err
	}
	var spec *string
	var next *time.Time
	err := tx.QueryRow(ctx, `SELECT `+s.Spec+`, `+s.Next+` FROM `+table+` WHERE id = $1`, id).Scan(&spec, &next)
	if err != nil {
		return err
	}
	now := o.Now.UTC()
	if spec == nil || next == nil || next.After(now) {
		return nil
	}
	if o.NextFire != nil {
		if n, ok := o.NextFire(*spec, now); ok {
			_, err = tx.Exec(ctx, `UPDATE `+table+` SET `+s.Next+` = $2 WHERE id = $1`, id, n)
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE `+table+` SET `+s.Spec+` = NULL, `+s.Next+` = NULL WHERE id = $1`, id)
	return err
}

// Purge deletes an item for good; false: no such item.
func Purge(ctx context.Context, q Querier, itemID int64) (*Listed, error) {
	l, err := scanListed(q.QueryRow(ctx, `DELETE FROM trash_items WHERE id = $1 RETURNING `+listedColumns, itemID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return l, err
}

// Sweep deletes for good the items whose days have ended, and answers them.
func Sweep(ctx context.Context, q Querier, now time.Time) ([]*Listed, error) {
	rows, err := q.Query(ctx, `DELETE FROM trash_items WHERE purge_at <= $1 RETURNING `+listedColumns, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Listed
	for rows.Next() {
		l, err := scanListed(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
