package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

// The pod's configuration and report routes on a real database: only the pod token of that very
// consumer opens them; the configuration carries no secret; a report that is not one is refused.

func TestStreamPodConfigAndReport(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set: run gateway-go/scripts/test.sh")
	}
	ctx := context.Background()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// the auth package's tests TRUNCATE the users: one at a time
	lock, err := db.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := lock.Exec(ctx, `SELECT pg_advisory_lock(7101)`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = lock.Exec(ctx, `SELECT pg_advisory_unlock(7101)`) }()
	one := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	stamp := time.Now().UnixNano()
	user := one(`INSERT INTO users (email, full_name, hashed_password, is_active, is_superuser, is_observer, is_service, created_at)
		VALUES ($1, '', 'x', true, false, false, false, now()) RETURNING id`, fmt.Sprintf("sp-%d@x.test", stamp))
	folder := one(`INSERT INTO projects (name, description, created_at) VALUES ($1, '', now()) RETURNING id`, fmt.Sprintf("sp-%d", stamp))
	conn := one(`INSERT INTO connections (name, description, project_id, owner_id, db_type, host, username, password_encrypted, database,
		db_schema, extra, created_at, updated_at) VALUES ('sp-kafka', '', $1, $2, 'kafka', 'broker:9092', 'app', 'gAAAA-not-a-real-token', '', '',
		'{"security": "sasl_plaintext"}', now(), now()) RETURNING id`, folder, user)
	mine := one(`INSERT INTO stream_consumers (name, project_id, creator_id, connection_id, topic, columns, state, created_at, updated_at)
		VALUES ('sp mine', $1, $2, $3, 'orders', '[{"name": "id", "type": "integer", "path": "id"}]', 'active', now(), now()) RETURNING id`, folder, user, conn)
	other := one(`INSERT INTO stream_consumers (name, project_id, creator_id, connection_id, topic, state, created_at, updated_at)
		VALUES ('sp other', $1, $2, $3, 'orders', 'active', now(), now()) RETURNING id`, folder, user, conn)
	defer func() {
		exec(`DELETE FROM stream_consumers WHERE project_id = $1`, folder)
		exec(`DELETE FROM connections WHERE id = $1`, conn)
		exec(`DELETE FROM projects WHERE id = $1`, folder)
		exec(`DELETE FROM users WHERE id = $1`, user)
	}()
	token, err := streams.RotatePodToken(ctx, db, mine)
	if err != nil {
		t.Fatal(err)
	}
	otherToken, err := streams.RotatePodToken(ctx, db, other)
	if err != nil {
		t.Fatal(err)
	}
	gw := &config.Config{ScriptsEnabled: true, ScriptsNamespace: "scripts", ScriptsRegistry: "registry:5000"}
	gw.Jobs.Streams.Image = "tabularia-stream:test"
	d := &Deps{DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Config: gw}
	call := func(h streamPodHandler, method, tok string, id int64, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/internal/stream-consumers/x", bytes.NewReader(body))
		r.SetPathValue("consumer_id", strconv.FormatInt(id, 10))
		if tok != "" {
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		w := httptest.NewRecorder()
		streamPod(d, h).ServeHTTP(w, r)
		return w
	}

	// only this consumer's own token
	for _, tok := range []string{"", otherToken, "tsp_nothing"} {
		if w := call(streamConfig, http.MethodGet, tok, mine, nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("config with %q: %d", tok, w.Code)
		}
		if w := call(streamReport, http.MethodPost, tok, mine, []byte(`{"doing": "reading"}`)); w.Code != http.StatusUnauthorized {
			t.Fatalf("report with %q: %d", tok, w.Code)
		}
	}

	w := call(streamConfig, http.MethodGet, token, mine, nil)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "gAAAA") {
		t.Fatalf("the secret reached the pod: %s", w.Body.String())
	}
	var cfg struct {
		State, Revision, Topic, Group string
		Columns                       []map[string]string
		Batch                         struct{ Rows, Seconds int64 }
		Connection                    struct {
			Servers            []string
			Security, Username string
		}
		Offsets map[string]int64
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.State != "active" || len(cfg.Revision) != 64 || cfg.Topic != "orders" || cfg.Group != streams.GroupOf(mine) ||
		len(cfg.Columns) != 1 || cfg.Batch.Rows != streams.DefaultBatchRows || cfg.Connection.Username != "app" ||
		cfg.Connection.Security != "sasl_plaintext" || len(cfg.Connection.Servers) != 1 || cfg.Offsets == nil {
		t.Fatalf("%s", w.Body.String())
	}

	// a report: checked, kept, answered with the poll
	for body, code := range map[string]int{
		`not json`:                              http.StatusUnprocessableEntity,
		`{"doing": "dancing"}`:                  http.StatusUnprocessableEntity,
		`{"doing": "reading", "lag": {"0": 3}}`: http.StatusOK,
	} {
		if w := call(streamReport, http.MethodPost, token, mine, []byte(body)); w.Code != code {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	big := []byte(`{"doing": "reading", "error": "` + strings.Repeat("x", streams.ReportMaxBytes) + `"}`)
	if w := call(streamReport, http.MethodPost, token, mine, big); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("a report too large: %d", w.Code)
	}
	exec(`UPDATE stream_consumers SET state = 'paused' WHERE id = $1`, mine)
	w = call(streamReport, http.MethodPost, token, mine, []byte(`{"doing": "reading"}`))
	var polled streams.Polled
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &polled) != nil || polled.State != "paused" || polled.Revision != cfg.Revision {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}

	// consumers switched off here: a pod left over is not let in
	gw.Jobs.Streams.Image = ""
	if w := call(streamConfig, http.MethodGet, token, mine, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("a pod of consumers switched off: %d", w.Code)
	}
	gw.Jobs.Streams.Image = "tabularia-stream:test"
	// a connection that is not Kafka any more: said, not a failure of the gateway; the pod's
	// report of it is kept, answered with no revision
	exec(`UPDATE connections SET db_type = 'postgresql' WHERE id = $1`, conn)
	if w := call(streamConfig, http.MethodGet, token, mine, nil); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "not a Kafka connection") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	w = call(streamReport, http.MethodPost, token, mine, []byte(`{"doing": "stopped", "error": "not a Kafka connection"}`))
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &polled) != nil || polled.State != "paused" || polled.Revision != "" {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
