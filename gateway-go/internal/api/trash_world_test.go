package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/clientip"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/secret"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

// The world of the deletions' tests (docs/specs/trash-guard.md): a database of the test alone,
// every route mounted as the server mounts it, and the whole catalog read before and after a
// request, so that a test says everything a deletion leaves and not only what it looked at.

type trashWorld struct {
	t   *testing.T
	ctx context.Context
	db  *pgxpool.Pool
	d   *Deps
	mux *http.ServeMux

	tables []trashTable
	// before is the catalog before the last request made with doing()
	before catalog
	// admin is an administrator; editor has EDIT, CONNECT and MANAGE on folder and nothing else
	admin, editor *auth.User
	tokens        map[int64]string
	folder        int64
}

type trashTable struct {
	name  string
	hasID bool
}

const trashSecret = "a test secret, not of anything"

// trashMk is a row of any table: the columns given, and a value of its type in every other
// column that must have one. A test says what matters to it and nothing else.
const trashMk = `
create or replace function test_mk(tbl text, o jsonb) returns bigint language plpgsql as $$
declare c record; j jsonb := o; cols text; rid bigint := 0; has_id boolean;
begin
  for c in select column_name, data_type from information_schema.columns
           where table_schema = 'public' and table_name = tbl and is_nullable = 'NO' and column_default is null loop
    if not (j ? c.column_name) then
      j := j || jsonb_build_object(c.column_name, case
        when c.data_type in ('integer', 'bigint', 'smallint', 'double precision', 'numeric', 'real') then to_jsonb(0)
        when c.data_type = 'boolean' then to_jsonb(false)
        when c.data_type like 'timestamp%' then to_jsonb('2026-01-01T00:00:00.123456'::text)
        when c.data_type = 'date' then to_jsonb('2026-01-01'::text)
        else to_jsonb('x'::text) end);
    end if;
  end loop;
  select string_agg(quote_ident(k), ',') into cols from jsonb_object_keys(j) k;
  select exists(select 1 from information_schema.columns where table_schema = 'public' and table_name = tbl
    and column_name = 'id' and data_type in ('integer', 'bigint')) into has_id;
  if has_id then
    execute format('insert into %I (%s) select %s from jsonb_populate_record(null::%I, $1) returning id', tbl, cols, cols, tbl)
      using j into rid;
  else
    execute format('insert into %I (%s) select %s from jsonb_populate_record(null::%I, $1)', tbl, cols, cols, tbl) using j;
  end if;
  return rid;
end $$;`

// newTrashWorld makes the test's own database from the pristine copy gateway-go/scripts/test.sh
// keeps beside the tests' one (<database>_template): other packages write the shared one while
// this test compares every table.
func newTrashWorld(t *testing.T) *trashWorld { return newTrashWorldWith(t, 7) }

// trashOnAndOff runs a test twice, with the trash keeping for 7 days and with it off: what a
// deletion leaves in every table but the trash's is the same.
func trashOnAndOff(t *testing.T, test func(w *trashWorld)) {
	t.Helper()
	for _, days := range []int64{7, 0} {
		name := "the trash on"
		if days == 0 {
			name = "the trash off"
		}
		t.Run(name, func(t *testing.T) { test(newTrashWorldWith(t, days)) })
	}
}

