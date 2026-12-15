package api

// Published semantic models written to Git (docs/specs/semantic-model-git.md, step 2): the machinery of
// flow_git.go (the settings, the token, the queue, the loop, the retries) holds a model's file as it
// holds a flow's: the queue does not need to know what a file is, it reads `kind`, `path`, `old_path`,
// `content`, the message and the author. The suffix of the path is the kind of object.
//
// A flow remembers where its file is (flows.git_path). A model has no such column (no migration): the
// path is a function of the models that are published, their names and their folders, so the old path of a
// model that is renamed or moved is computed, in the transaction that changes it, from what it was before.
// Two models whose names become the same once the characters a path cannot hold are replaced share a
// plain path: the lower id keeps it and the other has «name (id)». A stale file this may leave behind is
// removed by «Write every published object now», which makes the folder hold exactly what it should.

import (
	"context"
	"fmt"
	gopath "path"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// gitModelExt is the end of a model's file, as the flows' ends in gitFileExt.
const gitModelExt = semanticmodels.FileSuffix

// gitModelRow is what the place of a model's file depends on.
type gitModelRow struct {
	ID        int64
	Name      string
	ProjectID int64
}

type gitQueryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// gitModelPlaces gives the path of the file of every published model: `override` replaces what a model's name and
// folder are (the way they were before a rename or a move), `skip` leaves one model out (one that is not, or no
// longer, in the repository).
func (q *request) gitModelPlaces(db gitQueryer, folder string, cat *flowCatalog, override map[int64]gitModelRow, skip int64) (map[int64]string, error) {
	rows, err := db.Query(q.ctx, `SELECT id, name, project_id FROM semantic_models WHERE published_version IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var all []gitModelRow
	for rows.Next() {
		var m gitModelRow
		if err := rows.Scan(&m.ID, &m.Name, &m.ProjectID); err != nil {
			rows.Close()
			return nil, err
		}
		if m.ID == skip {
			continue
		}
		if o, ok := override[m.ID]; ok {
			m = o
		}
		all = append(all, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return gitModelPaths(folder, cat, all), nil
}

// gitModelPaths places the models: the plain path, and «name (id)» for the second and the following ones of one
// plain path. Which one keeps the plain path is the lower id, always: when the models of a path change (one is
// published, renamed, moved, trashed) the others' files are moved with it (gitModelsSettle).
func gitModelPaths(folder string, cat *flowCatalog, all []gitModelRow) map[int64]string {
	sort.SliceStable(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	taken := map[string]bool{}
	out := make(map[int64]string, len(all))
	for _, m := range all {
		parts := []string{folder}
		for _, name := range cat.path(&m.ProjectID) {
			parts = append(parts, gitName(name))
		}
		plain := gopath.Join(append(parts, gitName(m.Name)+gitModelExt)...)
		withID := gopath.Join(append(parts, fmt.Sprintf("%s (%d)%s", gitName(m.Name), m.ID, gitModelExt))...)
		p := plain
		if taken[plain] {
			p = withID
		}
		taken[p] = true
		out[m.ID] = p
	}
	return out
}

// gitModelContent is the file of a model: the published version's JSON with the name and the description as they are now.
func (q *request) gitModelContent(cat *flowCatalog, m *semanticmodels.Model, published string) ([]byte, error) {
	file, err := q.semanticFileWith(cat, m.ID, m.Name, m.Description, published)
	if err != nil {
		return nil, err
	}
	// the version of the application is not in the file kept in Git: an upgrade would rewrite every file
	delete(file.ExportedFrom, "app_version")
	return file.Marshal()
}

// gitModelPublished reads a model and the version it publishes, in the caller's transaction; nil when it was
// never published (it has no file).
func gitModelPublished(ctx context.Context, tx pgx.Tx, id int64) (*semanticmodels.Model, string, error) {
	m, err := semanticmodels.Get(ctx, tx, id)
	if err != nil || m == nil || m.PublishedVersion == nil {
		return nil, "", err
	}
	v, err := semanticmodels.GetVersion(ctx, tx, id, *m.PublishedVersion)
	if err != nil || v == nil {
		return nil, "", err
	}
	return m, v.Content, nil
}

// gitModelsBefore reads, in the caller's transaction (which holds gitQueueLock), where the files of the published
// models are now; nil when Git does not write. `override` and `skip` as gitModelPlaces: the way the models were
// before the change the transaction makes, which it has already made.
func (q *request) gitModelsBefore(tx pgx.Tx, override map[int64]gitModelRow, skip int64) (map[int64]string, error) {
	s, err := readGit(q.ctx, tx)
	if err != nil || !s.writes() {
		return nil, err
	}
	cat, err := q.gitCatalogOn(tx)
	if err != nil {
		return nil, err
	}
	return q.gitModelPlaces(tx, s.Folder, cat, override, skip)
}

// gitModelsSettle queues what a change to the published models (one published, renamed, moved, trashed or restored,
// a folder renamed) does to the repository, in the caller's transaction: every model whose file now has another path
// is moved (not only the one that changed: two names that become the same path share it by the lower id, so a change
// may move another model's file), and `force`, if any, is written even where it was. `before` is gitModelsBefore's
// (nil: Git does not write, and nothing is queued); `drop` is a model that leaves (its file is removed).
//
// A change that touches one file is one commit that removes the old path and writes the new. When a path is
// taken over by another model the removals of every old path come first, and then the writes: so that no file is
// removed after another one took its place.
func (q *request) gitModelsSettle(tx pgx.Tx, before map[int64]string, drop, force int64, message func(name string) string) error {
	if before == nil {
		return nil
	}
	s, err := readGit(q.ctx, tx)
	if err != nil || !s.writes() {
		return err
	}
	cat, err := q.gitCatalogOn(tx)
	if err != nil {
		return err
	}
	after, err := q.gitModelPlaces(tx, s.Folder, cat, nil, drop)
	if err != nil {
		return err
	}
	type item struct {
		id       int64
		old, now string
	}
	var items []item
	ids := make([]int64, 0, len(after))
	for id := range after {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if before[id] != after[id] || id == force {
			items = append(items, item{id, before[id], after[id]})
		}
	}
	var removed *item
	if drop != 0 && before[drop] != "" {
		removed = &item{id: drop, old: before[drop]}
	}
	// a path some other item leaves, that this one takes
	olds := map[string]int64{}
	for _, it := range items {
		if it.old != "" {
			olds[it.old] = it.id
		}
	}
	if removed != nil {
		olds[removed.old] = removed.id
	}
	phased := false
	for _, it := range items {
		if other, ok := olds[it.now]; ok && other != it.id {
			phased = true
		}
	}
	insert := func(kind, path string, old, content *string, msg string) error {
		msg = strings.TrimRight(msg, "\n") + "\n"
		if kind == "write" {
			msg = strings.TrimRight(msg, "\n") + "\nFile: " + path + "\n"
		}
		_, err := tx.Exec(q.ctx, `INSERT INTO git_outbox (kind, path, old_path, content, message, author_name, author_email, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, kind, path, old, content, msg,
			authorName(&q.p.User), signatureText(q.p.User.Email), nowNaive())
		return err
	}
	nameOf := func(id int64) (string, error) {
		var n string
		err := tx.QueryRow(q.ctx, `SELECT name FROM semantic_models WHERE id = $1`, id).Scan(&n)
		return n, err
	}
	if removed != nil {
		n, err := nameOf(removed.id)
		if err != nil {
			return err
		}
		if err := insert("remove", removed.old, nil, nil, message(n)); err != nil {
			return err
		}
	}
	if phased {
		for _, it := range items {
			if it.old == "" || it.old == it.now {
				continue
			}
			n, err := nameOf(it.id)
			if err != nil {
				return err
			}
			if err := insert("remove", it.old, nil, nil, fmt.Sprintf("Move «%s»: its file makes room for another\n\nSemantic model: %s", n, n)); err != nil {
				return err
			}
		}
	}
	for _, it := range items {
		m, published, err := gitModelPublished(q.ctx, tx, it.id)
		if err != nil || m == nil {
			return err
		}
		content, err := q.gitModelContent(cat, m, published)
		if err != nil {
			return err
		}
		var old *string
		if !phased && it.old != "" && it.old != it.now {
			o := it.old
			old = &o
		}
		msg := message(m.Name)
		if it.id != force && force != 0 || it.id != force && drop != 0 {
			msg = fmt.Sprintf("Move «%s»: another model's file took its name\n\nSemantic model: %s", m.Name, m.Name)
		}
		c := string(content)
		if err := insert("write", it.now, old, &c, msg); err != nil {
			return err
		}
	}
	return nil
}

// gitModelPublishedTx is the hook of a publication: its commit is queued in the transaction that makes the
// version, so that no publication is without it. `was` says whether the model had a file before.
func (q *request) gitModelPublishedTx(was bool) func(ctx context.Context, tx pgx.Tx, p *semanticmodels.Published) error {
	return func(ctx context.Context, tx pgx.Tx, p *semanticmodels.Published) error {
		if !p.Written {
			return nil // the draft was what this person had published: the file is what it was
		}
		if err := gitQueueLocked(ctx, tx); err != nil {
			return err
		}
		skip := int64(0)
		if !was {
			skip = p.Model.ID
		}
		before, err := q.gitModelsBefore(tx, nil, skip)
		if err != nil {
			return err
		}
		return q.gitModelsSettle(tx, before, 0, p.Model.ID, func(name string) string { return gitModelPublishMessage(name, p.Version) })
	}
}

// gitModelPublishMessage is a publication's commit message (the file's path is added below it).
func gitModelPublishMessage(name string, version int64) string {
	return fmt.Sprintf("Publish «%s»\n\nSemantic model: %s\nVersion: %d\n", name, name, version)
}

// gitModelChangedTx is the hook of a rename, a move or a new description: the file moves, or is rewritten,
// in the same transaction, and so are the files that change place with it.
func (q *request) gitModelChangedTx(ctx context.Context, tx pgx.Tx, before, after *semanticmodels.Model) error {
	if after.PublishedVersion == nil {
		return nil // never published: no file
	}
	if err := gitQueueLocked(ctx, tx); err != nil {
		return err
	}
	was, err := q.gitModelsBefore(tx, map[int64]gitModelRow{before.ID: {ID: before.ID, Name: before.Name, ProjectID: before.ProjectID}}, 0)
	if err != nil {
		return err
	}
	return q.gitModelsSettle(tx, was, 0, after.ID, func(name string) string {
		if before.Name == after.Name && before.ProjectID == after.ProjectID {
			return fmt.Sprintf("Update the description of «%s»\n\nSemantic model: %s", name, name)
		}
		return fmt.Sprintf("Move «%s»\n\nSemantic model: %s", name, name)
	})
}

// gitModelDeletedTx queues the removal of a published model's file (moved to the trash), in the caller's
// transaction (which holds gitQueueLock), before the model's rows leave; another model may take its place.
func (q *request) gitModelDeletedTx(tx pgx.Tx, id int64) error {
	m, _, err := gitModelPublished(q.ctx, tx, id)
	if err != nil || m == nil {
		return err // never published: no file
	}
	before, err := q.gitModelsBefore(tx, nil, 0)
	if err != nil {
		return err
	}
	return q.gitModelsSettle(tx, before, id, 0, func(name string) string {
		return fmt.Sprintf("Remove «%s»: moved to the trash\n\nSemantic model: %s", name, name)
	})
}

// gitModelRestoredTx queues, in the restore's transaction, the file of a model back from the trash, if it was
// published (the file has to be written again: it left with the model).
func (q *request) gitModelRestoredTx(tx pgx.Tx, id int64) error {
	m, _, err := gitModelPublished(q.ctx, tx, id)
	if err != nil || m == nil {
		return err
	}
	before, err := q.gitModelsBefore(tx, nil, id)
	if err != nil {
		return err
	}
	return q.gitModelsSettle(tx, before, 0, id, func(name string) string {
		return fmt.Sprintf("Restore «%s» from the trash\n\nSemantic model: %s", name, name)
	})
}

// gitFolderChangeTx makes a folder's change (a rename, a move) in the caller's transaction, and queues the move of
// the files of the models under it, with the paths they had before the change.
func (q *request) gitFolderChangeTx(tx pgx.Tx, folderName string, change func() error) error {
	if err := gitQueueLocked(q.ctx, tx); err != nil {
		return err
	}
	before, err := q.gitModelsBefore(tx, nil, 0)
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	return q.gitModelsSettle(tx, before, 0, 0, func(name string) string {
		return fmt.Sprintf("Move «%s» (its folder «%s» renamed or moved)\n\nSemantic model: %s", name, folderName, name)
	})
}

// gitModelFiles gives the files of every published model, by path, for the entry that makes the folder hold exactly
// what is published.
func (q *request) gitModelFiles(tx pgx.Tx, folder string, cat *flowCatalog) (map[string]string, error) {
	places, err := q.gitModelPlaces(tx, folder, cat, nil, 0)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(places))
	for id := range places {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	out := map[string]string{}
	for _, id := range ids {
		m, published, err := gitModelPublished(q.ctx, tx, id)
		if err != nil || m == nil {
			return nil, err
		}
		content, err := q.gitModelContent(cat, m, published)
		if err != nil {
			return nil, err
		}
		out[places[id]] = string(content)
	}
	return out, nil
}
