package api

// GET /metrics of the process that does the background work (docs/specs/monitoring.md, «What
// the orchestrator publishes»): the pods' memory and CPU, the queue and the runs, in the
// Prometheus text format, on a listener of its own (cmd/gateway/metrics.go). Everything is read
// when it is asked for.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube"
)

// metricsTimeout is the longest a read takes: under the 10 seconds a scraper waits by default.
var metricsTimeout = 8 * time.Second

// metric is one figure: its name, its labels (name, value, name, value…) and its value.
type metric struct {
	name   string
	labels []string
	value  float64
}

// metricHelp is every metric this process publishes, in the order it writes them.
var metricHelp = []struct{ name, help string }{
	{"tabularia_memory_bytes", "Memory of the pods, summed by component"},
	{"tabularia_cpu_cores", "CPU of the pods, in cores, summed by component"},
	{"tabularia_pods", "Pods by component and phase"},
	{"tabularia_pod_restarts", "Restarts of the containers of the pods there are now"},
	{"tabularia_capacity_memory_bytes", "Memory there is: the machine's, or the sum of the containers' limits"},
	{"tabularia_capacity_cpu_cores", "Cores there are: the machine's, or the sum of the containers' limits"},
	{"tabularia_jobs", "Jobs running and waiting"},
	{"tabularia_workers", "Workers online"},
	{"tabularia_runs_last_hour", "Runs finished in the last hour, by status"},
	{"tabularia_collector_up", "1 when the source answered at this read"},
}

var labelEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

// metricsText writes the figures in the Prometheus text format; all of them are gauges.
func metricsText(all []metric) []byte {
	byName := map[string][]string{}
	for _, m := range all {
		var line strings.Builder
		line.WriteString(m.name)
		if len(m.labels) > 0 {
			var labels []string
			for i := 0; i+1 < len(m.labels); i += 2 {
				labels = append(labels, m.labels[i]+`="`+labelEscapes.Replace(m.labels[i+1])+`"`)
			}
			line.WriteString("{" + strings.Join(labels, ",") + "}")
		}
		fmt.Fprintf(&line, " %s\n", strconv.FormatFloat(m.value, 'f', -1, 64))
		byName[m.name] = append(byName[m.name], line.String())
	}
	var out bytes.Buffer
	for _, h := range metricHelp {
		lines := byName[h.name]
		if len(lines) == 0 {
			continue
		}
		sort.Strings(lines)
		fmt.Fprintf(&out, "# HELP %s %s\n# TYPE %s gauge\n", h.name, h.help, h.name)
		for _, l := range lines {
			out.WriteString(l)
		}
	}
	return out.Bytes()
}

// metricsSource is one of the places the figures come from. It may give some figures and an
// error: they are published, and the source is said to be down.
type metricsSource struct {
	name string
	read func(context.Context, *Deps) ([]metric, error)
}

type metricsExporter struct {
	d       *Deps
	sources []metricsSource
	// own is what this process knows without asking anyone
	own func() []metric

	mu   sync.Mutex
	down map[string]bool // so that a source that stays down is logged once
}

// Metrics is the handler of GET /metrics.
func Metrics(d *Deps) http.Handler {
	e := &metricsExporter{d: d, down: map[string]bool{}, own: func() []metric { return nil },
		sources: []metricsSource{{"queue", queueMetrics}, {"runs", runsMetrics}}}
	if kube.FromEnv().OnKubernetes() {
		e.sources = append(e.sources, metricsSource{"kubernetes", kubeMetrics})
	} else {
		e.own = machineCapacity
	}
	return e
}

func (e *metricsExporter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), metricsTimeout)
	defer cancel()
	// a little less for the sources: one cut short still gives what it has
	reads, stop := context.WithTimeout(ctx, metricsTimeout*9/10)
	defer stop()
	type answer struct {
		source  int
		metrics []metric
		err     error
	}
	answers := make(chan answer, len(e.sources))
	for i, s := range e.sources {
		go func() {
			ms, err := s.read(reads, e.d)
			answers <- answer{i, ms, err}
		}()
	}
	errs := make([]error, len(e.sources))
	for i := range errs {
		errs[i] = errors.New("no answer in time")
	}
	all := e.own()
	for range e.sources {
		select {
		case a := <-answers:
			all, errs[a.source] = append(all, a.metrics...), a.err
			continue
		case <-ctx.Done():
		}
		break
	}
	if r.Context().Err() != nil {
		return // nobody is waiting any more: nothing to say of the sources
	}
	for i, s := range e.sources {
		up := 1.0
		if errs[i] != nil {
			up = 0
		}
		all = append(all, metric{"tabularia_collector_up", []string{"collector", s.name}, up})
		e.note(s.name, errs[i])
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write(metricsText(all))
}

