package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestTheGrid(t *testing.T) {
	g := grid{time.Unix(1000, 0), 30 * time.Second, 4}
	if g.end().Unix() != 1090 {
		t.Errorf("end %v", g.end())
	}
	// a point a little off its moment is that moment's; before, after and not a number: nothing
	got := g.values([]storePoint{{970, 9}, {1001, 1}, {1029, 2}, {1060, math.NaN()}, {1120, 9}})
	if len(got) != 4 || *got[0] != 1 || *got[1] != 2 || got[2] != nil || got[3] != nil {
		t.Errorf("%v", got)
	}
	sum := g.sum([]storeSeries{{nil, []storePoint{{1000, 1}, {1030, 2}}}, {nil, []storePoint{{1030, 3}}}})
	if *sum[0] != 1 || *sum[1] != 5 || sum[2] != nil {
		t.Errorf("%v", sum)
	}
	if s := g.add(nil, "x", []storeSeries{{nil, []storePoint{{1000, math.NaN()}}}}); s != nil {
		t.Errorf("never measured: %v", s)
	}
}

func TestMonitoringGroups(t *testing.T) {
	for component, want := range map[string]string{"worker": "runs", "user-code": "runs", "preview-worker": "previews", "documents-worker": "other",
		"maintenance-worker": "other", "clickhouse-server": "clickhouse", "clickhouse-keeper": "clickhouse", "postgres": "data", "postgresql": "data",
		"valkey": "data", "redis": "data", "minio": "data", "gateway": "other", "engine": "other", "metrics-store": "other", "": "other"} {
		if got := monitoringGroup(component); got != want {
			t.Errorf("%q: %q, want %q", component, got, want)
		}
	}
}

func TestComposeContainers(t *testing.T) {
	var in []storeSeries
	for _, n := range []string{"dataprep-postgres", "infra-worker-1", "infra-worker-2", "infra-preview-worker-1", "dataprep-worker-3",
		"shop-worker-1", "sampledb-postgres", "my-app-documents-worker-1", "my-app-worker-1"} {
		in = append(in, storeSeries{labels: map[string]string{"name": n}})
	}
	var got []string
	for _, s := range composeComponents(in) {
		got = append(got, s.labels["component"])
	}
	// not the worker of another project, nor the sample databases
	if strings.Join(got, " ") != "postgres worker worker preview-worker worker documents-worker worker" {
		t.Errorf("%v", got)
	}
}

// fakeStore answers like a Prometheus under a path of its own, for whoever has the password.
type fakeStore struct {
	mu      sync.Mutex
	asked   []url.Values
	reads   atomic.Int64
	compose bool
	answer  func(w http.ResponseWriter, r *http.Request) bool // true: answered
}

