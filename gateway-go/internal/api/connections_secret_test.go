package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/connpayload"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
)

func TestWeakerTLSIsLessProtectionThanThePasswordWasGivenTo(t *testing.T) {
	for _, c := range []struct {
		kind, before, after string
		weaker              bool
	}{
		{"postgresql", `{"tls":"verify"}`, `{"tls":"verify"}`, false},
		{"postgresql", `{"tls":"verify"}`, `{"tls":"trust"}`, true},
		{"postgresql", `{"tls":"verify"}`, `{"tls":"none"}`, true},
		{"postgresql", `{"tls":"verify"}`, `{}`, true}, // the driver's own way
		{"postgresql", `{"tls":"trust"}`, `{"tls":"none"}`, true},
		{"postgresql", `{"tls":"none"}`, `{"tls":"trust"}`, false},
		{"postgresql", `{"tls":"none"}`, `{"tls":"verify"}`, false},
		{"postgresql", `{"tls":"verify","ca_cert":"A"}`, `{"tls":"verify","ca_cert":" A "}`, false},
		{"postgresql", `{"tls":"verify","ca_cert":"A"}`, `{"tls":"verify","ca_cert":"B"}`, true},
		{"postgresql", `{"tls":"verify"}`, `{"tls":"verify","ca_cert":"B"}`, true},
		{"postgresql", `{"tls":"verify","ca_cert":"A"}`, `{"tls":"verify"}`, false},
		{"clickhouse", `{}`, `{"tls":"verify"}`, false},
		{"clickhouse", `{}`, `{"tls":"trust"}`, true}, // on 8443 it verified
		{"trino", ``, `{"tls":"none"}`, true},
		{"mysql", `{}`, `{}`, false},
		{"sqlserver", `{}`, `{"tls":"trust"}`, true}, // unset is verified
		{"sqlserver", `{}`, `{"tls":"verify"}`, false},
		{"smtp", `{"tls":"starttls"}`, `{"tls":"none"}`, true},
		{"smtp", `{}`, `{"tls":"none"}`, true},
		{"smtp", `{"tls":"none"}`, `{"tls":"ssl"}`, false},
		{"smtp", `{"tls":"ssl"}`, `{"tls":"starttls"}`, false},
		{"kafka", `{"security":"sasl_tls"}`, `{"security":"sasl_plaintext"}`, true},
		{"kafka", `{"security":"sasl_tls"}`, `{"security":"sasl_tls","verify_tls":false}`, true},
		{"kafka", `{"security":"sasl_plaintext"}`, `{"security":"sasl_tls"}`, false},
		{"mlflow", `{"auth":"basic"}`, `{"auth":"basic","verify_tls":false}`, true},
		{"mlflow", `{"auth":"basic","verify_tls":false}`, `{"auth":"basic"}`, false},
		{"s3", `{}`, `{}`, false},
		{"sharepoint", `{"library":"a"}`, `{"library":"b"}`, false},
		{"api", `{"auth":"bearer"}`, `{"auth":"bearer","test_path":"/x"}`, false},
	} {
		if got := weakerTLS(&connpayload.Conn{DBType: c.kind, Host: "h:1", Extra: c.before}, c.after); got != c.weaker {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// secretWorld is a gateway whose engine answers every test with ok and keeps what it was sent.
func secretWorld(t *testing.T) (*trashWorld, *[]map[string]any) {
	t.Helper()
	w := newTrashWorld(t)
	sent := []map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		sent = append(sent, body)
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"ok": true}`))
	}))
	t.Cleanup(srv.Close)
	e, err := engine.New(srv.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	w.d.Engine = e
	return w, &sent
}

func (w *trashWorld) savedConnection(kind, extra string) (int64, string) {
	w.t.Helper()
	enc, err := w.d.Fernet.Encrypt("the administrator's password")
	if err != nil {
		w.t.Fatal(err)
	}
	return w.mk("connections", row{"name": "Sales " + kind, "project_id": w.folder, "db_type": kind, "host": "db.example.com", "port": 5000,
		"username": "reader", "database": "shop", "extra": extra, "password_encrypted": enc}), enc
}

// Whoever has CONNECT, and not the password, cannot have it sent anywhere but where it was given for.
func TestAStoredPasswordNeverFollowsAConnection(t *testing.T) {
	w, sent := secretWorld(t)
	tls := map[string]string{"smtp": `{"tls": "ssl", "from_address": "a@example.com"}`, "s3": `{}`}
	for kind := range movedKinds {
		extra, special := tls[kind]
		if !special {
			extra = `{"tls": "verify"}`
		}
		id, enc := w.savedConnection(kind, extra)
		path := fmt.Sprintf("/connections/%d", id)
		row := func() (host, user, password, options string, port int64) {
			w.t.Helper()
			if err := w.db.QueryRow(w.ctx, `SELECT host, username, password_encrypted, extra, port FROM connections WHERE id = $1`, id).
				Scan(&host, &user, &password, &options, &port); err != nil {
				t.Fatal(err)
			}
			return
		}
		refused := []map[string]any{{"host": "evil.example.net"}, {"port": 5001}, {"username": "other"}, {"host": "evil.example.net", "name": "New name"}}
		switch kind {
		case "s3":
		case "smtp":
			refused = append(refused, map[string]any{"extra": `{"tls": "none", "from_address": "a@example.com"}`})
		default:
			refused = append(refused, map[string]any{"extra": `{"tls": "none"}`}, map[string]any{"extra": `{"tls": "trust"}`})
		}
		for _, body := range refused {
			rec := w.call(w.editor, http.MethodPatch, path, body)
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "typed again") {
				t.Errorf("%s %v: %d %s", kind, body, rec.Code, rec.Body)
			}
		}
		if h, u, p, x, port := row(); h != "db.example.com" || u != "reader" || p != enc || x != extra || port != 5000 {
			t.Fatalf("%s: a refused edit left %s %s %s %d", kind, h, u, x, port)
		}
		// the same address, written otherwise or with the rest changed: nothing to type
		for _, body := range []map[string]any{{"host": " DB.example.com "}, {"port": 5000, "username": "reader", "description": "d", "database": "other"}} {
			if rec := w.call(w.editor, http.MethodPatch, path, body); rec.Code != http.StatusOK {
				t.Errorf("%s %v: %d %s", kind, body, rec.Code, rec.Body)
			}
		}
		if _, _, p, _, _ := row(); p != enc {
			t.Errorf("%s: the password changed without being typed", kind)
		}
		// typed again: it goes; and the audit says from where to where
		if rec := w.call(w.editor, http.MethodPatch, path, map[string]any{"host": "new.example.com", "password": "mine"}); rec.Code != http.StatusOK {
			t.Errorf("%s typed again: %d %s", kind, rec.Code, rec.Body)
		}
		_, _, p, _, _ := row()
		if clear, err := w.d.Fernet.Decrypt(p); err != nil || clear != "mine" {
			t.Errorf("%s: the password typed is not the one stored", kind)
		}
		if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'connection.update' AND target_id = $1 AND detail::text LIKE '%new.example.com%'
				AND lower(detail::text) LIKE '%db.example.com%'`, id); n != 1 {
			t.Errorf("%s: the move is not in the audit", kind)
		}
		// taken away with an empty one: there is nothing left to send
		if rec := w.call(w.editor, http.MethodPatch, path, map[string]any{"host": "third.example.com", "password": ""}); rec.Code != http.StatusOK {
			t.Errorf("%s emptied: %d %s", kind, rec.Code, rec.Body)
		}
		if _, _, p, _, _ := row(); p != "" {
			t.Errorf("%s: a password stayed", kind)
		}
		// and with none stored, the address is free
		if rec := w.call(w.editor, http.MethodPatch, path, map[string]any{"host": "fourth.example.com"}); rec.Code != http.StatusOK {
			t.Errorf("%s without a password: %d %s", kind, rec.Code, rec.Body)
		}
	}
	if len(*sent) != 0 {
		t.Errorf("an edit asked the engine: %v", *sent)
	}
}

