package api

// GET /admin/monitoring (docs/specs/monitoring.md, «What the page asks»): how the installation
// is doing, now and over a period. Memory, processor, jobs, previews and storage come from the
// store (monitoring_store.go), the runs from the database, which has them all and exact.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/deps"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// MonitoringOut is GET /admin/monitoring's answer.
type MonitoringOut struct {
	Status  string            `json:"status"` // off, ok, unreachable
	Minutes int               `json:"minutes"`
	Now     time.Time         `json:"now"`
	Stats   *MonitoringStats  `json:"stats,omitempty"`
	Charts  *MonitoringCharts `json:"charts,omitempty"`
}

// MonitoringStats are the numbers on top of the page; null: not known.
type MonitoringStats struct {
	MemoryBytes         *float64 `json:"memory_bytes"`
	MemoryCapacityBytes *float64 `json:"memory_capacity_bytes"`
	CPUCores            *float64 `json:"cpu_cores"`
	CPUCapacityCores    *float64 `json:"cpu_capacity_cores"`
	Capacity            *string  `json:"capacity"` // machine, limits
	Running             *float64 `json:"running"`
	Waiting             *float64 `json:"waiting"`
	Runs                int64    `json:"runs"`
	Failed              int64    `json:"failed"`
}

// MonitoringCharts are the page's charts, all ending at the same moment.
type MonitoringCharts struct {
	Memory   MonitoringChart `json:"memory"`
	CPU      MonitoringChart `json:"cpu"`
	Jobs     MonitoringChart `json:"jobs"`
	Runs     MonitoringChart `json:"runs"`
	Previews MonitoringChart `json:"previews"`
	Storage  MonitoringChart `json:"storage"`
}

// MonitoringChart is one chart: its first moment and the distance between two, in milliseconds.
type MonitoringChart struct {
	Start  int64              `json:"start"`
	Step   int64              `json:"step"`
	Series []MonitoringSeries `json:"series"`
}

// MonitoringSeries has one value for each moment, null where nothing was measured.
type MonitoringSeries struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
}

var monitoringPeriods = []int{60, 1440, 10080, 43200}

const (
	monitoringPoints    = 121
	monitoringRunPoints = 31
	monitoringShared    = 10 * time.Second
)

func init() {
	register("monitoring", func(d *Deps) []server.Route {
		return []server.Route{{Method: http.MethodGet, Pattern: "/admin/monitoring",
			Handler: deps.Observer(d.Auth, d.DB, d.Log, "/admin/monitoring", monitoring(d))}}
	})
}

// monitoringCache is the last answer for a period, shared by every open page: the first one
// that asks reads it, the others that ask meanwhile wait for the same read.
type monitoringCache struct {
	mu sync.Mutex
	at time.Time
	v  *MonitoringOut
}

func monitoring(d *Deps) deps.Handler {
	caches := map[int]*monitoringCache{}
	for _, minutes := range monitoringPeriods {
		caches[minutes] = &monitoringCache{}
	}
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Principal) {
		minutes := monitoringPeriods[0]
		if q := r.URL.Query(); q.Has("minutes") {
			minutes, _ = strconv.Atoi(q.Get("minutes"))
		}
		c := caches[minutes]
		if c == nil {
			detail(w, http.StatusUnprocessableEntity, "minutes is one of 60, 1440, 10080 and 43200")
			return
		}
		if d.Config.MonitoringQueryURL == nil {
			server.JSON(w, http.StatusOK, MonitoringOut{Status: "off", Minutes: minutes, Now: time.Now().UTC().Truncate(time.Second)})
			return
		}
		v, err := c.read(r.Context(), d, minutes)
		if err != nil {
			fail(d, w, "monitoring", err)
			return
		}
		server.JSON(w, http.StatusOK, v)
	}
}

