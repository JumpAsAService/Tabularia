package semanticmodels

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/copynames"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/trash"
)

// The store on a PostgreSQL the Python migrations made (gateway-go/scripts/test.sh): the draft, the
// versions, the restore, the copy, the name that is unique in a folder, the delete.

type fixture struct {
	t                     *testing.T
	ctx                   context.Context
	db                    *pgxpool.Pool
	store                 *Store
	folder, other, facts  int64
	editor, viewer, admin *auth.User
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set: run gateway-go/scripts/test.sh")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	// the auth package's tests TRUNCATE the users (and with them what refers to them): one at a time
	lock, err := db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lock.Exec(ctx, `SELECT pg_advisory_lock(7101)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = lock.Exec(ctx, `SELECT pg_advisory_unlock(7101)`); lock.Release() })
	f := &fixture{t: t, ctx: ctx, db: db, store: &Store{DB: db}}
	stamp := time.Now().UnixNano()
	user := func(name string, admin bool) *auth.User {
		email := fmt.Sprintf("sm-%s-%d@x.test", name, stamp)
		id := f.one(`INSERT INTO users (email, full_name, hashed_password, is_active, is_superuser, is_observer, is_service, created_at)
			VALUES ($1, $2, 'x', true, $3, false, false, now()) RETURNING id`, email, name, admin)
		return &auth.User{ID: id, Email: email, FullName: name, IsActive: true, IsSuperuser: admin}
	}
	f.editor, f.viewer, f.admin = user("editor", false), user("viewer", false), user("admin", true)
	f.folder = f.one(`INSERT INTO projects (name, description, created_at) VALUES ($1, '', now()) RETURNING id`, fmt.Sprintf("sm-%d", stamp))
	f.other = f.one(`INSERT INTO projects (name, description, created_at) VALUES ($1, '', now()) RETURNING id`, fmt.Sprintf("sm-other-%d", stamp))
	f.one(`INSERT INTO permissions (project_id, user_id, capability) VALUES ($1, $2, 'edit') RETURNING id`, f.folder, f.editor.ID)
	f.one(`INSERT INTO permissions (project_id, user_id, capability) VALUES ($1, $2, 'view') RETURNING id`, f.folder, f.viewer.ID)
	f.facts = 1 // the store does not look a datasource up: the gateway's Prepare does
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM semantic_model_versions WHERE model_id IN (SELECT id FROM semantic_models WHERE project_id = ANY($1))`,
			`DELETE FROM semantic_models WHERE project_id = ANY($1)`,
			`DELETE FROM permissions WHERE project_id = ANY($1)`,
			`DELETE FROM projects WHERE id = ANY($1)`,
		} {
			_, _ = db.Exec(ctx, q, []int64{f.folder, f.other})
		}
		_, _ = db.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, []int64{f.editor.ID, f.viewer.ID, f.admin.ID})
	})
	return f
}

