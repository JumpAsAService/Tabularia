package pod

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapiwire"
)

// A column taken out of the definition is not a column of the cube, as it is none of the REST routes.
func TestCubeKeepsOnlyTheColumnsTheDefinitionPublishes(t *testing.T) {
	tab := &Table{Columns: []Column{{Name: "id", Type: "BIGINT"}, {Name: "secret", Type: "BIGINT"}, {Name: "city", Type: "VARCHAR"}}}
	cube := cubeOf(&dataapiwire.Resource{Name: "r", Columns: []string{"id", "city"}}, tab)
	var seen []string
	for _, m := range cube.Measures {
		seen = append(seen, m.Column)
	}
	for _, d := range cube.Dimensions {
		seen = append(seen, d.Column)
	}
	for _, c := range cube.Skipped {
		seen = append(seen, c.Name)
	}
	if got := strings.Join(seen, ","); !strings.Contains(got, "id") || !strings.Contains(got, "city") || strings.Contains(got, "secret") {
		t.Errorf("the cube is made of %q", got)
	}
}

// The error of a download never carries the link: it holds the credential and the signature.
func TestDownloadErrorsDoNotCarryTheLink(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	link := srv.URL + "/x.parquet?X-Amz-Credential=AKIASECRET&X-Amz-Signature=deadbeef"
	srv.Close() // nobody answers: Do fails with a *url.Error
	p := &Preparer{Dir: t.TempDir(), HTTP: http.DefaultClient}
	for _, l := range []string{link, "http://bad host/x?X-Amz-Signature=deadbeef"} {
		err := p.download(context.Background(), l, filepath.Join(p.Dir, "x.parquet"))
		if err == nil {
			t.Fatal("no error")
		}
		if strings.Contains(err.Error(), "deadbeef") || strings.Contains(err.Error(), "AKIASECRET") || strings.Contains(err.Error(), "X-Amz") {
			t.Errorf("the error says the link: %v", err)
		}
	}
}

// A download is cut at its deadline and at its size.
func TestDownloadHasADeadlineAndALimit(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer slow.Close()
	p := &Preparer{Dir: t.TempDir(), HTTP: http.DefaultClient, DownloadTimeout: 200 * time.Millisecond}
	start := time.Now()
	if err := p.download(context.Background(), slow.URL, filepath.Join(p.Dir, "a")); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("a stalled download: %v after %s", err, time.Since(start))
	}
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Transfer-Encoding", "chunked")
		for i := 0; i < 100; i++ {
			if _, err := w.Write(make([]byte, 1024)); err != nil {
				return
			}
		}
	}))
	defer big.Close()
	p = &Preparer{Dir: t.TempDir(), HTTP: http.DefaultClient, MaxDownload: 10 << 10}
	err := p.download(context.Background(), big.URL, filepath.Join(p.Dir, "b"))
	if err == nil || !strings.Contains(err.Error(), "limit") {
		t.Errorf("an endless body: %v", err)
	}
}

// The manifest of a suspended or paused data API comes without keys: its state is still told.
func TestStateIsToldWithoutKeys(t *testing.T) {
	f := newFixture(t)
	f.load()
	f.m.State, f.m.Suspended, f.m.Keys = "suspended", "creator_rights", nil
	f.s.Apply(f.m)
	a := f.get("/data/crm/customers?id=1", "main")
	f.want(a, 503, "api_suspended")
	if d, _ := a.json["detail"].(string); strings.Contains(d, "creator") {
		t.Errorf("the state says more than it is: %q", d)
	}
	f.want(f.get("/data/crm/customers?id=1", ""), 503, "api_suspended")
	f.m.State, f.m.Suspended = "paused", ""
	f.s.Apply(f.m)
	f.want(f.get("/data/crm/customers?id=1", "main"), 503, "api_paused")
}

// A page closes at its byte cap and gives the cursor of the rest, as at its row limit.
func TestPageClosesAtItsByteCap(t *testing.T) {
	old := maxPageBytes
	maxPageBytes = 300
	defer func() { maxPageBytes = old }()
	f := newFixture(t)
	f.load()
	ids, cursors := f.pages("_limit=70&_columns=id")
	if !slices.Equal(ids, expected(1000, func(row) bool { return true })) || len(cursors) <= 14 {
		t.Fatalf("%d rows, %d pages", len(ids), len(cursors))
	}
	// the same in CSV: more pages, every row once
	seen, pages := 0, 0
	path := "/data/crm/customers?_format=csv&_limit=70&_columns=id"
	for {
		a := f.get(path, "main")
		if a.status != 200 {
			t.Fatalf("csv: %d %s", a.status, a.body)
		}
		pages++
		seen += strings.Count(string(a.body), "\n") - 1 // the header
		next := a.header.Get("X-Next-Cursor")
		if next == "" {
			break
		}
		if len(a.body) > 600 {
			t.Errorf("csv page of %d bytes", len(a.body))
		}
		path = "/data/crm/customers?_format=csv&_cursor=" + url.QueryEscape(next)
	}
	if seen != 1000 || pages <= 14 {
		t.Errorf("csv: %d rows in %d pages", seen, pages)
	}
}
