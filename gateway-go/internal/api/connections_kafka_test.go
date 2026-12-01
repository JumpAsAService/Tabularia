package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/connpayload"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/secret"
)

// The Kafka connection through the routes (docs/specs/stream-connection.md), on the real schema,
// with a broker in the test's own process.

func kafkaWorld(t *testing.T) (*trashWorld, string) {
	t.Helper()
	w := newTrashWorld(t)
	f, err := secret.NewFernet(modelsTestFernetKey)
	if err != nil {
		t.Fatal(err)
	}
	w.d.Fernet = f
	c, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.EnableSASL(), kfake.Superuser("SCRAM-SHA-256", "ann", "the password"),
		kfake.SeedTopics(2, "orders"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	seeds := strings.Join(c.ListenAddrs(), ",")
	cl, err := kgo.NewClient(kgo.SeedBrokers(c.ListenAddrs()...), kgo.SASL(scram.Auth{User: "ann", Pass: "the password"}.AsSha256Mechanism()))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var recs []*kgo.Record
	for i := 0; i < 6; i++ {
		recs = append(recs, &kgo.Record{Topic: "orders", Value: []byte(fmt.Sprintf(`{"id": %d, "total": %d.5}`, i, i))})
	}
	if err := cl.ProduceSync(ctx, recs...).FirstErr(); err != nil {
		t.Fatal(err)
	}
	return w, seeds
}

func (w *trashWorld) json(rec interface{ Bytes() []byte }) map[string]any {
	w.t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Bytes(), &out); err != nil {
		w.t.Fatalf("%s: %v", rec.Bytes(), err)
	}
	return out
}

