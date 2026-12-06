// Package consume is the consumer's loop (docs/specs/stream-service.md): it reads a topic from
// the offsets the gateway has recorded, writes the rows of a batch to a file, uploads it and
// commits it, for as long as it is asked to. The offsets are the gateway's: what is read after
// a commit is what the commit recorded, and a batch the gateway does not take is read again.
package consume

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/gateway"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/part"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// Source is the topic, as the loop reads it.
type Source interface {
	// Positions are the offsets to read every partition of the topic from: the recorded one,
	// or the consumer's start for a partition with none.
	Positions(ctx context.Context, recorded map[int32]int64) (map[int32]int64, error)
	// Assign makes the next Poll read every partition from its offset.
	Assign(ctx context.Context, positions map[int32]int64) error
	// Poll waits a moment for messages, and gives the ones that came (none is not an error).
	Poll(ctx context.Context) ([]rows.Message, error)
	// Changed says whether the topic has partitions the last Positions did not see.
	Changed(ctx context.Context) (bool, error)
	// Committed tells the broker's group where the datasource is, for the tools that show a
	// group's lag. Nothing reads it back.
	Committed(ctx context.Context, offsets map[int32]int64) error
}

// Gateway is the gateway, as the loop commits to it.
type Gateway interface {
	Offsets(ctx context.Context) (map[int32]int64, error)
	Begin(ctx context.Context) (*gateway.Begun, *gateway.Refusal, error)
	Upload(ctx context.Context, url, path string) error
	Commit(ctx context.Context, batch string, in gateway.Commit) (*gateway.Committed, *gateway.Refusal, error)
}

// Settings are a consumer's own.
type Settings struct {
	BatchRows    int64         // a batch closes when it has these rows…
	BatchSeconds time.Duration // …or when this long has passed since its first row
	Dir          string        // where the batch's file is written
}

// State is what the loop is doing, for whoever reports it.
type State struct {
	Doing   string // reading | committing | waiting | stopped
	Waiting string // what it waits for, when it does
	Error   string // the last thing that went wrong
	Offsets map[int32]int64
	Batches int64
	Rows    int64
	LastAt  time.Time
}

// Stopped is the loop ended by a message it has no place for: everything before it is in the
// datasource, and the consumer waits for someone to look.
type Stopped struct{ Mismatch *rows.Mismatch }

func (s *Stopped) Error() string { return s.Mismatch.Error() }

// Refused is the loop ended by a batch the gateway will never take (its columns are not the
// datasource's): trying again would only repeat it.
type Refused struct{ Refusal *gateway.Refusal }

func (r *Refused) Error() string { return r.Refusal.Error() }

// Loop reads a topic into committed batches.
type Loop struct {
	Source   Source
	Gateway  Gateway
	Decoder  *rows.Decoder
	Settings Settings
	Report   func(State)                                // told at every change; may be nil
	Now      func() time.Time                           // the clock; time.Now unless set
	Sleep    func(context.Context, time.Duration) error // the wait between tries; a real one unless set

	state State
	// read from the source and not yet in a batch: a batch closed by its rows leaves the rest
	// of what was fetched for the next one
	pending []rows.Message
}

const (
	firstWait   = time.Second
	longestWait = time.Minute
	recheck     = time.Minute     // how often new partitions are looked for
	groupWait   = 5 * time.Second // how long the broker's group is waited for after a commit
)