func newTrashWorldWith(t *testing.T, days int64) *trashWorld {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set: run gateway-go/scripts/test.sh")
	}
	ctx := context.Background()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	shared := strings.TrimPrefix(u.Path, "/")
	raw := make([]byte, 6)
	_, _ = rand.Read(raw)
	own := "trash_" + hex.EncodeToString(raw)
	maker, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := maker.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %s TEMPLATE %s_template`, own, shared)); err != nil {
		maker.Close()
		t.Fatalf("the test's own database (%s_template is made by gateway-go/scripts/test.sh): %v", shared, err)
	}
	u.Path = "/" + own
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = maker.Exec(ctx, fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, own))
		maker.Close()
	})
	if _, err := db.Exec(ctx, trashMk); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	// an installation on Kubernetes, with everything that can be deleted switched on
	cfg := &config.Config{EngineBucket: "data-prep", ScriptsEnabled: true, ScriptsNamespace: "scripts", ScriptsRegistry: "registry:5000",
		DataAPI: config.DataAPIConfig{Enabled: true, MaxAPIs: 1000, MaxTotalReplicas: 1000, KeyMaxDays: 365, KeyDefaultRate: 600}}
	// the environment's value, as the configuration hands it to the panel's settings
	cfg.Jobs.TrashRetentionDays = days
	// and the consumers of a stream, with their pods' image
	cfg.Jobs.Streams = config.StreamPods{Namespace: "scripts", Release: "tabularia", Image: "tabularia-stream:test", ImagePullPolicy: "IfNotPresent"}
	cfg.PanelEnv = map[string]any{"trash.retention_days": days}
	// the semantic models' preview is on here (a default of the tests: of production it is off); the tests of the switch turn it off
	cfg.Admin.SemanticPreview = true
	panel := settings.New(cfg, false, log)
	w := &trashWorld{t: t, ctx: ctx, db: db, mux: http.NewServeMux(), tokens: map[int64]string{}}
	fernet, err := secret.NewFernet(providersTestFernetKey)
	if err != nil {
		t.Fatal(err)
	}
	w.d = &Deps{DB: db, Log: log, Config: cfg, Panel: panel, Fernet: fernet,
		Auth: &auth.Authenticator{DB: db, Secret: []byte(trashSecret), Algorithm: "HS256", Settings: panel,
			ClientIP: clientip.New(nil), Log: log}}
	for _, r := range Routes(w.d) {
		if r.Method == "WS" {
			continue
		}
		w.mux.Handle(r.Method+" "+r.Pattern, r.Handler)
	}
	rows, err := db.Query(ctx, `SELECT t.table_name, EXISTS (SELECT 1 FROM information_schema.columns c
			WHERE c.table_schema = 'public' AND c.table_name = t.table_name AND c.column_name = 'id')
		FROM information_schema.tables t
		WHERE t.table_schema = 'public' AND t.table_type = 'BASE TABLE' AND t.table_name <> 'alembic_version' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var x trashTable
		if err := rows.Scan(&x.name, &x.hasID); err != nil {
			t.Fatal(err)
		}
		w.tables = append(w.tables, x)
	}
	if err := rows.Err(); err != nil || len(w.tables) < 50 {
		t.Fatalf("the catalog's tables: %d, %v", len(w.tables), err)
	}
	w.admin, w.editor = w.user("admin", true), w.user("editor", false)
	w.folder = w.mk("projects", row{"name": "Folder"})
	for _, capability := range []string{"edit", "connect", "manage"} {
		w.mk("permissions", row{"project_id": w.folder, "user_id": w.editor.ID, "capability": capability})
	}
	// a session's first request writes its address and its activity, and then not again for a
	// minute: made here, so that what a test's request leaves is the request's own
	for _, u := range []*auth.User{w.admin, w.editor} {
		if rec := w.call(u, http.MethodGet, "/projects", nil); rec.Code != http.StatusOK {
			t.Fatalf("the first request of %s: %d %s", u.FullName, rec.Code, rec.Body)
		}
	}
	return w
}

// row is the columns a test gives of a row.
type row map[string]any

func (w *trashWorld) mk(table string, cols row) int64 {
	w.t.Helper()
	raw, err := json.Marshal(cols)
	if err != nil {
		w.t.Fatal(err)
	}
	var id int64
	if err := w.db.QueryRow(w.ctx, `SELECT test_mk($1, $2::jsonb)`, table, string(raw)).Scan(&id); err != nil {
		w.t.Fatalf("a row of %s %s: %v", table, raw, err)
	}
	return id
}

// user is a user with a session of now, signed in as the browser is.
func (w *trashWorld) user(name string, admin bool) *auth.User {
	w.t.Helper()
	email := name + "@x.test"
	id := w.mk("users", row{"email": email, "full_name": name, "is_active": true, "is_superuser": admin})
	sid := "sid-" + name
	now := time.Now().UTC()
	w.mk("user_sessions", row{"id": sid, "user_id": id, "created_at": now.Format("2006-01-02T15:04:05.000000"),
		"last_seen_at": now.Format("2006-01-02T15:04:05.000000"), "expires_at": now.Add(time.Hour).Format("2006-01-02T15:04:05.000000")})
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": fmt.Sprint(id), "sid": sid,
		"exp": now.Add(time.Hour).Unix()}).SignedString([]byte(trashSecret))
	if err != nil {
		w.t.Fatal(err)
	}
	w.tokens[id] = token
	return &auth.User{ID: id, Email: email, FullName: name, IsActive: true, IsSuperuser: admin}
}

// call is a request of u through the routes, as the server answers it.
func (w *trashWorld) call(u *auth.User, method, path string, body any) *httptest.ResponseRecorder {
	w.t.Helper()
	var raw io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			w.t.Fatal(err)
		}
		raw = bytes.NewReader(b)
	}
	r := httptest.NewRequest(method, path, raw)
	r.Header.Set("Authorization", "Bearer "+w.tokens[u.ID])
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "192.0.2.10:5555"
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	contractRecord(w.t, method, path, rec)
	return rec
}

// ── the whole catalog, before and after ───────────────────────────────────────

// catalog is every row of every table: table → the row's key → its columns.
type catalog map[string]map[string]map[string]any

func (w *trashWorld) catalog() catalog {
	w.t.Helper()
	out := catalog{}
	for _, tb := range w.tables {
		rows, err := w.db.Query(w.ctx, `SELECT to_jsonb(x)::text FROM `+tb.name+` x`)
		if err != nil {
			w.t.Fatal(err)
		}
		held := map[string]map[string]any{}
		for rows.Next() {
			var text string
			if err := rows.Scan(&text); err != nil {
				w.t.Fatal(err)
			}
			cols := map[string]any{}
			dec := json.NewDecoder(strings.NewReader(text))
			dec.UseNumber()
			if err := dec.Decode(&cols); err != nil {
				w.t.Fatal(err)
			}
			key := text
			if tb.hasID {
				key = fmt.Sprint(cols["id"])
			}
			held[key] = cols
		}
		if err := rows.Err(); err != nil {
			w.t.Fatal(err)
		}
		out[tb.name] = held
	}
	return out
}

