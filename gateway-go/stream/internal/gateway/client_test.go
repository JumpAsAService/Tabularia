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