// read is the shared answer, made again once it is older than monitoringShared.
func (c *monitoringCache) read(ctx context.Context, d *Deps, minutes int) (*MonitoringOut, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.v != nil && time.Since(c.at) < monitoringShared {
		return c.v, nil
	}
	// not this request's own: the page that asked may be closed, the others still wait
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	v, err := readMonitoring(ctx, d, minutes)
	if err != nil {
		return nil, err
	}
	c.v, c.at = v, time.Now()
	return v, nil
}

// readMonitoring reads the page's content for a period.
func readMonitoring(ctx context.Context, d *Deps, minutes int) (*MonitoringOut, error) {
	now := time.Now().UTC()
	period := time.Duration(minutes) * time.Minute
	// the charts end on a half minute: two reads close together draw the same moments
	start := now.Truncate(30 * time.Second).Add(-period)
	g := grid{start, period / (monitoringPoints - 1), monitoringPoints}
	runsGrid := grid{start, period / (monitoringRunPoints - 1), monitoringRunPoints}

	var measured *measures
	var storeErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		measured, storeErr = readMeasures(ctx, d, g)
	}()
	runs, failed, durations, err := monitoringRuns(ctx, d.DB, now.Add(-period), runsGrid)
	<-done
	if err != nil {
		return nil, err
	}
	status := "ok"
	if storeErr != nil {
		d.Log.Warn("monitoring: the store does not answer", "err", storeErr)
		status, measured = "unreachable", &measures{}
	}
	chart := func(g grid, series []MonitoringSeries) MonitoringChart {
		if series == nil {
			series = []MonitoringSeries{}
		}
		return MonitoringChart{Start: g.start.UnixMilli(), Step: g.step.Milliseconds(), Series: series}
	}
	stats := measured.stats
	stats.Runs, stats.Failed = runs, failed
	return &MonitoringOut{Status: status, Minutes: minutes, Now: now.Truncate(time.Second), Stats: &stats, Charts: &MonitoringCharts{
		Memory: chart(g, measured.memory), CPU: chart(g, measured.cpu), Jobs: chart(g, measured.jobs),
		Runs: chart(runsGrid, durations), Previews: chart(g, measured.previews), Storage: chart(g, measured.storage),
	}}, nil
}

// ── the runs ─────────────────────────────────────────────────────────────────

