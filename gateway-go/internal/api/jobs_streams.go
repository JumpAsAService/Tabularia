package api

// The consumers' reconcile loop (docs/specs/stream-consumers.md, «Piece 5»): every 30 seconds,
// in the orchestrator, the Kubernetes objects of every consumer of a stream are kept in line
// with the database in STREAM__NAMESPACE (internal/streams/cluster.go makes them): one that is
// on has its Secret, its Deployment of one pod and its NetworkPolicy; a draft, a paused one, a
// deleted one, none. Objects labelled for a consumer the database no longer runs are removed.
// The pod's token is made here, at the first round after a start (the route forgets the one
// before): the Secret gets it with the connection's password, the database its sha-256, and the
// pod restarts with them. What the cluster says of each consumer and its pod is kept for its
// page (stream_status.cluster).
//
// One round at a time across the orchestrators: the session advisory lock 7402160, held for
// the round on a connection of its own. Where consumers cannot run (no Kubernetes) the loop
// returns at once; without STREAM__IMAGE it removes what is left.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapiwire"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

const (
	streamLock  = 7_402_160
	streamEvery = 30 * time.Second
)

// the kinds of objects a consumer has, in the order they are applied
var streamKinds = []kube.Kind{kube.Secrets, kube.NetworkPolicies, kube.Deployments}

func init() {
	RegisterJob("stream_consumers_loop", func(d *Deps) jobs.Job {
		r := &streamReconciler{d: d, cluster: streamKube{namespace: d.Config.Jobs.Streams.Namespace}}
		return jobs.Job{Order: 14, Loop: r.loop}
	})
}

// streamKube is the consumers' namespace, with the loop's own field manager.
type streamKube struct{ namespace string }

func (c streamKube) Apply(ctx context.Context, kind kube.Kind, name string, obj kube.Obj) (kube.Obj, error) {
	return kube.Apply(ctx, kubeAPI(), c.namespace, kind, name, streams.FieldManager, obj)
}

func (c streamKube) Delete(ctx context.Context, kind kube.Kind, name string) error {
	return kube.Delete(ctx, kubeAPI(), c.namespace, kind, name)
}

func (c streamKube) List(ctx context.Context, kind kube.Kind, selector string) ([]kube.Obj, error) {
	return kube.ListObjects(ctx, kubeAPI(), c.namespace, kind, selector)
}

type streamReconciler struct {
	d       *Deps
	cluster dapiCluster
	// the last warning, not repeated every round
	warned   string
	warnedAt time.Time
}

func (r *streamReconciler) cfg() config.StreamPods { return r.d.Config.Jobs.Streams }

// streamsOnKubeOnly says whether consumers could run here at all (Kubernetes with the scripting
// environments); streamsOnKube adds their image.
func streamsOnKubeOnly(d *Deps) bool {
	return d.Config.ScriptsEnabled && d.Config.ScriptsNamespace != "" && d.Config.ScriptsRegistry != ""
}

func (r *streamReconciler) loop(ctx context.Context) {
	if !streamsOnKubeOnly(r.d) || r.cfg().Namespace == "" {
		return
	}
	var pruned time.Time
	for ctx.Err() == nil {
		if err := r.round(ctx); err != nil && !errors.Is(err, context.Canceled) {
			r.warn(fmt.Sprintf("stream consumers: the cluster not reconciled (%v), again in %ds", err, int(streamEvery/time.Second)))
		}
		// the newest small parts of their datasources, merged in the background
		r.merges(ctx)
		// the Runs page's events of the consumers, kept streams.EventDays days
		if time.Since(pruned) > time.Hour {
			pruned = time.Now()
			if n, err := streams.PruneEvents(ctx, r.d.DB, time.Now()); err != nil && !errors.Is(err, context.Canceled) {
				r.warn(fmt.Sprintf("stream consumers: the old events not removed (%v)", err))
			} else if n > 0 {
				r.d.Log.Info("stream consumers: old events removed", "events", n)
			}
		}
		if !jobs.Sleep(ctx, streamEvery) {
			break
		}
	}
}

func (r *streamReconciler) warn(text string) {
	if text == r.warned && time.Since(r.warnedAt) < 10*time.Minute {
		return
	}
	r.warned, r.warnedAt = text, time.Now()
	r.d.Log.Warn(text)
}