func TestAKafkaConnectionMadeTestedListedSampledAndDeleted(t *testing.T) {
	w, seeds := kafkaWorld(t)
	extra := `{"security": "sasl_plaintext", "mechanism": "SCRAM-SHA-256"}`
	draft := map[string]any{"name": "events", "db_type": "kafka", "host": " " + strings.ReplaceAll(seeds, ",", " , ") + " ",
		"username": "ann", "password": "the password", "extra": extra}
	folder := fmt.Sprintf("/projects/%d", w.folder)

	// a draft, tested before it is saved
	rec := w.call(w.editor, http.MethodPost, folder+"/connections/test", draft)
	if got := w.json(rec.Body); rec.Code != http.StatusOK || got["ok"] != true || got["brokers"] != 1.0 {
		t.Fatalf("the draft's test: %d %s", rec.Code, rec.Body)
	}
	bad := map[string]any{}
	for k, v := range draft {
		bad[k] = v
	}
	bad["password"] = "a wrong one"
	if got := w.json(w.call(w.editor, http.MethodPost, folder+"/connections/test", bad).Body); got["ok"] != false || got["code"] != "auth" {
		t.Fatalf("a wrong password: %v", got)
	}

	// refusals before anything is stored
	for field, value := range map[string]any{"host": "no-port", "extra": `{"security": "ssl"}`, "username": "", "password": ""} {
		body := map[string]any{}
		for k, v := range draft {
			body[k] = v
		}
		body[field] = value
		if rec := w.call(w.editor, http.MethodPost, folder+"/connections", body); rec.Code != http.StatusUnprocessableEntity ||
			!strings.Contains(rec.Body.String(), "Kafka") {
			t.Errorf("%s = %v: %d %s", field, value, rec.Code, rec.Body)
		}
	}

	// saved: the servers as one list, no port, the password encrypted and never answered
	rec = w.call(w.editor, http.MethodPost, folder+"/connections", draft)
	if rec.Code != http.StatusCreated {
		t.Fatalf("saving: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "the password") {
		t.Fatal("the password in the answer")
	}
	id := int64(w.json(rec.Body)["id"].(float64))
	var host, stored string
	var port *int64
	if err := w.db.QueryRow(w.ctx, `SELECT host, port, password_encrypted FROM connections WHERE id = $1`, id).Scan(&host, &port, &stored); err != nil {
		t.Fatal(err)
	}
	if host != seeds || port != nil || stored == "" || strings.Contains(stored, "the password") {
		t.Fatalf("stored: %q %v %q", host, port, stored)
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'connection.create' AND target_id = $1 AND detail LIKE '%sasl_plaintext%'`, id); n != 1 {
		t.Fatalf("the audit: %d", n)
	}
	path := fmt.Sprintf("/connections/%d", id)

	// the saved one tested, its topics, a sample with the columns proposed
	if got := w.json(w.call(w.editor, http.MethodPost, path+"/test", nil).Body); got["ok"] != true {
		t.Fatalf("the saved test: %v", got)
	}
	rec = w.call(w.editor, http.MethodPost, path+"/kafka/topics", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `{"name":"orders","partitions":2}`) {
		t.Fatalf("topics: %d %s", rec.Code, rec.Body)
	}
	rec = w.call(w.editor, http.MethodPost, path+"/kafka/sample", map[string]any{"topic": "orders", "count": 4})
	got := w.json(rec.Body)
	if rec.Code != http.StatusOK || len(got["messages"].([]any)) != 4 || !strings.Contains(rec.Body.String(), `{"name":"id","type":"integer","path":"id"}`) ||
		!strings.Contains(rec.Body.String(), `{"name":"total","type":"number","path":"total"}`) {
		t.Fatalf("a sample: %d %s", rec.Code, rec.Body)
	}
	for body, want := range map[string]int{`{"topic": ""}`: 422, `{"topic": "orders", "from": "middle"}`: 422,
		`{"topic": "orders", "count": 51}`: 422, `{"topic": "nowhere"}`: 502, `not json`: 422} {
		var v any = json.RawMessage(body)
		if body == "not json" {
			v = "not json"
		}
		if rec := w.call(w.editor, http.MethodPost, path+"/kafka/sample", v); rec.Code != want {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	// whoever has no CONNECT on the folder: nothing
	other := w.user("other", false)
	for _, p := range []string{path + "/test", path + "/kafka/topics", path + "/kafka/sample"} {
		if rec := w.call(other, http.MethodPost, p, map[string]any{"topic": "orders"}); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Errorf("%s without CONNECT: %d", p, rec.Code)
		}
	}

	// edited: other servers ask for the password again; a description does not
	if rec := w.call(w.editor, http.MethodPatch, path, map[string]any{"host": seeds + ",127.0.0.1:1"}); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), "typed again") {
		t.Fatalf("other servers without the password: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.editor, http.MethodPatch, path, map[string]any{"description": "the events"}); rec.Code != http.StatusOK {
		t.Fatalf("a description: %d %s", rec.Code, rec.Body)
	}
	// plain from now on: no user and no secret are kept
	if rec := w.call(w.editor, http.MethodPatch, path, map[string]any{"extra": `{"security": "plaintext"}`}); rec.Code != http.StatusOK {
		t.Fatalf("to plain: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM connections WHERE id = $1 AND username = '' AND password_encrypted = ''`, id); n != 1 {
		t.Fatalf("plain keeps no user nor secret: %d", n)
	}

	// it is not a database: not a datasource's, no tables; the engine would get its kind only
	if rec := w.call(w.editor, http.MethodPost, folder+"/datasources/database", map[string]any{"name": "x", "connection_id": id,
		"source_type": "table", "source_ref": "orders"}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not a database") {
		t.Errorf("a datasource of it: %d %s", rec.Code, rec.Body)
	}
	if rec := w.call(w.editor, http.MethodGet, path+"/tables", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("its tables: %d %s", rec.Code, rec.Body)
	}
	conn, err := connpayload.Load(w.ctx, w.db, id)
	if err != nil {
		t.Fatal(err)
	}
	if p := connpayload.Payload(conn); len(p) != 1 || p.Value("db_type") != "kafka" {
		t.Errorf("what the engine would get: %v", p)
	}

	// deleted: to the trash, as every connection
	if rec := w.call(w.editor, http.MethodDelete, path, nil); rec.Code != http.StatusNoContent || w.item("connection", id) == 0 {
		t.Fatalf("deleted: %d %s", rec.Code, rec.Body)
	}
}