// The test of a saved connection takes the form's encryption before it is saved: not a weaker one.
func TestTheTestOfASavedConnectionDoesNotWeakenItsEncryption(t *testing.T) {
	w, sent := secretWorld(t)
	id, _ := w.savedConnection("postgresql", `{"tls": "trust"}`)
	path := fmt.Sprintf("/connections/%d/test", id)
	if rec := w.call(w.editor, http.MethodPost, path, map[string]any{"extra": `{"tls": "none"}`}); rec.Code != http.StatusUnprocessableEntity || len(*sent) != 0 {
		t.Fatalf("weaker: %d %s, sent %v", rec.Code, rec.Body, *sent)
	}
	for _, body := range []any{nil, map[string]any{"extra": `{"tls": "trust"}`}, map[string]any{"extra": `{"tls": "verify"}`}} {
		if rec := w.call(w.editor, http.MethodPost, path, body); rec.Code != http.StatusOK {
			t.Errorf("%v: %d %s", body, rec.Code, rec.Body)
		}
	}
	if len(*sent) != 3 {
		t.Errorf("the engine was asked %d times", len(*sent))
	}
	for kind, c := range map[string][2]string{
		"kafka":  {`{"security": "sasl_tls", "mechanism": "SCRAM-SHA-256"}`, `{"security": "sasl_tls", "mechanism": "PLAIN"}`},
		"mlflow": {`{"auth": "basic"}`, `{"auth": "bearer"}`},
	} {
		id := w.mk("connections", row{"name": kind, "project_id": w.folder, "db_type": kind, "host": map[string]string{"kafka": "127.0.0.1:1", "mlflow": "https://127.0.0.1:1"}[kind],
			"username": "ann", "extra": c[0], "password_encrypted": "never read: the refusal comes first"})
		for _, extra := range []string{c[1], strings.Replace(strings.Replace(c[0], "}", `, "verify_tls": false}`, 1), "  ", " ", 1)} {
			rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/connections/%d/test", id), map[string]any{"extra": extra})
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "typed again") {
				t.Errorf("%s %s: %d %s", kind, extra, rec.Code, rec.Body)
			}
		}
	}
}