// note logs a source when it goes down and when it is back.
func (e *metricsExporter) note(source string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if (err != nil) == e.down[source] {
		return
	}
	e.down[source] = err != nil
	if err != nil {
		e.d.Log.Warn("metrics: a source does not answer", "source", source, "err", err)
	} else {
		e.d.Log.Info("metrics: the source answers again", "source", source)
	}
}

// queueMetrics are the jobs and the workers, as the Queue page counts them (queue.go).
func queueMetrics(ctx context.Context, d *Deps) ([]metric, error) {
	res, raw, err := d.Engine.JSON(ctx, http.MethodGet, "/tasks/queue", nil)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 {
		return nil, fmt.Errorf("the engine answered %d", res.StatusCode)
	}
	var q struct {
		Running *float64           `json:"running_count"`
		Waiting *float64           `json:"waiting"`
		Workers *[]json.RawMessage `json:"workers"`
	}
	if err := json.Unmarshal(raw, &q); err != nil || q.Running == nil || q.Waiting == nil || q.Workers == nil {
		return nil, errors.New("the engine's answer is not the queue")
	}
	return []metric{
		{"tabularia_jobs", []string{"state", "running"}, *q.Running},
		{"tabularia_jobs", []string{"state", "waiting"}, *q.Waiting},
		{"tabularia_workers", nil, float64(len(*q.Workers))},
	}, nil
}

// runsMetrics are the runs finished in the last hour, the ones Administration → Performance
// counts. The two outcomes are there also at zero: an alert needs a series to look at.
func runsMetrics(ctx context.Context, d *Deps) ([]metric, error) {
	rows, err := d.DB.Query(ctx, `SELECT status, count(*) FROM runs WHERE kind <> 'compact' AND finished_at > $1 GROUP BY status`,
		time.Now().UTC().Add(-time.Hour))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int64{"SUCCESS": 0, "FAILURE": 0}
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		counts[status] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []metric
	for status, n := range counts {
		out = append(out, metric{"tabularia_runs_last_hour", []string{"status", status}, float64(n)})
	}
	return out, nil
}

// machineCapacity is the memory and the cores of the machine this process runs on: a container
// sees the machine's in /proc/meminfo, not its own limit.
func machineCapacity() []metric {
	source := []string{"source", "machine"}
	out := []metric{{"tabularia_capacity_cpu_cores", source, float64(runtime.NumCPU())}}
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return out
	}
	defer f.Close()
	for lines := bufio.NewScanner(f); lines.Scan(); {
		if fields := strings.Fields(lines.Text()); len(fields) >= 2 && fields[0] == "MemTotal:" {
			if kib, err := strconv.ParseFloat(fields[1], 64); err == nil {
				out = append(out, metric{"tabularia_capacity_memory_bytes", source, kib * 1024})
			}
			break
		}
	}
	return out
}

// ── Kubernetes ───────────────────────────────────────────────────────────────

// metricsPod is what is read of a pod.
type metricsPod struct {
	Metadata struct {
		Name   string
		Labels map[string]string
	}
	Spec struct {
		NodeName   string
		Containers []struct {
			Image     string
			Resources struct{ Limits map[string]any }
		}
	}
	Status struct {
		Phase             string
		ContainerStatuses []struct{ RestartCount float64 }
	}
}

// metricsUsage is what metrics-server measured of a pod.
type metricsUsage struct {
	Metadata   struct{ Name string }
	Containers []struct{ Usage map[string]any }
}

// kubeList reads a list of the Kubernetes API.
func kubeList[T any](ctx context.Context, path string) ([]T, error) {
	raw, err := kube.Call(ctx, kubeAPI(), http.MethodGet, path, nil, true)
	if err != nil {
		return nil, err
	}
	text, _ := raw.(string)
	var list struct{ Items []T }
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return nil, errors.New("the answer of Kubernetes is not a list")
	}
	return list.Items, nil
}

// memoryQuantity is memoryBytes as a number; false when it is not a quantity.
func memoryQuantity(q any) (float64, bool) {
	b, err := memoryBytes(q)
	if err != nil {
		return 0, false
	}
	return cvNumber(b)
}

// podComponent is a pod's `component`: never a name that changes at every pod, or the store
// would keep a series for each of them.
func podComponent(d *Deps, role string, p metricsPod) string {
	switch role {
	case "tabularia":
		labels := p.Metadata.Labels
		of := func(key, want string) bool { return want == "" || labels[key] == want }
		if c := labels["app.kubernetes.io/component"]; c != "" &&
			of("app.kubernetes.io/instance", d.Config.Jobs.Kube.Release) && of("app.kubernetes.io/name", d.Config.Jobs.Kube.AppName) {
			return c
		}
	case "extra":
	default:
		return "user-code"
	}
	if len(p.Spec.Containers) == 0 {
		return "unknown"
	}
	return imageName(p.Spec.Containers[0].Image)
}