func (s *fakeStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user, password, _ := r.BasicAuth()
	if user != "ann" || password != "s3cret" || !strings.HasPrefix(r.URL.Path, "/select/0/api/v1/query") {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	s.mu.Lock()
	s.asked = append(s.asked, q)
	s.mu.Unlock()
	if s.answer != nil && s.answer(w, r) {
		return
	}
	expr, ranged := q.Get("query"), strings.HasSuffix(r.URL.Path, "_range")
	type result struct {
		Metric map[string]string `json:"metric"`
		Value  any               `json:"value,omitempty"`
		Values any               `json:"values,omitempty"`
	}
	out := []result{}
	// one series: its value now, or at the first and the last moment
	give := func(value string, labels ...string) {
		m := map[string]string{}
		for i := 0; i < len(labels); i += 2 {
			m[labels[i]] = labels[i+1]
		}
		if !ranged {
			out = append(out, result{Metric: m, Value: []any{1.5, value}})
			return
		}
		var start, end float64
		_, _ = fmt.Sscan(q.Get("start"), &start)
		_, _ = fmt.Sscan(q.Get("end"), &end)
		out = append(out, result{Metric: m, Values: []any{[]any{start, value}, []any{end, value}}})
	}
	switch {
	case strings.Contains(expr, "tabularia_memory_bytes"):
		s.reads.Add(1)
		if !s.compose {
			for c, v := range map[string]string{"worker": "10", "user-code": "5", "postgresql": "3", "gateway": "2", "minio": "1"} {
				give(v, "component", c)
			}
		}
	case strings.Contains(expr, "tabularia_cpu_cores"):
		if !s.compose {
			give("1.25", "component", "worker")
			give("0.25", "component", "gateway")
		}
	case strings.Contains(expr, "container_"):
		give("100", "name", "infra-worker-1")
		give("200", "name", "infra-worker-2")
		give("7", "name", "infra-preview-worker-1")
		give("9000", "name", "shop-worker-1")
	case strings.Contains(expr, "tabularia_jobs"):
		give("2", "state", "running")
		give("0", "state", "waiting")
	case strings.Contains(expr, "tabularia_capacity_memory"):
		give("16", "source", "machine")
	case strings.Contains(expr, "tabularia_capacity_cpu"):
		give("8", "source", "machine")
	case strings.Contains(expr, "histogram_quantile"):
		give("0.5", "engine", "duckdb")
		give("1.5", "engine", "clickhouse")
		give("NaN", "engine", "polars")
	case strings.Contains(expr, "dataprep_storage_bytes"):
		give("4", "prefix", "raw")
		give("6", "prefix", "datasets")
	}
	kind := "vector"
	if ranged {
		kind = "matrix"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": kind, "result": out}})
}

type monitoringWorld struct {
	*trashWorld
	store *fakeStore
	srv   *httptest.Server
	log   *bytes.Buffer
}

func newMonitoringWorld(t *testing.T) *monitoringWorld {
	w := &monitoringWorld{trashWorld: newTrashWorld(t), store: &fakeStore{}, log: &bytes.Buffer{}}
	w.srv = httptest.NewServer(w.store)
	t.Cleanup(w.srv.Close)
	u, _ := url.Parse(w.srv.URL + "/select/0/")
	u.User = url.UserPassword("ann", "s3cret")
	w.d.Config.MonitoringQueryURL = u
	w.fresh()
	w.d.Log = slog.New(slog.NewTextHandler(w.log, nil))
	return w
}

// fresh forgets the shared answers, as ten seconds do.
func (w *monitoringWorld) fresh() {
	w.mux = http.NewServeMux()
	for _, r := range Routes(w.d) {
		if r.Pattern == "/admin/monitoring" {
			w.mux.Handle(r.Method+" "+r.Pattern, r.Handler)
		}
	}
}

func (w *monitoringWorld) read(query string) MonitoringOut {
	w.t.Helper()
	rec := w.call(w.admin, http.MethodGet, "/admin/monitoring"+query, nil)
	if rec.Code != http.StatusOK {
		w.t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), `"series":null`) {
		w.t.Errorf("a chart without a list of series: %s", rec.Body)
	}
	var out MonitoringOut
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		w.t.Fatal(err)
	}
	return out
}

// drawn is a chart in a line: each series, its first and its last value.
func drawn(c MonitoringChart) string {
	var out []string
	text := func(v *float64) string {
		if v == nil {
			return "null"
		}
		return fmt.Sprint(*v)
	}
	for _, s := range c.Series {
		out = append(out, s.Name+" "+text(s.Values[0])+".."+text(s.Values[len(s.Values)-1]))
	}
	return strings.Join(out, ", ")
}

