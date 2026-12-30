package api

// The memory of the workers' pods, on Kubernetes with KUBERNETES__SCALING on. The panel saves it
// (gateway_settings, WorkerMemoryKey) and the orchestrator gives it to the running pods, within
// seconds and without a restart (internal/jobs/scaling, kube.SetMemory): the gateway, which
// answers the internet, has no right over the pods.

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/deps"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/language"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

// WorkerMemoryOut is the memory of the pods of a kind of worker, in bytes.
type WorkerMemoryOut struct {
	Value     *int64  `json:"value"` // set from the panel; null: the chart's
	Chart     *int64  `json:"chart"` // the chart's; null: it sets no limit
	Floor     int64   `json:"floor"`
	Ceiling   int64   `json:"ceiling"`
	Resizable bool    `json:"resizable"` // the cluster changes the memory of a running pod (Kubernetes 1.34)
	UpdatedAt *string `json:"updated_at"`
	UpdatedBy *string `json:"updated_by"`
}

// workerMemoryIn is the body of PUT /admin/workers/{kind}/memory.
type workerMemoryIn struct {
	MemoryBytes int64 `json:"memory_bytes"`
}

var workerMemoryBody = pyd.NewModel("WorkerMemoryIn", pyd.F("memory_bytes", pyd.Int().Ge(1).Strict()))

// workerGroupOut and workersOut are the Python answers with what this gateway adds, for the
// reference (openapi_workers.go): the answers themselves are built in workers.go.
type workerGroupOut struct {
	Kind        string           `json:"kind"`
	Queue       string           `json:"queue"`
	Queued      *int64           `json:"queued"`
	Concurrency map[string]any   `json:"concurrency"`
	Workers     []map[string]any `json:"workers"`
	Scaling     map[string]any   `json:"scaling"`
	Memory      *WorkerMemoryOut `json:"memory"` // of the pods, on Kubernetes with adminScaling; null elsewhere
}

type workersOut struct {
	Groups              []workerGroupOut `json:"groups"`
	WorkersKnown        bool             `json:"workers_known"`
	ConcurrencyEditable bool             `json:"concurrency_editable"`
	ScalingEditable     bool             `json:"scaling_editable"`
	PanelEnabled        bool             `json:"panel_enabled"`
	TickSeconds         float64          `json:"tick_seconds"`
	MachineMemory       *int64           `json:"machine_memory"` // the memory, in bytes, of the machine all the workers share; null: not said
}

func init() {
	register("workers_memory", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodPut, Pattern: "/admin/workers/{kind}/memory",
				Handler: withBody(deps.Superuser(d.Auth, d.DB, d.Log, "/admin/workers/{kind}/memory", setWorkerMemory(d, true)))},
			{Method: http.MethodDelete, Pattern: "/admin/workers/{kind}/memory",
				Handler: deps.Superuser(d.Auth, d.DB, d.Log, "/admin/workers/{kind}/memory", setWorkerMemory(d, false))},
		}
	})
}

func (m *WorkerMemoryOut) py() any {
	if m == nil {
		return nil
	}
	num := func(n *int64) any {
		if n == nil {
			return nil
		}
		return *n
	}
	text := func(s *string) any {
		if s == nil {
			return nil
		}
		return *s
	}
	return pyjson.Object{{Key: "value", Value: num(m.Value)}, {Key: "chart", Value: num(m.Chart)}, {Key: "floor", Value: m.Floor},
		{Key: "ceiling", Value: m.Ceiling}, {Key: "resizable", Value: m.Resizable}, {Key: "updated_at", Value: text(m.UpdatedAt)},
		{Key: "updated_by", Value: text(m.UpdatedBy)}}
}

// WorkerMemoryKey is the row of gateway_settings with the memory of a kind of worker.
func WorkerMemoryKey(kind string) string { return "workers." + kind + "_memory_bytes" }

// SavedMemory is a memory saved from the panel; Bytes 0: none is.
type SavedMemory struct {
	Bytes     int64
	UpdatedAt time.Time
	UpdatedBy *string
}

// SavedWorkerMemory is what the panel saved, by kind of worker.
func SavedWorkerMemory(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) (map[string]SavedMemory, error) {
	rows, err := q.Query(ctx, `SELECT key, value, updated_at, updated_by FROM gateway_settings WHERE key = ANY($1)`,
		[]string{WorkerMemoryKey("run"), WorkerMemoryKey("documents"), WorkerMemoryKey("preview")})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]SavedMemory{}
	for rows.Next() {
		var key, value string
		var m SavedMemory
		if err := rows.Scan(&key, &value, &m.UpdatedAt, &m.UpdatedBy); err != nil {
			return nil, err
		}
		if m.Bytes, err = strconv.ParseInt(value, 10, 64); err != nil {
			continue // not one of ours: the chart's applies
		}
		out[strings.TrimSuffix(strings.TrimPrefix(key, "workers."), "_memory_bytes")] = m
	}
	return out, rows.Err()
}