// monitoringRuns counts the runs finished since a moment, and gives the median and the 95th
// percentile of their duration: at each point, the runs finished since the one before. The runs
// and the duration are those of Administration → Performance (performance.go).
func monitoringRuns(ctx context.Context, q homeQuerier, since time.Time, g grid) (runs, failed int64, durations []MonitoringSeries, err error) {
	if err := q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status = 'FAILURE') FROM runs
		WHERE kind <> 'compact' AND finished_at > $1`, since).Scan(&runs, &failed); err != nil {
		return 0, 0, nil, err
	}
	rows, err := q.Query(ctx, `SELECT point, percentile_cont(0.5) WITHIN GROUP (ORDER BY seconds), percentile_cont(0.95) WITHIN GROUP (ORDER BY seconds)
		FROM (SELECT ceil(extract(epoch FROM finished_at - $1::timestamp) / $2::float8)::int AS point,
				extract(epoch FROM finished_at - coalesce(engine_started_at, started_at))::float8 AS seconds
			FROM runs WHERE kind <> 'compact' AND status = 'SUCCESS' AND started_at IS NOT NULL
				AND finished_at > $3 AND finished_at <= $4) r
		GROUP BY point`, g.start, g.step.Seconds(), g.start.Add(-g.step), g.end())
	if err != nil {
		return 0, 0, nil, err
	}
	defer rows.Close()
	median, p95 := make([]*float64, g.points), make([]*float64, g.points)
	found := false
	for rows.Next() {
		var point int
		var m, p float64
		if err := rows.Scan(&point, &m, &p); err != nil {
			return 0, 0, nil, err
		}
		if point >= 0 && point < g.points {
			median[point], p95[point], found = &m, &p, true
		}
	}
	if found {
		durations = []MonitoringSeries{{"median", median}, {"p95", p95}}
	}
	return runs, failed, durations, rows.Err()
}

// ── what the store has ───────────────────────────────────────────────────────

// measures is what comes from the store: the runs of the stats are not filled in.
type measures struct {
	stats                                MonitoringStats
	memory, cpu, jobs, previews, storage []MonitoringSeries
}

// monitoringGroups are the memory chart's series, in its order, and what belongs to each by the
// name of its component (or image, or container); what is in none is «other».
var monitoringGroups = []struct {
	name string
	is   *regexp.Regexp
}{
	{"runs", regexp.MustCompile(`^(worker|user-code)$`)},
	{"previews", regexp.MustCompile(`^preview-worker$`)},
	{"clickhouse", regexp.MustCompile(`clickhouse`)},
	{"data", regexp.MustCompile(`postgres|pgvector|timescale|valkey|redis|minio|seaweedfs|garage|rustfs`)},
	{"other", regexp.MustCompile(``)},
}

func monitoringGroup(component string) string {
	for _, g := range monitoringGroups {
		if g.is.MatchString(component) {
			return g.name
		}
	}
	return "other"
}

// composeRole is a container Docker Compose names after its project: <project>-worker-1.
var composeRole = regexp.MustCompile(`^(.+?)-(worker|preview-worker|documents-worker|maintenance-worker|chart-renderer)-[0-9]+$`)

// composeContainers is the same pattern for the store, with the containers that have a name of
// their own in infrastructure/docker-compose.yml.
const composeContainers = `name=~"dataprep-.+|.+-(worker|preview-worker|documents-worker|maintenance-worker|chart-renderer)-[0-9]+"`

// composeComponents gives cAdvisor's series the component of their container, and leaves out
// the containers of other projects: any project may have a «worker», only Tabularia's has the
// other roles too.
func composeComponents(in []storeSeries) []storeSeries {
	ours := map[string]bool{"dataprep": true}
	for _, s := range in {
		if m := composeRole.FindStringSubmatch(s.labels["name"]); m != nil && m[2] != "worker" {
			ours[m[1]] = true
		}
	}
	var out []storeSeries
	for _, s := range in {
		name := s.labels["name"]
		component, named := strings.CutPrefix(name, "dataprep-")
		if m := composeRole.FindStringSubmatch(name); m != nil {
			component, named = m[2], ours[m[1]]
		}
		if named {
			out = append(out, storeSeries{map[string]string{"component": component}, s.points})
		}
	}
	return out
}

// readMeasures asks the store for the charts and for the figures of now.
func readMeasures(ctx context.Context, d *Deps, g grid) (*measures, error) {
	store := d.Config.MonitoringQueryURL
	// over long periods a point stands for what happened since the one before, not for its moment
	window := fmt.Sprintf("[%ds]", int(max(g.step, 90*time.Second).Seconds()))
	previewWindow := fmt.Sprintf("[%ds]", int(max(g.step, 5*time.Minute).Seconds()))
	// several orchestrators report the same figures: the largest, then the components' sum. A
	// Prometheus that puts the target's own namespace on what it collects calls ours exported_namespace.
	byComponent := func(expr string) string {
		return "sum by (component) (max by (namespace, exported_namespace, component) (" + expr + "))"
	}
	got, err := askStore(ctx, store, g, []storeQuery{
		{expr: byComponent("avg_over_time(tabularia_memory_bytes" + window + ")")},
		{expr: byComponent("avg_over_time(tabularia_cpu_cores" + window + ")")},
		{expr: byComponent("tabularia_memory_bytes"), now: true},
		{expr: byComponent("tabularia_cpu_cores"), now: true},
		{expr: "max by (state) (max_over_time(tabularia_jobs" + window + "))"},
		{expr: "max by (state) (tabularia_jobs)", now: true},
		{expr: "max by (source) (tabularia_capacity_memory_bytes)", now: true},
		{expr: "max by (source) (tabularia_capacity_cpu_cores)", now: true},
		{expr: `histogram_quantile(0.95, max by (le, engine) (increase(dataprep_preview_duration_ms_bucket{outcome="ok"}` + previewWindow + `))) / 1000`},
		{expr: "max by (prefix) (dataprep_storage_bytes)"},
	})
	if err != nil {
		return nil, err
	}
	memory, cpu, memoryNow, cpuNow := got[0], got[1], got[2], got[3]
	if len(memory) == 0 && len(memoryNow) == 0 {
		// Docker Compose: no Kubernetes to ask, and cAdvisor measures the containers
		rate := func(w string) string {
			return "max by (name) (sum by (name, id) (rate(container_cpu_usage_seconds_total{" + composeContainers + "}" + w + ")))"
		}
		c, err := askStore(ctx, store, g, []storeQuery{
			{expr: "max by (name) (avg_over_time(container_memory_working_set_bytes{" + composeContainers + "}" + window + "))"},
			{expr: rate(window)},
			{expr: "max by (name) (container_memory_working_set_bytes{" + composeContainers + "})", now: true},
			{expr: rate("[90s]"), now: true},
		})
		if err != nil {
			return nil, err
		}
		memory, cpu, memoryNow, cpuNow = composeComponents(c[0]), composeComponents(c[1]), composeComponents(c[2]), composeComponents(c[3])
	}

	out := &measures{stats: MonitoringStats{MemoryBytes: total(memoryNow), CPUCores: total(cpuNow)}}
	for _, source := range []string{"machine", "limits"} {
		bytes, cores := labelled(got[6], "source", source), labelled(got[7], "source", source)
		if len(bytes)+len(cores) > 0 {
			out.stats.MemoryCapacityBytes, out.stats.CPUCapacityCores, out.stats.Capacity = total(bytes), total(cores), &source
			break
		}
	}
	out.stats.Running, out.stats.Waiting = total(labelled(got[5], "state", "running")), total(labelled(got[5], "state", "waiting"))

	groups := map[string][]storeSeries{}
	for _, s := range memory {
		group := monitoringGroup(s.labels["component"])
		groups[group] = append(groups[group], s)
	}
	for _, group := range monitoringGroups {
		out.memory = g.add(out.memory, group.name, groups[group.name])
	}
	out.cpu = g.add(nil, "cpu", cpu)
	for _, state := range []string{"running", "waiting"} {
		out.jobs = g.add(out.jobs, state, labelled(got[4], "state", state))
	}
	previews := got[8]
	sort.Slice(previews, func(i, j int) bool { return previews[i].labels["engine"] < previews[j].labels["engine"] })
	for _, s := range previews {
		out.previews = g.add(out.previews, s.labels["engine"], []storeSeries{s})
	}
	for _, prefix := range []string{"datasets", "cache", "raw", "out"} {
		out.storage = g.add(out.storage, prefix, labelled(got[9], "prefix", prefix))
	}
	return out, nil
}

// labelled is the series with this value of the label.
func labelled(in []storeSeries, label, value string) []storeSeries {
	return slices.DeleteFunc(slices.Clone(in), func(s storeSeries) bool { return s.labels[label] != value })
}

// total is the sum of the figures of now, nil when there is none.
func total(in []storeSeries) *float64 {
	var out *float64
	for _, s := range in {
		for _, p := range s.points {
			if math.IsNaN(p.value) || math.IsInf(p.value, 0) {
				continue
			}
			if out == nil {
				out = new(float64)
			}
			*out += p.value
		}
	}
	return out
}

// sum adds the series up point by point: null where none of them has a value.
func (g grid) sum(in []storeSeries) []*float64 {
	out := make([]*float64, g.points)
	for _, s := range in {
		for i, v := range g.values(s.points) {
			if v == nil {
				continue
			}
			if out[i] == nil {
				out[i] = new(float64)
			}
			*out[i] += *v
		}
	}
	return out
}

// add appends the sum of the series under a name, unless nothing was ever measured.
func (g grid) add(to []MonitoringSeries, name string, in []storeSeries) []MonitoringSeries {
	values := g.sum(in)
	if !slices.ContainsFunc(values, func(v *float64) bool { return v != nil }) {
		return to
	}
	return append(to, MonitoringSeries{name, values})
}