// streamRow is what the loop reads of a consumer that is on.
type streamRow struct {
	id                 int64
	tokenHash, runtime string
	passwordEncrypted  string
}

// round is one pass: the objects of every consumer that is on in line, the others removed, what
// the cluster says kept.
func (r *streamReconciler) round(ctx context.Context) error {
	conn, err := r.d.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, int64(streamLock)).Scan(&mine); err != nil {
		return err
	}
	if !mine {
		return nil
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, int64(streamLock))
	}()
	c := r.cfg()
	have := map[string][]kube.Obj{}
	for _, kind := range streamKinds {
		list, err := r.cluster.List(ctx, kind, streams.Selector(c.Release))
		if err != nil {
			return fmt.Errorf("listing the %s: %w", kind.Plural, err)
		}
		have[kind.Plural] = list
	}
	// what the database wants: the consumers that are on (none without the image)
	wanted := map[int64]*streamRow{}
	if streamsOnKube(r.d) {
		rows, err := r.d.DB.Query(ctx, `SELECT s.id, coalesce(s.pod_token_hash, ''), s.runtime, coalesce(c.password_encrypted, '')
			FROM stream_consumers s JOIN connections c ON c.id = s.connection_id WHERE s.state = $1 ORDER BY s.id`, streams.Active)
		if err != nil {
			return err
		}
		for rows.Next() {
			var row streamRow
			if err := rows.Scan(&row.id, &row.tokenHash, &row.runtime, &row.passwordEncrypted); err != nil {
				rows.Close()
				return err
			}
			wanted[row.id] = &row
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	// the objects of consumers that do not run: stopped, deleted, the image gone. The pod first,
	// then its policy and its Secret: a pod that is stopping keeps both until it is gone
	for i := len(streamKinds) - 1; i >= 0; i-- {
		kind := streamKinds[i]
		for _, obj := range have[kind.Plural] {
			labels, _ := kube.At(obj, "metadata", "labels").(kube.Obj)
			id := streams.ParseID(labels)
			if id > 0 && wanted[id] != nil {
				continue
			}
			name := kube.Str(obj, "metadata", "name")
			if err := r.cluster.Delete(ctx, kind, name); err != nil {
				r.warn(fmt.Sprintf("stream consumers: the %s %s not removed (%v)", strings.TrimSuffix(kind.Plural, "s"), name, err))
				continue
			}
			r.d.Log.Info("stream consumers: removed", "kind", kind.Plural, "name", name, "consumer", id)
		}
	}
	// what the cluster said of the ones that no longer run
	if _, err := r.d.DB.Exec(ctx, `UPDATE stream_status s SET cluster = '{}', checked_at = NULL WHERE s.checked_at IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM stream_consumers x WHERE x.id = s.consumer_id AND x.state = $1)`, streams.Active); err != nil {
		return err
	}
	pods, err := r.cluster.List(ctx, kube.Pods, streams.Selector(c.Release))
	if err != nil {
		return fmt.Errorf("listing the pods: %w", err)
	}
	podOf := map[int64]*streams.PodCluster{}
	for _, p := range pods {
		labels, _ := kube.At(p, "metadata", "labels").(kube.Obj)
		id := streams.ParseID(labels)
		if id == 0 || kube.At(p, "metadata", "deletionTimestamp") != nil {
			continue
		}
		seen := podCluster(p)
		reason := seen.Reason
		if seen.Message != "" && reason != "" {
			reason += ": " + seen.Message
		} else if seen.Message != "" {
			reason = seen.Message
		}
		podOf[id] = &streams.PodCluster{Name: seen.Name, Phase: seen.Phase, Ready: seen.Ready, Restarts: seen.Restarts, Reason: reason}
	}
	ids := make([]int64, 0, len(wanted))
	for id := range wanted {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		status, err := r.one(ctx, wanted[id], have)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			status.Error = err.Error()
			r.warn(fmt.Sprintf("stream consumers: consumer %d not reconciled (%v)", id, err))
		}
		status.Pod = podOf[id]
		if status.Error == "" && status.Pod != nil && !status.Pod.Ready && status.Pod.Reason != "" &&
			status.Pod.Reason != "ContainerCreating" && status.Pod.Reason != "PodInitializing" {
			status.Error = status.Pod.Name + ": " + status.Pod.Reason
		}
		raw, _ := json.Marshal(status)
		// a consumer deleted during the round has no status to keep: the next round removes its objects
		if _, err := r.d.DB.Exec(ctx, `INSERT INTO stream_status (consumer_id, cluster, checked_at)
			SELECT $1, $2, $3 WHERE EXISTS (SELECT 1 FROM stream_consumers WHERE id = $1)
			ON CONFLICT (consumer_id) DO UPDATE SET cluster = EXCLUDED.cluster, checked_at = EXCLUDED.checked_at`,
			id, string(raw), time.Now().UTC()); err != nil {
			r.warn(fmt.Sprintf("stream consumers: the status of consumer %d not kept (%v)", id, err))
		}
		ready := status.Pod != nil && status.Pod.Ready
		if err := streams.NoteHealth(ctx, r.d.DB, id, streams.SourceCluster, status.Error, ready, time.Now().UTC()); err != nil {
			r.warn(fmt.Sprintf("stream consumers: the events of consumer %d not kept (%v)", id, err))
		}
	}
	return nil
}

