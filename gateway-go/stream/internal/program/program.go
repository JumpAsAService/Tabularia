package program

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kafkaconn"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/consume"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/gateway"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// Gateway is the gateway, as the pod speaks to it.
type Gateway interface {
	consume.Gateway
	Config(ctx context.Context) (*gateway.Config, *gateway.Refusal, error)
	Report(ctx context.Context, r gateway.Report) (*gateway.Polled, error)
}

// Topic is the topic, as the loop reads it and the report measures it.
type Topic interface {
	consume.Source
	Lag(ctx context.Context, at map[int32]int64) (map[int32]int64, error)
	Close()
}

// Program is a consumer's pod.
type Program struct {
	Env     Env
	Version string
	Gateway Gateway
	// Open makes the topic's client from the configuration and the connection's password
	Open func(cfg *gateway.Config, password string) (Topic, error)
	Log  *slog.Logger
	// MinGap is the least time between two reports a change of the loop's state sends; the
	// half-minute ones are sent anyway. 5 seconds unless set.
	MinGap time.Duration
	// LoopSleep is the loop's wait between tries; a real one unless set
	LoopSleep func(context.Context, time.Duration) error

	started   time.Time
	mu        sync.Mutex
	state     consume.State
	stoppedAt *gateway.Stopped // the message the loop stopped at, while it waits
	revision  string           // the configuration's the pod reads with
	changed   chan struct{}
	last      time.Time // the last report sent
}

// The waits for a gateway that does not answer, before a configuration is had.
const (
	firstWait   = time.Second
	longestWait = time.Minute
	lagWait     = 10 * time.Second // how long the broker is given to say a report's lag
	lastWait    = 5 * time.Second  // how long the last report has, when the pod is stopped
)

// Run is the pod, until the context ends (nil) or the gateway refuses its token (ErrToken).
func (p *Program) Run(ctx context.Context) error {
	p.started = time.Now().UTC()
	p.changed = make(chan struct{}, 1)
	if p.MinGap == 0 {
		p.MinGap = 5 * time.Second
	}
	err := p.run(ctx)
	if ctx.Err() != nil && !errors.Is(err, gateway.ErrToken) {
		// the last report: the pod is going away
		last, cancel := context.WithTimeout(context.WithoutCancel(ctx), lastWait)
		defer cancel()
		p.mu.Lock()
		r := p.reportOf(p.state, nil)
		r.Stopped = p.stoppedAt
		p.mu.Unlock()
		r.Doing, r.Waiting, r.Revision = "stopped", "", p.revision
		_, _ = p.Gateway.Report(last, r)
		return nil
	}
	return err
}

func (p *Program) run(ctx context.Context) error {
	var asked time.Time
	for {
		// two gateways that do not agree on a revision (a rollout) would otherwise make the pod
		// ask again and again: never two configurations closer than MinGap
		if wait := p.MinGap - time.Since(asked); !asked.IsZero() && wait > 0 {
			if err := sleep(ctx, wait); err != nil {
				return err
			}
		}
		asked = time.Now()
		cfg, err := p.config(ctx)
		if err != nil {
			return err
		}
		p.revision = cfg.Revision
		if cfg.State != gateway.Active {
			p.set(consume.State{Doing: "paused"})
			if err := p.hold(ctx, cfg, func(polled *gateway.Polled) bool { return polled.State == gateway.Active }); err != nil {
				return err
			}
			continue
		}
		if err := p.session(ctx, cfg); err != nil {
			return err
		}
		// the configuration changed, or the consumer was turned off: asked again
	}
}

// config asks the gateway for the configuration until it has one, waiting longer each time.
func (p *Program) config(ctx context.Context) (*gateway.Config, error) {
	wait := firstWait
	for {
		cfg, ref, err := p.Gateway.Config(ctx)
		switch {
		case errors.Is(err, gateway.ErrToken):
			return nil, err
		case err == nil && ref == nil:
			return cfg, nil
		case ref != nil:
			// the gateway knows the consumer and says it cannot be read: the pod says why, and
			// asks again at the report's pace
			p.Log.Warn("configuration refused", "detail", ref.Detail)
			p.set(consume.State{Doing: "stopped", Error: ref.Detail})
			r := p.reportOf(consume.State{Doing: "stopped", Error: ref.Detail}, nil)
			if _, err := p.Gateway.Report(ctx, r); errors.Is(err, gateway.ErrToken) {
				return nil, err
			}
			wait = p.Env.ReportEvery
		default:
			p.Log.Warn("configuration", "err", err.Error())
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, err
		}
		if ref == nil {
			wait = min(wait*2, longestWait)
		}
	}
}