func (f *fixture) one(sql string, args ...any) int64 {
	f.t.Helper()
	var id int64
	if err := f.db.QueryRow(f.ctx, sql, args...).Scan(&id); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (f *fixture) draft(measure string) []byte {
	return []byte(fmt.Sprintf(`{"format":1,"facts":{"alias":"sales","datasource_id":%d},"tables":[],"attributes":[],`+
		`"hierarchies":[],"measures":[{"name":%q,"expression":"COUNT()"}],"mode":"live"}`, f.facts, measure))
}

func (f *fixture) make(name string, draft []byte) *Model {
	f.t.Helper()
	m, err := f.store.Create(f.ctx, NewModel{ProjectID: f.folder, Name: name, Draft: draft}, f.editor.ID)
	if err != nil {
		f.t.Fatalf("creating %s: %v", name, err)
	}
	return m
}

func (f *fixture) versions(id int64) int64 {
	f.t.Helper()
	return f.one(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, id)
}

func TestTheStoreMakesSavesPublishesAndRestores(t *testing.T) {
	f := newFixture(t)
	m := f.make("Sales", Skeleton())
	if m.PublishedVersion != nil || m.PublishedBy != nil || m.Draft != string(Skeleton()) || f.versions(m.ID) != 0 {
		t.Fatalf("a new model: %+v", m)
	}
	if changed, err := DraftChanged(f.ctx, f.db, m); err != nil || !changed {
		t.Fatalf("a model never published has a draft that is changed: %v %v", changed, err)
	}

	// a draft saved over the one that was opened
	one := f.draft("One")
	u, err := f.store.Update(f.ctx, m.ID, Changes{Draft: one, BaseHash: DraftHash(m.Draft)})
	if err != nil || !u.DraftWritten || u.Model.Draft != string(one) {
		t.Fatalf("saving: %+v %v", u, err)
	}
	// the hash of an older draft is stale, and says the hash there is now
	var stale *Stale
	if _, err := f.store.Update(f.ctx, m.ID, Changes{Draft: f.draft("Two"), BaseHash: DraftHash(m.Draft)}); !errors.As(err, &stale) || stale.Current != DraftHash(string(one)) {
		t.Fatalf("a stale save: %v", err)
	}
	// the draft that is there is no stale save and writes nothing
	before := u.Model.UpdatedAt
	u, err = f.store.Update(f.ctx, m.ID, Changes{Draft: one, BaseHash: "whatever"})
	if err != nil || u.DraftWritten || !u.Model.UpdatedAt.Equal(before) {
		t.Fatalf("saving the same draft: %+v %v", u, err)
	}
	// a rename with no draft needs no hash
	name := "Revenue"
	if u, err = f.store.Update(f.ctx, m.ID, Changes{Name: &name}); err != nil || u.Model.Name != "Revenue" || u.DraftWritten {
		t.Fatalf("renaming: %+v %v", u, err)
	}

	// publish: version 1, by the editor
	p, err := f.store.Publish(f.ctx, m.ID, 0, string(one), f.editor.ID, NotePublished)
	if err != nil || !p.Written || p.Version != 1 || *p.Model.PublishedVersion != 1 || *p.Model.PublishedBy != f.editor.ID {
		t.Fatalf("publish: %+v %v", p, err)
	}
	if changed, _ := DraftChanged(f.ctx, f.db, p.Model); changed {
		t.Fatal("a draft just published is changed")
	}
	// the same draft by the same person: nothing is written
	if p, err = f.store.Publish(f.ctx, m.ID, 0, string(one), f.editor.ID, NotePublished); err != nil || p.Written || p.Version != 1 || f.versions(m.ID) != 1 {
		t.Fatalf("publishing again: %+v %v", p, err)
	}
	// by someone else it is a version: the authority is theirs now
	if p, err = f.store.Publish(f.ctx, m.ID, 0, string(one), f.admin.ID, NotePublished); err != nil || !p.Written || p.Version != 2 || *p.Model.PublishedBy != f.admin.ID {
		t.Fatalf("publishing as another: %+v %v", p, err)
	}
	// a draft that moved while it was being checked is not published
	if _, err := f.store.Publish(f.ctx, m.ID, 0, string(f.draft("Other")), f.editor.ID, NotePublished); !errors.As(err, &stale) {
		t.Fatalf("publishing what is not the draft: %v", err)
	}

	// versions are never changed: a later save does not touch them
	if _, err := f.store.Update(f.ctx, m.ID, Changes{Draft: f.draft("Three"), BaseHash: DraftHash(string(one))}); err != nil {
		t.Fatal(err)
	}
	v1, err := GetVersion(f.ctx, f.db, m.ID, 1)
	if err != nil || v1 == nil || v1.Content != string(one) || v1.Note != NotePublished || *v1.CreatedBy != f.editor.ID {
		t.Fatalf("version 1: %+v %v", v1, err)
	}
	list, err := Versions(f.ctx, f.db, m.ID)
	if err != nil || len(list) != 2 || list[0].Version != 2 || list[1].Version != 1 {
		t.Fatalf("the versions, newest first: %+v %v", list, err)
	}

	// restore puts the version into the draft and leaves the published one
	r, err := f.store.Restore(f.ctx, m.ID, 0, 1)
	if err != nil || r.Draft != string(one) || *r.PublishedVersion != 2 || f.versions(m.ID) != 2 {
		t.Fatalf("restore: %+v %v", r, err)
	}
	if _, err := f.store.Restore(f.ctx, m.ID, 0, 7); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restoring a version that is not there: %v", err)
	}
	if _, err := f.store.Restore(f.ctx, m.ID+999, 0, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restoring a model that is not there: %v", err)
	}
	if _, err := f.store.Update(f.ctx, m.ID+999, Changes{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("updating a model that is not there: %v", err)
	}
}

func TestAModelsNameIsUniqueInItsFolder(t *testing.T) {
	f := newFixture(t)
	a := f.make("Sales", Skeleton())
	_, err := f.store.Create(f.ctx, NewModel{ProjectID: f.folder, Name: "Sales", Draft: Skeleton()}, f.editor.ID)
	if !copynames.Clash(err) {
		t.Fatalf("a second model of that name: %v", err)
	}
	// another folder may have it
	if _, err := f.store.Create(f.ctx, NewModel{ProjectID: f.other, Name: "Sales", Draft: Skeleton()}, f.editor.ID); err != nil {
		t.Fatalf("the same name in another folder: %v", err)
	}
	// and a rename or a move onto a taken name is the same clash
	b := f.make("Costs", Skeleton())
	taken := "Sales"
	if _, err := f.store.Update(f.ctx, b.ID, Changes{Name: &taken}); !copynames.Clash(err) {
		t.Fatalf("renaming onto a name: %v", err)
	}
	if _, err := f.store.Update(f.ctx, a.ID, Changes{ProjectID: &f.other}); !copynames.Clash(err) {
		t.Fatalf("moving onto a name: %v", err)
	}
	// the copy takes the first free name, and a model deleted gives its name back
	c, err := f.store.Duplicate(f.ctx, a, f.viewer.ID)
	if err != nil || c.Name != "Sales (1)" || c.OwnerID == nil || *c.OwnerID != f.viewer.ID || c.ProjectID != f.folder {
		t.Fatalf("the copy: %+v %v", c, err)
	}
	if c, err = f.store.Duplicate(f.ctx, a, f.editor.ID); err != nil || c.Name != "Sales (2)" {
		t.Fatalf("the second copy: %+v %v", c, err)
	}
}

func TestTheCopyOfAPublishedModelIsAnUnpublishedDraft(t *testing.T) {
	f := newFixture(t)
	m := f.make("Sales", f.draft("One"))
	if _, err := f.store.Publish(f.ctx, m.ID, 0, m.Draft, f.editor.ID, NotePublished); err != nil {
		t.Fatal(err)
	}
	f.one(`UPDATE semantic_models SET materialized_datasource_id = $2, run_schedule = '0 3 * * *', run_scheduled_by = $3,
		next_run_at = now() WHERE id = $1 RETURNING id`, m.ID, f.facts, f.editor.ID)
	src, _ := Get(f.ctx, f.db, m.ID)
	c, err := f.store.Duplicate(f.ctx, src, f.editor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Draft != src.Draft || c.PublishedVersion != nil || c.PublishedBy != nil || c.MaterializedDatasourceID != nil ||
		c.RunSchedule != nil || c.RunScheduledBy != nil || c.NextRunAt != nil || f.versions(c.ID) != 0 {
		t.Fatalf("the copy: %+v", c)
	}
	if _, err := f.store.Duplicate(f.ctx, &Model{ID: m.ID + 999}, f.editor.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("copying a model that is not there: %v", err)
	}
}

func TestDeletingAModelKeepsItAndItsRunsCome(t *testing.T) {
	f := newFixture(t)
	m := f.make("Sales", f.draft("One"))
	for i := 0; i < 2; i++ {
		if _, err := f.store.Publish(f.ctx, m.ID, 0, m.Draft, []int64{f.editor.ID, f.admin.ID}[i], NotePublished); err != nil {
			t.Fatal(err)
		}
	}
	run := f.one(`INSERT INTO runs (kind, task_id, status, trigger_type, input_key, output_bucket, output_key, publish_description, publish_overwrite, publish_sort_keys, started_at, semantic_model_id) VALUES ('semantic', 'sm-test', 'SUCCESS', 'manual', '', '', '', '', false, '[]', now(), $1) RETURNING id`, m.ID)
	t.Cleanup(func() { _, _ = f.db.Exec(f.ctx, `DELETE FROM runs WHERE id = $1`, run) })

	// with the trash off: gone, its runs stay with no model
	err := f.store.DeleteKeeping(f.ctx, m.ID, 0, func(ctx context.Context, tx pgx.Tx) (*trash.Keeper, error) {
		return trash.Open(ctx, tx, 0, time.Time{}, "", trash.Item{})
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Get(f.ctx, f.db, m.ID)
	if err != nil || got != nil || f.versions(m.ID) != 0 {
		t.Fatalf("after the delete: %+v %v %d versions", got, err, f.versions(m.ID))
	}
	if n := f.one(`SELECT count(*) FROM runs WHERE id = $1 AND semantic_model_id IS NULL`, run); n != 1 {
		t.Fatalf("the run after the delete: %d", n)
	}
	// a model that is not there is not deleted twice
	err = f.store.DeleteKeeping(f.ctx, m.ID, 0, func(ctx context.Context, tx pgx.Tx) (*trash.Keeper, error) {
		return trash.Open(ctx, tx, 0, time.Time{}, "", trash.Item{})
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting it again: %v", err)
	}
}

func TestTwoPublishesAtOnceMakeTwoVersions(t *testing.T) {
	f := newFixture(t)
	m := f.make("Sales", f.draft("One"))
	var wg sync.WaitGroup
	people := []int64{f.editor.ID, f.admin.ID}
	errs := make([]error, len(people))
	for i, who := range people {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = f.store.Publish(f.ctx, m.ID, 0, m.Draft, who, NotePublished)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("a publish: %v", err)
		}
	}
	if n := f.versions(m.ID); n != 2 {
		t.Fatalf("%d versions, want 2 (one per publisher)", n)
	}
	if n := f.one(`SELECT count(DISTINCT version) FROM semantic_model_versions WHERE model_id = $1`, m.ID); n != 2 {
		t.Fatalf("the numbers of the versions: %d", n)
	}
}

func TestOnlyWhatIsSeenIsListed(t *testing.T) {
	f := newFixture(t)
	f.make("Sales", f.draft("One"))
	in := func(u *auth.User, projects []int64) int {
		got, err := Visible(f.ctx, perm.For(f.db, u), f.db, projects)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if in(f.editor, nil) != 1 || in(f.viewer, []int64{f.folder}) != 1 || in(f.viewer, []int64{f.other}) != 0 || in(f.admin, []int64{f.folder}) != 1 {
		t.Fatal("the list of those who see the folder")
	}
	stranger := &auth.User{ID: f.admin.ID + 100000, Email: "nobody@x.test", IsActive: true}
	if in(stranger, nil) != 0 {
		t.Fatal("the list of a stranger")
	}
	got, err := Visible(f.ctx, perm.For(f.db, f.admin), f.db, []int64{f.folder})
	if err != nil || len(got) != 1 || !got[0].DraftChanged || got[0].PublishedBy != nil {
		t.Fatalf("a model never published in a list: %+v %v", got, err)
	}
}

func TestAWriteOnAModelMovedMeanwhileIsRefusedAndOnlyWhatIsSentChanges(t *testing.T) {
	f := newFixture(t)
	m := f.make("Sales", f.draft("One"))
	// renamed meanwhile: a description saved afterwards keeps the new name
	name, desc := "Revenue", "the year's"
	if _, err := f.store.Update(f.ctx, m.ID, Changes{Name: &name}); err != nil {
		t.Fatal(err)
	}
	u, err := f.store.Update(f.ctx, m.ID, Changes{Folder: f.folder, Description: &desc})
	if err != nil || u.Model.Name != "Revenue" || u.Model.Description != desc || u.Model.ProjectID != f.folder {
		t.Fatalf("a description after a rename: %+v %v", u, err)
	}
	// moved meanwhile: every write whose rights were checked on the old folder is refused
	if _, err := f.store.Update(f.ctx, m.ID, Changes{ProjectID: &f.other}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Update(f.ctx, m.ID, Changes{Folder: f.folder, Description: &desc}); !errors.Is(err, ErrMoved) {
		t.Errorf("an update: %v", err)
	}
	if _, err := f.store.Publish(f.ctx, m.ID, f.folder, m.Draft, f.editor.ID, NotePublished); !errors.Is(err, ErrMoved) {
		t.Errorf("a publish: %v", err)
	}
	if _, err := f.store.Restore(f.ctx, m.ID, f.folder, 1); !errors.Is(err, ErrMoved) {
		t.Errorf("a restore: %v", err)
	}
	err = f.store.DeleteKeeping(f.ctx, m.ID, f.folder, func(ctx context.Context, tx pgx.Tx) (*trash.Keeper, error) {
		return trash.Open(ctx, tx, 0, time.Time{}, "", trash.Item{})
	})
	if !errors.Is(err, ErrMoved) {
		t.Errorf("a delete: %v", err)
	}
	if got, err := Get(f.ctx, f.db, m.ID); err != nil || got == nil || got.ProjectID != f.other || f.versions(m.ID) != 0 {
		t.Fatalf("the model after the refusals: %+v %v", got, err)
	}
	// checked on the folder it is in now: done
	if _, err := f.store.Publish(f.ctx, m.ID, f.other, m.Draft, f.editor.ID, NotePublished); err != nil {
		t.Errorf("a publish in its folder: %v", err)
	}
}