// workerMemory is what the panel shows; nil when the Deployment is not one of the chart's.
func workerMemory(ctx context.Context, d *Deps, kind string, deployment any, full bool) (*WorkerMemoryOut, error) {
	t, err := kube.TargetOf(d.Config.Jobs.Kube, kind)
	if err != nil {
		return nil, err
	}
	w, err := kube.TemplateOf(deployment)
	if err != nil {
		return nil, nil
	}
	saved, err := SavedWorkerMemory(ctx, d.DB)
	if err != nil {
		return nil, err
	}
	out := &WorkerMemoryOut{Floor: w.MemoryFloor(), Ceiling: t.MaxMemory}
	if w.Limit > 0 {
		out.Chart = &w.Limit
	}
	if m, ok := saved[kind]; ok {
		at := pyjson.Isoformat(m.UpdatedAt)
		out.Value, out.UpdatedAt = &m.Bytes, &at
		if by, ok := updatedBy(m.UpdatedBy, full).(string); ok {
			out.UpdatedBy = &by
		}
	}
	// a cluster that does not say its version now says it at the next reading
	out.Resizable, _ = kube.CanResize(ctx, kubeAPI())
	return out, nil
}

func machineMemory(d *Deps) any {
	if n := settings.MemoryBytes(d.Config.Jobs.Kube.MachineMemory); n > 0 && kube.FromEnv().Scaling {
		return n
	}
	return nil
}

// setWorkerMemory is PUT and DELETE /admin/workers/{kind}/memory.
func setWorkerMemory(d *Deps, put bool) deps.Handler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		ctx := r.Context()
		if p.TokenName != "" {
			server.Refuse(w, &auth.Refusal{Status: http.StatusForbidden, Detail: language.Pick(noWorkerFromToken, r.Header.Get("Accept-Language"))})
			return
		}
		var ps pyd.Params
		kindV := ps.Path("kind", r.PathValue("kind"), pyd.Literal("run", "documents", "preview"))
		var body *pyd.ModelValue
		if put {
			body = ps.Body(bodyOf(r), workerMemoryBody)
		}
		if resp := ps.Response(); resp != nil {
			resp.Write(w)
			return
		}
		if !kube.FromEnv().Scaling {
			detail(w, http.StatusConflict, "On this installation the workers' memory is not set from the panel: "+
				"it works on Kubernetes, with adminScaling.enabled in the Helm chart (KUBERNETES__SCALING=true)")
			return
		}
		kind := kindV.(string)
		var bytes int64
		if put {
			bytes = body.Get("memory_bytes").(int64) >> 20 << 20 // whole MiB
			if !memoryFits(ctx, d, w, kind, bytes) {
				return
			}
		}
		tx, err := d.DB.Begin(ctx)
		if err != nil {
			fail500(d, w, "workers: the lock", err)
			return
		}
		defer tx.Rollback(ctx)
		got, err := lockSettings(ctx, tx, scalingLock)
		if err != nil {
			fail500(d, w, "workers: the lock", err)
			return
		}
		if !got {
			detail(w, http.StatusConflict, scalingTaken)
			return
		}
		saved, err := SavedWorkerMemory(ctx, tx)
		if err == nil && put {
			_, err = tx.Exec(ctx, `INSERT INTO gateway_settings (key, value, updated_at, updated_by) VALUES ($1, $2, $3, $4)
				ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`,
				WorkerMemoryKey(kind), strconv.FormatInt(bytes, 10), nowNaive(), p.User.Email)
		} else if err == nil {
			_, err = tx.Exec(ctx, `DELETE FROM gateway_settings WHERE key = $1`, WorkerMemoryKey(kind))
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		if err != nil {
			fail500(d, w, "workers: the memory", err)
			return
		}
		before, had := saved[kind]
		if put || had {
			target, action, was := "workers", "workers.memory_reset", any(nil)
			if had {
				was = before.Bytes
			}
			change := pyjson.Object{{Key: "from", Value: was}}
			if put {
				action, change = "workers.memory_update", append(change, pyjson.KV{Key: "to", Value: bytes})
			}
			audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: action, TargetType: &target, TargetLabel: &kind, Detail: change})
		}
		workersState(d, w, r, p)
	}
}

// memoryFits says whether the pods can be given this memory; when not, it has answered.
func memoryFits(ctx context.Context, d *Deps, w http.ResponseWriter, kind string, bytes int64) bool {
	var template kube.WorkerTemplate
	t, err := kube.TargetOf(d.Config.Jobs.Kube, kind)
	can := false
	if err == nil {
		can, err = kube.CanResize(ctx, kubeAPI())
	}
	if err == nil && can {
		var deployment any
		if _, deployment, err = scalingAndDeployment(ctx, d, kind); err == nil {
			template, err = kube.TemplateOf(deployment)
		}
	}
	var ke *kube.Error
	switch {
	case errors.As(err, &ke):
		detail(w, http.StatusBadGateway, "Nothing was changed. "+ke.Message)
	case err != nil:
		fail500(d, w, "workers: the cluster", err)
	case !can:
		detail(w, http.StatusConflict, "This cluster cannot change the memory of a running pod: it takes Kubernetes 1.34 or later. Set it in the Helm chart")
	default:
		problem := kube.CheckMemory(t, template, bytes)
		if problem != nil {
			writePyStatus(w, http.StatusUnprocessableEntity, pyjson.Object{{Key: "detail", Value: pyjson.Object{{Key: "errors", Value: []any{problem}}}}})
		}
		return problem == nil
	}
	return false
}