// session reads with one configuration until it changes (nil), the consumer is turned off
// (nil), or the pod is stopped.
func (p *Program) session(ctx context.Context, cfg *gateway.Config) error {
	p.set(consume.State{Doing: "starting", Offsets: cfg.Offsets})
	stopped := func(err error) error {
		p.set(consume.State{Doing: "stopped", Error: err.Error(), Offsets: cfg.Offsets})
		return p.hold(ctx, cfg, func(polled *gateway.Polled) bool { return polled.State != gateway.Active })
	}
	if cfg.Format != "json" {
		return stopped(fmt.Errorf("messages in %s are not read yet", cfg.Format))
	}
	dec, err := rows.NewDecoder(cfg.Columns)
	if err != nil {
		return stopped(err)
	}
	topic, err := p.Open(cfg, p.Env.Password)
	if err != nil {
		return stopped(err)
	}
	defer topic.Close() // twice is nothing: closed before a wait too
	loop := &consume.Loop{Source: topic, Gateway: p.Gateway, Decoder: dec, Report: p.update, Sleep: p.LoopSleep,
		Settings: consume.Settings{BatchRows: cfg.Batch.Rows, BatchSeconds: time.Duration(cfg.Batch.Seconds) * time.Second, Dir: p.Env.DataDir}}
	// the loop's own context: a pod being stopped lets a commit in flight finish (finish)
	lctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- loop.Run(lctx) }()
	finished := false
	end := func() {
		cancel()
		if !finished {
			<-done
			finished = true
		}
	}
	tick := time.NewTicker(p.Env.ReportEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			finished = true
			if ctx.Err() != nil {
				return ctx.Err()
			}
			topic.Close() // nothing is read while the pod waits
			return p.ended(ctx, cfg, err)
		case <-ctx.Done():
			p.finish(done, &finished)
			end()
			return ctx.Err()
		case <-p.changed:
			if time.Since(p.last) < p.MinGap {
				continue // the next half-minute report says it
			}
		case <-tick.C:
		}
		polled, err := p.report(ctx, cfg, topic)
		if errors.Is(err, gateway.ErrToken) {
			end()
			return err
		}
		if polled != nil && (polled.Revision != cfg.Revision || polled.State != gateway.Active) {
			end()
			return nil
		}
	}
}

// FinishWait is how long a pod being stopped waits for a commit in flight: within the
// Deployment's grace of 90 seconds, with the last report after it.
var FinishWait = 60 * time.Second

// finish waits, while the loop is committing a batch, for the commit to be done (the loop then
// reads on, and is stopped), at most FinishWait. A commit waiting for a compaction is not waited
// for: the batch is read again by the next pod.
func (p *Program) finish(done chan error, finished *bool) {
	t := time.NewTimer(FinishWait)
	defer t.Stop()
	for !*finished && p.doing() == "committing" {
		select {
		case <-done:
			*finished = true
		case <-p.changed:
		case <-time.After(100 * time.Millisecond):
		case <-t.C:
			return
		}
	}
}

func (p *Program) doing() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state.Doing
}

// ended is the loop ended by itself: a message it has no place for, a batch the gateway will
// never take, or something it cannot go on from. The pod says so and waits for another
// revision: a restart would only do it again.
func (p *Program) ended(ctx context.Context, cfg *gateway.Config, err error) error {
	var refused *consume.Refused
	if errors.Is(err, gateway.ErrToken) || (errors.As(err, &refused) && refused.Refusal.Status == http.StatusUnauthorized) {
		return gateway.ErrToken
	}
	if err == nil {
		err = errors.New("the loop ended")
	}
	var misfit *consume.Stopped
	var at *gateway.Stopped
	if errors.As(err, &misfit) {
		at = &gateway.Stopped{Partition: misfit.Mismatch.Partition, Offset: misfit.Mismatch.Offset, Reason: misfit.Mismatch.Reason}
	}
	p.Log.Error("stopped", "err", err.Error())
	p.mu.Lock()
	p.state.Doing, p.state.Waiting, p.state.Error = "stopped", "", err.Error()
	p.stoppedAt = at
	p.mu.Unlock()
	return p.hold(ctx, cfg, func(polled *gateway.Polled) bool { return polled.State != gateway.Active })
}

