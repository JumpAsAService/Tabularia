package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The pod's client, with a gateway and a storage stood in. What is defended: it speaks with the
// pod's token and nothing else; every answer of the gateway is told apart (a batch taken, a
// refusal with the recorded offsets, a gateway in trouble, which is not an answer about the
// batch); the file is uploaded whole, with its length.

func TestABatchIsBegunUploadedAndCommittedWithThePodsToken(t *testing.T) {
	var asked []string
	var uploaded []byte
	var length int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		switch {
		case r.Method == http.MethodPut:
			uploaded, length = body, r.ContentLength
		case strings.HasSuffix(r.URL.Path, "/batches"):
			_ = json.NewEncoder(w).Encode(Begun{Batch: "20261201T020000Z-0000000a", UploadURL: "http://" + r.Host + "/put/the-part?signed", ExpiresIn: 900})
		default:
			_ = json.NewEncoder(w).Encode(Committed{Rows: 300, Parts: 3, Offsets: map[int32]int64{0: 100, 1: 40}})
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/", 7, "tsp_secret")
	ctx := context.Background()
	begun, ref, err := c.Begin(ctx)
	if err != nil || ref != nil || begun.Batch != "20261201T020000Z-0000000a" {
		t.Fatalf("begin: %+v %+v %v", begun, ref, err)
	}
	path := filepath.Join(t.TempDir(), "batch.parquet")
	if err := os.WriteFile(path, []byte("PAR1 the rows PAR1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Upload(ctx, begun.UploadURL, path); err != nil {
		t.Fatal(err)
	}
	if string(uploaded) != "PAR1 the rows PAR1" || length != 18 {
		t.Errorf("uploaded %q with a length of %d", uploaded, length)
	}
	done, ref, err := c.Commit(ctx, begun.Batch, Commit{Rows: 100, From: map[int32]int64{0: 0, 1: 0}, To: map[int32]int64{0: 60, 1: 40}})
	if err != nil || ref != nil || done.Rows != 300 || done.Offsets[0] != 100 || done.Offsets[1] != 40 {
		t.Fatalf("commit: %+v %+v %v", done, ref, err)
	}
	want := []string{
		"POST /internal/stream-consumers/7/batches Bearer tsp_secret ",
		"PUT /put/the-part  PAR1 the rows PAR1", // the link is the storage's: the pod's token does not go there
		`POST /internal/stream-consumers/7/batches/20261201T020000Z-0000000a/commit Bearer tsp_secret {"rows":100,"from":{"0":0,"1":0},"to":{"0":60,"1":40}}`,
	}
	if strings.Join(asked, "\n") != strings.Join(want, "\n") {
		t.Errorf("asked:\n%s", strings.Join(asked, "\n"))
	}
}

func TestEveryAnswerOfTheGatewayIsToldApart(t *testing.T) {
	status, body := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := New(srv.URL, 7, "tsp_secret")
	commit := func() (*Committed, *Refusal, error) {
		return c.Commit(context.Background(), "b", Commit{Rows: 1, From: map[int32]int64{0: 0}, To: map[int32]int64{0: 1}})
	}
	for _, code := range []string{Busy, Paused, Expired, Stale} {
		status, body = 409, `{"detail": "why", "code": "`+code+`", "offsets": {"0": 25, "3": 7}}`
		done, ref, err := commit()
		if err != nil || done != nil || ref == nil || ref.Status != 409 || ref.Code != code || ref.Offsets[0] != 25 || ref.Offsets[3] != 7 {
			t.Errorf("%s: %+v %+v %v", code, done, ref, err)
		}
	}
	status, body = 422, `{"detail": "The new rows do not have this datasource's columns (removed: note): nothing was added."}`
	if _, ref, err := commit(); err != nil || ref == nil || ref.Status != 422 || ref.Code != "" || !strings.Contains(ref.Detail, "removed: note") {
		t.Errorf("a batch that cannot be taken: %+v %v", ref, err)
	}
	status, body = 401, `{"detail": "Not the pod token of this consumer"}`
	if _, ref, err := commit(); err != nil || ref == nil || ref.Status != 401 {
		t.Errorf("a token that is not the pod's: %+v %v", ref, err)
	}
	// a gateway in trouble says nothing of the batch: asked again, never taken as a refusal
	for _, s := range []int{500, 502, 503} {
		status, body = s, "upstream is away"
		if done, ref, err := commit(); err == nil || ref != nil || done != nil {
			t.Errorf("%d: %+v %+v %v", s, done, ref, err)
		}
	}
	// a storage that refuses the upload is an error, with its status
	status, body = 403, "expired"
	path := filepath.Join(t.TempDir(), "b.parquet")
	_ = os.WriteFile(path, []byte("x"), 0o600)
	if err := c.Upload(context.Background(), srv.URL+"/put", path); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("a refused upload: %v", err)
	}
}

func TestTheConfigurationAndTheReportAreAskedWithThePodsToken(t *testing.T) {
	status := http.StatusOK
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"detail": "the consumer's connection is not a Kafka connection"}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/config") {
			_, _ = w.Write([]byte(`{"state": "active", "revision": "abc", "topic": "orders", "format": "json",
				"columns": [{"name": "id", "type": "integer", "path": "customer.id"}], "batch": {"rows": 500, "seconds": 15},
				"start": {"where": "time", "at": "2026-12-01T08:00:00Z"}, "group": "tabularia-stream-7",
				"connection": {"servers": ["b1:9093"], "security": "sasl_tls", "mechanism": "PLAIN", "username": "app", "verify_tls": true, "ca_cert": ""},
				"offsets": {"0": 12, "3": 4}}`))
			return
		}
		_, _ = w.Write([]byte(`{"state": "paused", "revision": "abd"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, 7, "tsp_secret")
	ctx := context.Background()
	cfg, ref, err := c.Config(ctx)
	if err != nil || ref != nil {
		t.Fatalf("%v %v", ref, err)
	}
	if cfg.Revision != "abc" || cfg.Columns[0].Path != "customer.id" || cfg.Batch.Rows != 500 || cfg.Start.At == nil ||
		cfg.Connection.Username != "app" || cfg.Offsets[3] != 4 {
		t.Fatalf("%+v", cfg)
	}
	if off, err := c.Offsets(ctx); err != nil || off[0] != 12 || len(off) != 2 {
		t.Fatalf("%v %v", off, err)
	}
	polled, err := c.Report(ctx, Report{Doing: "reading", Lag: map[int32]int64{0: 3}})
	if err != nil || polled.State != "paused" || polled.Revision != "abd" {
		t.Fatalf("%+v %v", polled, err)
	}
	if !strings.HasPrefix(asked[0], "GET /internal/stream-consumers/7/config Bearer tsp_secret") ||
		!strings.HasPrefix(asked[2], `POST /internal/stream-consumers/7/report Bearer tsp_secret {"doing":"reading"`) {
		t.Fatalf("%q", asked)
	}
	// a refusal says why; a token refused is ErrToken, for both
	status = http.StatusConflict
	if _, ref, err := c.Config(ctx); err != nil || ref == nil || !strings.Contains(ref.Detail, "not a Kafka connection") {
		t.Fatalf("%v %v", ref, err)
	}
	status = http.StatusUnauthorized
	if _, _, err := c.Config(ctx); err != ErrToken {
		t.Fatalf("config: %v", err)
	}
	if _, err := c.Report(ctx, Report{Doing: "reading"}); err != ErrToken {
		t.Fatalf("report: %v", err)
	}
	status = http.StatusBadGateway
	if _, err := c.Report(ctx, Report{Doing: "reading"}); err == nil || err == ErrToken {
		t.Fatalf("a gateway in trouble: %v", err)
	}
}

func TestAFailedUploadDoesNotSayItsSignedLink(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	link := srv.URL + "/put/the-part?X-Amz-Signature=deadbeef&X-Amz-Credential=someone"
	srv.Close() // nothing answers there any more
	path := filepath.Join(t.TempDir(), "batch.parquet")
	if err := os.WriteFile(path, []byte("PAR1"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := New("http://gateway.test", 7, "tsp_x").Upload(context.Background(), link, path)
	if err == nil || strings.Contains(err.Error(), "Signature") || strings.Contains(err.Error(), "deadbeef") || strings.Contains(err.Error(), "Credential") {
		t.Fatalf("%v", err)
	}
}