func (l *Loop) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func (l *Loop) sleep(ctx context.Context, d time.Duration) error {
	if l.Sleep != nil {
		return l.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (l *Loop) say(change func(*State)) {
	change(&l.state)
	if l.Report != nil {
		s := l.state
		s.Offsets = maps.Clone(l.state.Offsets)
		l.Report(s)
	}
}

// retry does `try` until it succeeds, waiting longer each time up to a minute, for as long as
// it takes: a gateway, a storage or a broker that does not answer is waited for, never given up.
func (l *Loop) retry(ctx context.Context, what string, try func() error) error {
	wait := firstWait
	for {
		err := try()
		if err == nil {
			return nil // done, even if the pod is being stopped: what went in went in
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var refused *Refused
		var stale *staleBatch
		if errors.As(err, &refused) || errors.As(err, &stale) || errors.Is(err, gateway.ErrToken) {
			return err // not a thing waiting mends
		}
		l.say(func(s *State) { s.Doing, s.Waiting, s.Error = "waiting", what, err.Error() })
		if err := l.sleep(ctx, wait); err != nil {
			return err
		}
		wait = min(wait*2, longestWait)
	}
}

// staleBatch is a batch the gateway did not take because the datasource is elsewhere: the file
// is dropped and reading starts again from where the datasource is.
type staleBatch struct{ recorded map[int32]int64 }

func (s *staleBatch) Error() string { return "the batch did not start where the datasource is" }

// Run reads and commits until the context ends (nil), a message does not fit (*Stopped) or a
// batch can never be taken (*Refused).
func (l *Loop) Run(ctx context.Context) error {
	if err := part.Clean(l.Settings.Dir); err != nil {
		return err
	}
	var recorded map[int32]int64
	if err := l.retry(ctx, "the gateway", func() (err error) { recorded, err = l.Gateway.Offsets(ctx); return }); err != nil {
		return ended(ctx, err)
	}
	for {
		err := l.readFrom(ctx, recorded)
		var stale *staleBatch
		if errors.As(err, &stale) {
			recorded = stale.recorded // the datasource is elsewhere: from there
			continue
		}
		var again *reassign
		if errors.As(err, &again) {
			recorded = again.recorded
			continue
		}
		return ended(ctx, err)
	}
}

// ended is nil for a loop that was asked to stop.
func ended(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// reassign is the topic read again from the recorded offsets, with the partitions it has now.
type reassign struct{ recorded map[int32]int64 }

func (r *reassign) Error() string { return "the topic has new partitions" }

// readFrom reads the topic from the recorded offsets and commits batch after batch. It returns
// when reading must start again from other offsets (*staleBatch, *reassign) or cannot go on.
func (l *Loop) readFrom(ctx context.Context, recorded map[int32]int64) error {
	var at map[int32]int64
	l.pending = nil
	if err := l.retry(ctx, "the broker", func() (err error) {
		if at, err = l.Source.Positions(ctx, recorded); err != nil {
			return err
		}
		return l.Source.Assign(ctx, at)
	}); err != nil {
		return err
	}
	l.say(func(s *State) { s.Doing, s.Waiting, s.Offsets = "reading", "", maps.Clone(at) })
	looked := l.now()
	for {
		// one batch: from where the last one ended
		w, err := part.Create(l.Settings.Dir, l.Decoder)
		if err != nil {
			return err
		}
		from, to := maps.Clone(at), maps.Clone(at)
		var began time.Time
		var misfit *rows.Mismatch
		for misfit == nil && ctx.Err() == nil {
			if w.Rows() >= l.Settings.BatchRows || (w.Rows() > 0 && l.now().Sub(began) >= l.Settings.BatchSeconds) {
				break
			}
			if w.Rows() == 0 && l.now().Sub(looked) >= recheck {
				looked = l.now()
				if changed, err := l.Source.Changed(ctx); err == nil && changed {
					w.Drop()
					return &reassign{recorded: at}
				}
			}
			if len(l.pending) == 0 {
				if err := l.retry(ctx, "the broker", func() (err error) { l.pending, err = l.Source.Poll(ctx); return }); err != nil {
					w.Drop()
					return err
				}
			}
			for len(l.pending) > 0 && w.Rows() < l.Settings.BatchRows {
				m := l.pending[0]
				if m.Offset < to[m.Partition] {
					l.pending = l.pending[1:]
					continue // read already: a source may hand a message over twice, a batch holds it once
				}
				if w.Rows() == 0 {
					began = l.now()
				}
				if err := w.Append(m); err != nil {
					if !errors.As(err, &misfit) {
						w.Drop()
						return err
					}
					break // everything before it is committed; it is not skipped
				}
				to[m.Partition] = m.Offset + 1
				l.pending = l.pending[1:]
			}
		}
		if ctx.Err() != nil || w.Rows() == 0 {
			w.Drop()
			if misfit != nil {
				l.say(func(s *State) { s.Doing, s.Error = "stopped", misfit.Error() })
				return &Stopped{Mismatch: misfit}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		rowsIn := w.Rows()
		path, _, err := w.Close()
		if err != nil {
			return err
		}
		err = l.commit(ctx, path, rowsIn, from, to)
		_ = os.Remove(path)
		if err != nil {
			return err
		}
		at = to
		l.say(func(s *State) {
			s.Doing, s.Waiting, s.Error, s.Offsets = "reading", "", "", maps.Clone(at)
			s.Batches++
			s.Rows += rowsIn
			s.LastAt = l.now()
		})
		// for the tools that show a group's lag; nothing depends on it. Said even by a pod that is
		// being stopped: the batch is in, and the group would otherwise show it as not read
		gctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), groupWait)
		_ = l.Source.Committed(gctx, at)
		cancel()
		if misfit != nil {
			l.say(func(s *State) { s.Doing, s.Error = "stopped", misfit.Error() })
			return &Stopped{Mismatch: misfit}
		}
	}
}

// moved are the partitions of the batch, with where it started and where it ended.
func moved(from, to map[int32]int64) (map[int32]int64, map[int32]int64) {
	f, t := map[int32]int64{}, map[int32]int64{}
	for p, end := range to {
		if end > from[p] {
			f[p], t[p] = from[p], end
		}
	}
	return f, t
}

// reached says whether the recorded offsets are the batch's own end: the batch is in.
func reached(recorded, to map[int32]int64) bool {
	for p, end := range to {
		if recorded[p] != end {
			return false
		}
	}
	return len(to) > 0
}

// commit puts the batch's file in the datasource: begun, uploaded, committed, each tried for as
// long as it takes. It returns nil when the batch is in, *staleBatch when the datasource is
// elsewhere, *Refused when the gateway will never take it.
func (l *Loop) commit(ctx context.Context, path string, rowsIn int64, from, to map[int32]int64) error {
	in := gateway.Commit{Rows: rowsIn}
	in.From, in.To = moved(from, to)
	l.say(func(s *State) { s.Doing, s.Waiting = "committing", "" })
	// a batch that cannot be begun, uploaded or committed in time is begun again, for the same
	// file: the keys of the one before are swept by the gateway
	return l.retry(ctx, "the gateway", func() error {
		begun, ref, err := l.Gateway.Begin(ctx)
		if err != nil {
			return err
		}
		if ref != nil {
			return l.refused(ref, in.To)
		}
		if err := l.Gateway.Upload(ctx, begun.UploadURL, path); err != nil {
			return fmt.Errorf("the batch was not uploaded: %w", err)
		}
		wait := firstWait
		for {
			done, ref, err := l.Gateway.Commit(ctx, begun.Batch, in)
			if err != nil {
				return err // its answer may be the one that was lost: the next commit says where the datasource is
			}
			if done != nil {
				return nil
			}
			if ref.Status != 409 || (ref.Code != gateway.Busy && ref.Code != gateway.Paused) || reached(ref.Offsets, in.To) {
				return l.refused(ref, in.To)
			}
			// a compaction of the datasource, or a consumer just turned off: the same batch and
			// the same file again, and nothing more is read meanwhile
			what := "a compaction of the datasource"
			if ref.Code == gateway.Paused {
				what = "the consumer to be turned on"
			}
			l.say(func(s *State) { s.Doing, s.Waiting, s.Error = "waiting", what, "" })
			if err := l.sleep(ctx, wait); err != nil {
				return err
			}
			wait = min(wait*2, longestWait)
		}
	})
}

// refused turns a refusal into what the loop does next: nil when the batch is in after all (the
// answer of its commit was lost), the refusal itself when a new try mends it (expired, paused:
// begun again after a wait), *staleBatch, or *Refused.
func (l *Loop) refused(ref *gateway.Refusal, to map[int32]int64) error {
	if ref.Status == 409 && reached(ref.Offsets, to) {
		return nil
	}
	switch {
	case ref.Status == 409 && ref.Code == gateway.Stale:
		return &staleBatch{recorded: ref.Offsets}
	case ref.Status == 409:
		return ref
	}
	return &Refused{Refusal: ref}
}