// hold reports, every half minute, until the revision is another or `done` says the state
// asks for something else (nil), or the pod is stopped.
func (p *Program) hold(ctx context.Context, cfg *gateway.Config, done func(*gateway.Polled) bool) error {
	for {
		polled, err := p.report(ctx, cfg, nil)
		if errors.Is(err, gateway.ErrToken) {
			return err
		}
		if polled != nil && (polled.Revision != cfg.Revision || done(polled)) {
			p.mu.Lock()
			p.stoppedAt = nil
			p.mu.Unlock()
			return nil
		}
		if err := sleep(ctx, p.Env.ReportEvery); err != nil {
			return err
		}
	}
}

// update is told every change of the loop's state.
func (p *Program) update(s consume.State) {
	p.mu.Lock()
	before := p.state.Doing
	p.state = s
	p.mu.Unlock()
	if s.Doing != before {
		select {
		case p.changed <- struct{}{}:
		default:
		}
	}
}

func (p *Program) set(s consume.State) {
	p.mu.Lock()
	p.state = s
	p.mu.Unlock()
}

// report sends what the pod is doing, with the topic's lag when there is a topic, and returns
// the poll (nil when the gateway did not answer: said to the log, not a reason to stop).
func (p *Program) report(ctx context.Context, cfg *gateway.Config, topic Topic) (*gateway.Polled, error) {
	p.mu.Lock()
	s := p.state
	s.Offsets = maps.Clone(p.state.Offsets)
	at := p.stoppedAt
	p.mu.Unlock()
	var lag map[int32]int64
	if topic != nil && s.Offsets != nil {
		lctx, cancel := context.WithTimeout(ctx, lagWait)
		lag, _ = topic.Lag(lctx, s.Offsets)
		cancel()
	}
	r := p.reportOf(s, lag)
	r.Revision = cfg.Revision
	r.Stopped = at
	p.last = time.Now()
	polled, err := p.Gateway.Report(ctx, r)
	if err != nil {
		if !errors.Is(err, gateway.ErrToken) && ctx.Err() == nil {
			p.Log.Warn("report", "err", err.Error())
		}
		return nil, err
	}
	return polled, nil
}

func (p *Program) reportOf(s consume.State, lag map[int32]int64) gateway.Report {
	r := gateway.Report{Doing: s.Doing, Waiting: s.Waiting, Error: s.Error, Lag: lag, Batches: s.Batches, Rows: s.Rows, Rejected: s.Rejected,
		Pod: p.Env.PodName, Version: p.Version}
	if !s.LastAt.IsZero() {
		t := s.LastAt.UTC()
		r.LastBatchAt = &t
	}
	started := p.started
	r.StartedAt = &started
	return r
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Patience are the client's options of a pod, over a test's (kafkaconn.ClientOpts is made for a
// person waiting): a broker that is slow or away is waited for, as everything else is.
var Patience = []kgo.Opt{
	kgo.RequestRetries(20),
	kgo.RetryTimeout(time.Minute),
	kgo.RequestTimeoutOverhead(30 * time.Second),
	kgo.ClientID("tabularia-stream"),
}

// OpenKafka is Program.Open for a real broker: the connection read as the gateway tests it.
func OpenKafka(cfg *gateway.Config, password string) (Topic, error) {
	o := kafkaconn.Options{Servers: cfg.Connection.Servers, Security: cfg.Connection.Security, Mechanism: cfg.Connection.Mechanism,
		VerifyTLS: cfg.Connection.VerifyTLS, CACert: cfg.Connection.CACert}
	opts, err := o.ClientOpts(cfg.Connection.Username, password)
	if err != nil {
		return nil, err
	}
	opts = append(opts, Patience...)
	start := consume.Start{Where: cfg.Start.Where}
	if cfg.Start.At != nil {
		start.At = *cfg.Start.At
	}
	return &consume.Kafka{Topic: cfg.Topic, Start: start, Group: cfg.Group, Opts: opts}, nil
}