// one keeps the objects of one consumer in line: what the loop saw of its Deployment, and the
// first thing the cluster refused.
func (r *streamReconciler) one(ctx context.Context, row *streamRow, have map[string][]kube.Obj) (streams.ClusterStatus, error) {
	c := r.cfg()
	name := streams.Name(c.Release, row.id)
	status := streams.ClusterStatus{Wanted: 1}
	if c.GatewayURL == "" {
		return status, errors.New("no address of the gateway for the pods: STREAM__GATEWAY_URL is not set")
	}
	password := ""
	if row.passwordEncrypted != "" {
		if r.d.Fernet == nil {
			return status, errors.New("the connection's password cannot be read: no key to decrypt it")
		}
		p, err := r.d.Fernet.Decrypt(row.passwordEncrypted)
		if err != nil {
			return status, errors.New("the connection's password cannot be read (the key that encrypted it is not this one)")
		}
		password = p
	}
	// the token and the password the Secret holds
	var heldToken, heldPassword string
	secret := named(have[kube.Secrets.Plural], name)
	if secret != nil {
		if b, err := base64.StdEncoding.DecodeString(kube.Str(secret, "data", streams.SecretToken)); err == nil {
			heldToken = string(b)
		}
		if b, err := base64.StdEncoding.DecodeString(kube.Str(secret, "data", streams.SecretPass)); err == nil {
			heldPassword = string(b)
		}
	}
	token := heldToken
	if row.tokenHash == "" || heldToken == "" || !dataapiwire.SameHash(dataapiwire.Hash(heldToken), row.tokenHash) {
		// the first round after a start, or a Secret gone or not this consumer's token
		t, err := streams.RotatePodToken(ctx, r.d.DB, row.id)
		if errors.Is(err, streams.ErrNotOn) {
			// stopped or deleted since the round read it: the next round removes its objects
			return status, nil
		}
		if err != nil {
			return status, err
		}
		token = t
		r.d.Log.Info("stream consumers: a new pod token", "consumer", row.id)
	}
	want := streams.PodWant{ID: row.id, Token: token, Password: password, Runtime: streams.ParseRuntime(row.runtime)}
	if secret == nil || token != heldToken || password != heldPassword {
		if _, err := r.cluster.Apply(ctx, kube.Secrets, name, streams.Secret(c, want)); err != nil {
			return status, fmt.Errorf("the Secret: %w", err)
		}
	}
	if err := r.applyOrDelete(ctx, have, kube.NetworkPolicies, name, streams.NetworkPolicy(c, row.id)); err != nil {
		return status, fmt.Errorf("the NetworkPolicy: %w", err)
	}
	dep, err := r.cluster.Apply(ctx, kube.Deployments, name, streams.Deployment(c, want))
	if err != nil {
		return status, fmt.Errorf("the Deployment: %w", err)
	}
	status.Ready = int(kube.Int(dep, "status", "readyReplicas"))
	status.Error = deploymentTrouble(dep)
	return status, nil
}

// applyOrDelete applies the object, or removes it when there is none to have (nil)
func (r *streamReconciler) applyOrDelete(ctx context.Context, have map[string][]kube.Obj, kind kube.Kind, name string, obj kube.Obj) error {
	if obj == nil {
		if named(have[kind.Plural], name) == nil {
			return nil
		}
		return r.cluster.Delete(ctx, kind, name)
	}
	_, err := r.cluster.Apply(ctx, kind, name, obj)
	return err
}