func TestMonitoring(t *testing.T) {
	w := newMonitoringWorld(t)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(-d).Format("2006-01-02T15:04:05.000000") }
	run := func(kind, status string, started, engine, finished time.Duration) {
		r := row{"kind": kind, "status": status, "started_at": at(started), "finished_at": at(finished)}
		if engine != 0 {
			r["engine_started_at"] = at(engine)
		}
		w.mk("runs", r)
	}
	// within one point of the chart (its two minutes end thirty minutes ago), 10, 20 and 60 seconds long
	mid := now.Sub(now.Truncate(30*time.Second).Add(-30*time.Minute)) + 10*time.Second
	run("flow", "SUCCESS", mid+90*time.Second, mid+10*time.Second, mid) // the wait does not count
	run("ingest", "SUCCESS", mid+20*time.Second, 0, mid)
	run("flow", "SUCCESS", mid+time.Minute, 0, mid)
	run("compact", "SUCCESS", mid+time.Hour, 0, mid)
	run("flow", "FAILURE", mid+time.Hour, 0, mid)
	run("flow", "SUCCESS", 5*time.Hour, 0, 4*time.Hour) // out of the hour

	out := w.read("")
	if out.Status != "ok" || out.Minutes != 60 || time.Since(out.Now) > time.Minute {
		t.Errorf("%+v", out)
	}
	s := out.Stats
	if *s.MemoryBytes != 21 || *s.CPUCores != 1.5 || *s.MemoryCapacityBytes != 16 || *s.CPUCapacityCores != 8 || *s.Capacity != "machine" ||
		*s.Running != 2 || *s.Waiting != 0 || s.Runs != 4 || s.Failed != 1 {
		t.Errorf("stats %+v", s)
	}
	c := out.Charts
	for _, x := range []struct {
		name  string
		chart MonitoringChart
		want  string
	}{
		{"memory", c.Memory, "runs 15..15, data 4..4, other 2..2"}, {"cpu", c.CPU, "cpu 1.5..1.5"},
		{"jobs", c.Jobs, "running 2..2, waiting 0..0"}, {"previews", c.Previews, "clickhouse 1.5..1.5, duckdb 0.5..0.5"},
		{"storage", c.Storage, "datasets 6..6, raw 4..4"}, {"runs", c.Runs, "median null..null, p95 null..null"},
	} {
		if got := drawn(x.chart); got != x.want {
			t.Errorf("%s: %q, want %q", x.name, got, x.want)
		}
		points, step := int64(121), int64(30_000)
		if x.name == "runs" {
			points, step = 31, 120_000
		}
		if x.chart.Step != step || x.chart.Start != c.Memory.Start || x.chart.Start+step*(points-1) != c.Memory.Start+3_600_000 {
			t.Errorf("%s: starts at %d, a point every %d", x.name, x.chart.Start, x.chart.Step)
		}
		for _, series := range x.chart.Series {
			if int64(len(series.Values)) != points {
				t.Errorf("%s: %d points", x.name, len(series.Values))
			}
		}
	}
	median, p95 := c.Runs.Series[0].Values[15], c.Runs.Series[1].Values[15]
	if median == nil || math.Abs(*median-20) > 0.01 || p95 == nil || math.Abs(*p95-56) > 0.01 {
		t.Errorf("the runs of the middle of the hour: %v %v", c.Runs.Series[0].Values, c.Runs.Series[1].Values)
	}
	for _, q := range w.store.asked {
		if !strings.Contains(q.Get("query"), "max by") {
			t.Errorf("two replicas would count twice: %s", q.Get("query"))
		}
	}

	// the other periods: as many points, further apart
	for _, minutes := range []int64{1440, 10080, 43200} {
		out := w.read(fmt.Sprintf("?minutes=%d", minutes))
		if int64(out.Minutes) != minutes || out.Charts.CPU.Step != minutes*500 || len(out.Charts.CPU.Series[0].Values) != 121 || out.Stats.Runs != 5 {
			t.Errorf("%d: %+v %+v", minutes, out.Stats, out.Charts.CPU.Step)
		}
	}
}

func TestMonitoringOnCompose(t *testing.T) {
	w := newMonitoringWorld(t)
	w.store.compose = true
	out := w.read("?minutes=60")
	if got := drawn(out.Charts.Memory); got != "runs 300..300, previews 7..7" || *out.Stats.MemoryBytes != 307 || *out.Stats.CPUCores != 307 {
		t.Errorf("%q %+v", got, out.Stats)
	}
}