// left is what a request did to the catalog, as counts a test can state whole:
//
//	removed  "runs": 3                   rows that are no longer there
//	added    "audit_logs": 1             rows that were not there
//	cut      "datasources.flow_id": 1    rows whose column went from a value to NULL
//	changed  "flows.next_run_at": 1      rows whose column changed in any other way
//
// A table or a column that is not named did not change.
type left struct {
	removed, added, cut, changed map[string]int
}

func (l left) String() string {
	part := func(name string, m map[string]int) string {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := []string{}
		for _, k := range keys {
			out = append(out, fmt.Sprintf("%s: %d", k, m[k]))
		}
		return name + " {" + strings.Join(out, ", ") + "}"
	}
	return part("removed", l.removed) + " " + part("added", l.added) + " " + part("cut", l.cut) + " " + part("changed", l.changed)
}

// since is what changed from before to after. Tables whose name starts with one of `but` are
// left out (the trash's own, when what is compared is everything else).
func since(before, after catalog, but ...string) left {
	l := left{removed: map[string]int{}, added: map[string]int{}, cut: map[string]int{}, changed: map[string]int{}}
tables:
	for table, was := range before {
		for _, prefix := range but {
			if strings.HasPrefix(table, prefix) {
				continue tables
			}
		}
		is := after[table]
		for key, a := range was {
			b, there := is[key]
			if !there {
				l.removed[table]++
				continue
			}
			for col, av := range a {
				bv := b[col]
				if fmt.Sprint(av) == fmt.Sprint(bv) {
					continue
				}
				if av != nil && bv == nil {
					l.cut[table+"."+col]++
				} else {
					l.changed[table+"."+col]++
				}
			}
		}
		for key := range is {
			if _, there := was[key]; !there {
				l.added[table]++
			}
		}
	}
	return l
}

// doing is what one request leaves outside the trash's own tables, with its answer.
func (w *trashWorld) doing(u *auth.User, method, path string, body any) (*httptest.ResponseRecorder, left) {
	w.t.Helper()
	w.before = w.catalog()
	rec := w.call(u, method, path, body)
	return rec, since(w.before, w.catalog(), "trash_")
}

func (w *trashWorld) on() bool { return w.d.trashDays() > 0 }

// item is the trash's item of an object; 0: it is not in the trash.
func (w *trashWorld) item(kind string, id int64) int64 {
	w.t.Helper()
	return w.count(`SELECT coalesce(max(id), 0) FROM trash_items WHERE kind = $1 AND object_id = $2`, kind, id)
}

// restored is the second half of a deletion's test. With the trash off, the deletion left
// nothing in the trash. With it on, an administrator restores the object, and from before the
// deletion (the last doing()) to now the whole catalog, the trash's tables with it, differs by
// `want` and nothing else: the audit of the two actions, and what is of the moment.
func (w *trashWorld) restored(kind string, id int64, want left) {
	w.t.Helper()
	item := w.item(kind, id)
	if !w.on() {
		if n := w.count(`SELECT (SELECT count(*) FROM trash_items) + (SELECT count(*) FROM trash_rows)`); item != 0 || n != 0 {
			w.t.Fatalf("with the trash off a deletion kept something: item %d, %d rows", item, n)
		}
		return
	}
	if item == 0 {
		w.t.Fatalf("the deleted %s %d is not in the trash", kind, id)
	}
	rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", item), nil)
	w.leaves(rec, since(w.before, w.catalog()), http.StatusOK, want)
}

// leaves checks an answer's status and that the request left exactly `want`.
func (w *trashWorld) leaves(rec *httptest.ResponseRecorder, got left, status int, want left) {
	w.t.Helper()
	if rec != nil && rec.Code != status {
		w.t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	for _, m := range []*map[string]int{&want.removed, &want.added, &want.cut, &want.changed} {
		if *m == nil {
			*m = map[string]int{}
		}
	}
	if got.String() != want.String() {
		w.t.Fatalf("the request left\n  %s\nwant\n  %s", got, want)
	}
}

// refused checks a refusal: its status, a part of its sentence, and nothing changed.
func (w *trashWorld) refused(rec *httptest.ResponseRecorder, got left, status int, sentence string) {
	w.t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), sentence) {
		w.t.Fatalf("status %d %s, want %d with %q", rec.Code, rec.Body, status, sentence)
	}
	if empty := (left{removed: map[string]int{}, added: map[string]int{}, cut: map[string]int{}, changed: map[string]int{}}); got.String() != empty.String() {
		w.t.Fatalf("a refusal left %s", got)
	}
}

func (w *trashWorld) count(sql string, args ...any) int64 {
	w.t.Helper()
	var n int64
	if err := w.db.QueryRow(w.ctx, sql, args...).Scan(&n); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return n
}