// imageName is an image without registry, path, tag and digest.
func imageName(image string) string {
	image, _, _ = strings.Cut(image, "@")
	image = image[strings.LastIndex(image, "/")+1:]
	image, _, _ = strings.Cut(image, ":")
	if image == "" {
		return "unknown"
	}
	return image
}

// kubeMetrics are the pods of the Cluster page's namespaces and of MONITORING__EXTRA_NAMESPACES.
// A namespace that cannot be read is left out and is the error; the others are published.
func kubeMetrics(ctx context.Context, d *Deps) ([]metric, error) {
	spaces := clusterNamespaces(d)
	seen := map[string]bool{}
	for _, ns := range spaces {
		seen[ns.name] = true
	}
	for _, name := range d.Config.MonitoringExtraNamespaces {
		if !seen[name] {
			seen[name] = true
			spaces = append(spaces, clusterNamespace{name, "extra"})
		}
	}
	if len(spaces) == 0 {
		return nil, errors.New("the release's namespace is not known")
	}
	pods, usage := make([][]metricsPod, len(spaces)), make([][]metricsUsage, len(spaces))
	errs := make([]error, len(spaces))
	var wg sync.WaitGroup
	for i, ns := range spaces {
		path := "/namespaces/" + url.PathEscape(ns.name) + "/pods"
		wg.Go(func() {
			if pods[i], errs[i] = kubeList[metricsPod](ctx, "/api/v1"+path); errs[i] != nil {
				errs[i] = fmt.Errorf("the pods of %s: %w", ns.name, errs[i])
			}
		})
		// without metrics-server the pods are counted all the same, as on the Cluster page
		wg.Go(func() { usage[i], _ = kubeList[metricsUsage](ctx, "/apis/metrics.k8s.io/v1beta1"+path) })
	}
	wg.Wait()

	sums := map[string]map[[3]string]float64{} // metric → namespace, component, phase
	add := func(name, ns, component, phase string, v float64) {
		if sums[name] == nil {
			sums[name] = map[[3]string]float64{}
		}
		sums[name][[3]string{ns, component, phase}] += v
	}
	nodes := map[string]bool{}
	limitMemory, limitCPU, allMemory, allCPU := 0.0, 0.0, true, true
	for i, ns := range spaces {
		if errs[i] != nil {
			continue
		}
		used := make(map[string]metricsUsage, len(usage[i]))
		for _, u := range usage[i] {
			used[u.Metadata.Name] = u
		}
		for _, p := range pods[i] {
			component := podComponent(d, ns.role, p)
			phase := p.Status.Phase
			if phase == "" {
				phase = "Unknown"
			}
			add("tabularia_pods", ns.name, component, phase, 1)
			restarts := 0.0
			for _, c := range p.Status.ContainerStatuses {
				restarts += c.RestartCount
			}
			add("tabularia_pod_restarts", ns.name, component, "", restarts)
			if u, ok := used[p.Metadata.Name]; ok {
				memory, cpu := 0.0, 0.0
				for _, c := range u.Containers {
					b, _ := memoryQuantity(c.Usage["memory"])
					m, _ := cpuMillis(c.Usage["cpu"])
					memory, cpu = memory+b, cpu+m/1000
				}
				add("tabularia_memory_bytes", ns.name, component, "", memory)
				add("tabularia_cpu_cores", ns.name, component, "", cpu)
			}
			if phase == "Succeeded" || phase == "Failed" {
				continue // finished: it takes no room
			}
			if p.Spec.NodeName != "" {
				nodes[p.Spec.NodeName] = true
			}
			for _, c := range p.Spec.Containers {
				b, hasMemory := memoryQuantity(c.Resources.Limits["memory"])
				m, hasCPU := cpuMillis(c.Resources.Limits["cpu"])
				limitMemory, limitCPU = limitMemory+b, limitCPU+m/1000
				allMemory, allCPU = allMemory && hasMemory, allCPU && hasCPU
			}
		}
	}
	var out []metric
	for name, values := range sums {
		for k, v := range values {
			labels := []string{"namespace", k[0], "component", k[1]}
			if name == "tabularia_pods" {
				labels = append(labels, "phase", k[2])
			}
			out = append(out, metric{name, labels, v})
		}
	}
	err := errors.Join(errs...)
	if err != nil {
		return out, err // what there is cannot be told without all the pods
	}
	limits := []string{"source", "limits"}
	switch {
	case len(nodes) == 1: // this pod is one of them: its machine is the one
		out = append(out, machineCapacity()...)
	case len(nodes) > 1:
		if allMemory {
			out = append(out, metric{"tabularia_capacity_memory_bytes", limits, limitMemory})
		}
		if allCPU {
			out = append(out, metric{"tabularia_capacity_cpu_cores", limits, limitCPU})
		}
	}
	return out, nil
}