func TestMonitoringWhoAndWhat(t *testing.T) {
	w := newMonitoringWorld(t)
	if rec := w.call(w.editor, http.MethodGet, "/admin/monitoring?minutes=7", nil); rec.Code != http.StatusForbidden {
		t.Errorf("an editor: %d", rec.Code)
	}
	for _, bad := range []string{"0", "61", "x", "", "-60", "60.0"} {
		if rec := w.call(w.admin, http.MethodGet, "/admin/monitoring?minutes="+bad, nil); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("minutes=%s: %d", bad, rec.Code)
		}
	}
	observer := w.user("observer", false)
	w.exec(`UPDATE users SET is_observer = true WHERE id = $1`, observer.ID)
	if rec := w.call(observer, http.MethodGet, "/admin/monitoring", nil); rec.Code != http.StatusOK {
		t.Errorf("an observer: %d %s", rec.Code, rec.Body)
	}
	// nothing set: nothing else is said
	w.d.Config.MonitoringQueryURL = nil
	w.fresh()
	rec := w.call(w.admin, http.MethodGet, "/admin/monitoring?minutes=1440", nil)
	var keys map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &keys)
	if rec.Code != 200 || keys["status"] != "off" || keys["minutes"] != 1440.0 || len(keys) != 3 {
		t.Errorf("off: %d %s", rec.Code, rec.Body)
	}
}

func TestMonitoringWithoutTheStore(t *testing.T) {
	w := newMonitoringWorld(t)
	w.mk("runs", row{"kind": "flow", "status": "SUCCESS", "started_at": time.Now().UTC().Add(-2 * time.Minute).Format("2006-01-02T15:04:05"),
		"finished_at": time.Now().UTC().Add(-time.Minute).Format("2006-01-02T15:04:05")})
	body := func(text string) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, _ *http.Request) bool { _, _ = w.Write([]byte(text)); return true }
	}
	check := func(name, status string) {
		t.Helper()
		w.fresh()
		out := w.read("")
		s, c := out.Stats, out.Charts
		if out.Status != status || s.MemoryBytes != nil || s.CPUCores != nil || s.Capacity != nil || s.Running != nil || s.Runs != 1 ||
			len(c.Memory.Series)+len(c.CPU.Series)+len(c.Jobs.Series)+len(c.Previews.Series)+len(c.Storage.Series) != 0 || len(c.Runs.Series) != 2 {
			t.Errorf("%s: %s %+v", name, out.Status, s)
		}
	}
	for name, answer := range map[string]func(http.ResponseWriter, *http.Request) bool{
		"not JSON": body("<html>"), "another JSON": body(`{}`), "a point of three": body(`{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1,"2",3]]}]}}`),
		"refused": body(`{"status":"error","error":"x"}`), "too large": body(`"` + strings.Repeat("x", storeMaxBytes) + `"`),
		"one query fails": func(rw http.ResponseWriter, r *http.Request) bool {
			if strings.Contains(r.URL.RawQuery, "tabularia_jobs") {
				rw.WriteHeader(http.StatusServiceUnavailable)
				return true
			}
			return false
		},
		"elsewhere": func(rw http.ResponseWriter, r *http.Request) bool { http.Redirect(rw, r, "/x", 302); return true },
	} {
		w.store.answer = answer
		check(name, "unreachable")
	}
	// just turned on: it answers, and has nothing yet
	w.store.answer = func(rw http.ResponseWriter, r *http.Request) bool {
		kind := "vector"
		if strings.HasSuffix(r.URL.Path, "_range") {
			kind = "matrix"
		}
		return body(`{"status":"success","data":{"resultType":"`+kind+`","result":[]}}`)(rw, r)
	}
	check("nothing yet", "ok")

	w.srv.Close()
	check("closed", "unreachable")
	host := strings.TrimPrefix(w.srv.URL, "http://")
	if !strings.Contains(w.log.String(), "the store does not answer") {
		t.Errorf("nothing in the log: %s", w.log)
	}
	for _, secret := range []string{"s3cret", host, "select/0"} {
		if strings.Contains(w.log.String(), secret) {
			t.Errorf("%q is in the log: %s", secret, w.log)
		}
	}
}

func TestMonitoringIsReadOnceForEveryone(t *testing.T) {
	w := newMonitoringWorld(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { w.call(w.admin, http.MethodGet, "/admin/monitoring", nil) })
	}
	wg.Wait()
	// the memory is asked twice in one read: over the period, and now
	if n := w.store.reads.Load(); n != 2 {
		t.Errorf("%d queries for eight pages", n)
	}
	w.read("?minutes=1440")
	if n := w.store.reads.Load(); n != 4 {
		t.Errorf("another period is another answer: %d", n)
	}
}
