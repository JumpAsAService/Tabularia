// Package scaling is services/kube_scaling.py reapply_loop: on Kubernetes, the workers'
// autoscaling bounds set from Admin → Workers (the table worker_scaling) put back where the
// cluster has others (a helm upgrade, a hand edit); without an autoscaler the number of pods,
// the panel's or the chart's; and the memory of each pod (gateway_settings, the keys of
// api.WorkerMemoryKey), as new pods are born with the chart's. It returns at once where
// KUBERNETES__SCALING is off.
//
// One process at a time: the transaction's advisory lock 7402119, asked once (whoever is
// saving the bounds holds it and applies them), as the Python loop asks it.
package scaling

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/api"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptcfg"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/settings"
)

const (
	reapplyEvery = 20 * time.Second // a new pod has the chart's memory until then
	lockKey      = 7_402_119        // LOCK
)

func init() {
	api.RegisterJob("scaling_loop", func(d *api.Deps) jobs.Job {
		s := &scaling{db: d.DB, log: d.Log, panel: d.Panel, cfg: d.Config.Jobs.Kube, enabled: kube.FromEnv().Scaling,
			api: scriptcfg.Load(config.FromOS()).Kubernetes}
		return jobs.Job{Order: 8, Loop: s.loop, Ticks: map[string]jobs.Tick{
			// the loop's guard, then one_round: how many bounds it put back
			"scaling": func(ctx context.Context) (any, error) {
				if !s.enabled {
					return nil, nil
				}
				return s.oneRound(ctx)
			},
		}}
	})
}

type scaling struct {
	db      *pgxpool.Pool
	log     *slog.Logger
	panel   *settings.Panel
	cfg     config.KubeJobsConfig
	enabled bool // KUBERNETES__SCALING
	api     scriptcfg.Kubernetes
}

func (s *scaling) kubeAPI() scriptcfg.Kubernetes {
	k := s.api
	k.TimeoutSeconds = s.panel.KubernetesTimeout()
	return k
}

// oneRound is one_round: the bounds put back where the cluster has others; how many.
// Skipped when someone is saving them (they apply them).
func (s *scaling) oneRound(ctx context.Context) (int64, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var got bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, int64(lockKey)).Scan(&got); err != nil {
		return 0, err
	}
	if !got {
		return 0, nil
	}
	type row struct {
		kind   string
		lo, hi int64
	}
	rows, err := tx.Query(ctx, `SELECT kind, min_replicas, max_replicas FROM worker_scaling`)
	if err != nil {
		return 0, err
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.kind, &r.lo, &r.hi); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	memory, err := api.SavedWorkerMemory(ctx, tx)
	if err != nil {
		return 0, err
	}
	var fixed int64
	var failed []error // a kind that cannot be put back does not keep the others waiting
	k := s.kubeAPI()
	for _, kind := range []string{"run", "documents", "preview"} {
		t, err := kube.TargetOf(s.cfg, kind)
		if err != nil {
			return 0, err
		}
		if t.Deployment == "" {
			continue
		}
		lo, hi, saved := int64(0), int64(0), false
		for _, r := range list {
			if r.kind == kind {
				// a ceiling lowered in the environment since: it wins
				hi, saved = min(r.hi, t.Ceiling), true
				lo = min(r.lo, hi)
			}
		}
		var did bool
		switch {
		case t.Fixed():
			if !saved {
				hi = t.Replicas
			}
			if hi > 0 {
				did, err = kube.SetReplicas(ctx, k, s.cfg, t, hi)
			}
		case saved:
			did, err = s.bounds(ctx, k, t, lo, hi)
		}
		if err != nil {
			failed = append(failed, err)
		} else if did {
			fixed++
			s.log.Info(fmt.Sprintf("workers: the %s workers had another number of pods, put back to %d–%d", kind, lo, hi))
		}
		n, err := kube.SetMemory(ctx, k, s.cfg, t, memory[kind].Bytes)
		if err != nil {
			failed = append(failed, err)
		}
		if n > 0 {
			fixed += int64(n)
			s.log.Info("workers: memory given to the running pods", "kind", kind, "pods", n)
		}
	}
	if err := errors.Join(failed...); err != nil {
		return fixed, err
	}
	return fixed, tx.Commit(ctx) // releases the lock
}

// bounds puts an autoscaler's bounds back where it has others; whether it did.
func (s *scaling) bounds(ctx context.Context, k scriptcfg.Kubernetes, t kube.ScalingTarget, lo, hi int64) (bool, error) {
	_, path, err := kube.ScalingPaths(s.cfg, t)
	if err != nil {
		return false, err
	}
	obj, err := kube.ScalingCall(ctx, k, http.MethodGet, path, nil)
	if err != nil {
		return false, err
	}
	curLo, curHi, err := kube.Bounds(t, obj)
	if err != nil || curLo == lo && curHi == hi {
		return false, err
	}
	_, err = kube.ScalingCall(ctx, k, http.MethodPatch, path, kube.Patch(t, lo, hi))
	return err == nil, err
}

// loop is reapply_loop.
func (s *scaling) loop(ctx context.Context) {
	if !s.enabled {
		return
	}
	for ctx.Err() == nil {
		if _, err := s.oneRound(ctx); err != nil && !errors.Is(err, context.Canceled) {
			// API server down or restarting: at the next round
			s.log.Warn(fmt.Sprintf("workers: pods and memory not all checked (%v), again in %s", err, reapplyEvery))
		}
		if !jobs.Sleep(ctx, reapplyEvery) {
			break
		}
	}
}