// merging are the datasources this process is merging now; mergeSlots how many merges may run
// at once (each holds a connection while the engine works); mergeAfter, after a failed merge of
// a datasource, when it is tried again (a wait that doubles, from a minute to an hour).
var (
	merging    sync.Map
	mergeSlots = make(chan struct{}, 2)
	mergeAfter struct {
		sync.Mutex
		next map[int64]time.Time
		wait map[int64]time.Duration
	}
)

// merges starts, in the background, a merge of the newest small parts of each datasource in
// parts of a consumer that is on (docs/specs/stream-compaction.md): one at a time for a
// datasource, across the gateway's replicas too (an advisory lock), at most two at once, never
// waited for by the round. A merge that fails is a failure of the consumer (source «merge») on
// the Runs page, and is tried again after a growing wait.
func (r *streamReconciler) merges(ctx context.Context) {
	rows, err := r.d.DB.Query(ctx, `SELECT c.id, c.settings, d.id FROM stream_consumers c
		JOIN datasources d ON d.id IN (c.datasource_id, c.rejects_datasource_id)
		WHERE c.state = $1 AND d.key LIKE '%.parts.json' ORDER BY d.id`, streams.Active)
	if err != nil {
		r.warn(fmt.Sprintf("stream consumers: the merges not started (%v)", err))
		return
	}
	type merge struct {
		consumer, ds int64
		settings     streams.Settings
	}
	var todo []merge
	for rows.Next() {
		var m merge
		var settings string
		if err := rows.Scan(&m.consumer, &settings, &m.ds); err != nil {
			rows.Close()
			r.warn(fmt.Sprintf("stream consumers: the merges not started (%v)", err))
			return
		}
		m.settings = streams.ParseSettings(settings)
		todo = append(todo, m)
	}
	rows.Close()
	now := time.Now()
	for _, m := range todo {
		mergeAfter.Lock()
		due := mergeAfter.next[m.ds]
		mergeAfter.Unlock()
		if now.Before(due) {
			continue
		}
		select {
		case mergeSlots <- struct{}{}:
		default:
			return // both slots taken: the next round
		}
		if _, busy := merging.LoadOrStore(m.ds, true); busy {
			<-mergeSlots
			continue
		}
		go func(m merge) {
			defer func() { merging.Delete(m.ds); <-mergeSlots }()
			bg := context.WithoutCancel(ctx)
			err := r.mergeOne(bg, m.ds, m.settings)
			failing := ""
			if err != nil {
				failing = fmt.Sprintf("The small parts of the datasource %d could not be merged: %v", m.ds, err)
				r.warn("stream consumers: " + failing)
			}
			mergeAfter.Lock()
			if mergeAfter.next == nil {
				mergeAfter.next, mergeAfter.wait = map[int64]time.Time{}, map[int64]time.Duration{}
			}
			if err != nil {
				w := min(max(2*mergeAfter.wait[m.ds], time.Minute), time.Hour)
				mergeAfter.wait[m.ds], mergeAfter.next[m.ds] = w, time.Now().Add(w)
			} else {
				delete(mergeAfter.wait, m.ds)
				delete(mergeAfter.next, m.ds)
			}
			mergeAfter.Unlock()
			if herr := streams.NoteHealth(bg, r.d.DB, m.consumer, streams.SourceMerge, failing, err == nil, time.Now().UTC()); herr != nil {
				r.warn(fmt.Sprintf("stream consumers: the events of consumer %d not kept (%v)", m.consumer, herr))
			}
		}(m)
	}
}

// mergeOne merges a datasource's parts on one connection, the one that holds its advisory lock:
// a merge never asks the pool for another.
func (r *streamReconciler) mergeOne(ctx context.Context, ds int64, s streams.Settings) error {
	conn, err := r.d.DB.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1, $2)`, int32(streams.MergeLock), int32(ds)).Scan(&mine); err != nil || !mine {
		return err
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1, $2)`, int32(streams.MergeLock), int32(ds))
	}()
	env := streamEnv(r.d)
	env.DB = conn
	changed, err := streams.Merge(ctx, env, ds, s)
	if changed {
		r.d.Log.Info("stream consumers: small parts merged", "datasource", ds)
	}
	return err
}
