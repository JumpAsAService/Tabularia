package api

// The table a materialized model with row rules wrote is protected (internal/protected): read directly only by whoever
// has «*» in the permissions of every rule. This is the check of the star, asked of the engine as the check of the folder's
// readers asks it, for the one person.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// starTTL is how long an answer is kept: a change of the permissions holds within it.
var starTTL = 10 * time.Second

type starKey struct{ user, model, version int64 }

type starAnswer struct {
	star bool
	at   time.Time
}

// starAsk is the question itself, a variable for the test that makes it fail
var starAsk = func(d *Deps, ctx context.Context, user *auth.User, pm protected.Model) (bool, error) {
	return d.semanticStarAsk(ctx, user, pm)
}

var starKept sync.Map // starKey → starAnswer

// starAsking is the singleflight: the questions in flight for one person, model and version, which the others wait for.
type starCall struct {
	done chan struct{}
	star bool
	err  error
}

var (
	starMu      sync.Mutex
	starFlights = map[starKey]*starCall{}
)

func starPrune(now time.Time) {
	starKept.Range(func(k, v any) bool {
		if now.Sub(v.(starAnswer).at) >= starTTL {
			starKept.Delete(k)
		}
		return true
	})
}

// installProtected makes the gateway's engine the one that tells whether somebody has the star.
func installProtected(d *Deps) {
	protected.Install(func(ctx context.Context, user *auth.User, m protected.Model) (bool, error) {
		return d.semanticStarOf(ctx, user, m)
	})
}

// semanticStarOf says whether `user` has «*» in the permissions of every row rule of the published version of the model. The
// permissions are read with the authority of whoever published it, as a question reads them: with that person gone, or the
// version no longer reading, nobody has it.
func (d *Deps) semanticStarOf(ctx context.Context, user *auth.User, pm protected.Model) (bool, error) {
	key := starKey{user.ID, pm.ID, pm.Version}
	if v, ok := starKept.Load(key); ok {
		if a := v.(starAnswer); time.Since(a.at) < starTTL {
			return a.star, nil
		}
	}
	// one question at a time for the same person, model and version: the others wait for its answer
	starMu.Lock()
	if call, ok := starFlights[key]; ok {
		starMu.Unlock()
		select {
		case <-call.done:
			return call.star, call.err
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	call := &starCall{done: make(chan struct{})}
	starFlights[key] = call
	starMu.Unlock()
	// the answer is shared: it is asked in a context of its own, so that the first caller giving up does not fail the others
	shared, cancel := context.WithTimeout(context.WithoutCancel(protected.Within(ctx)), 60*time.Second)
	defer cancel()
	// whatever happens to the question, the flight ends and those who wait are let go (a panic is an error for them)
	func() {
		defer func() {
			if r := recover(); r != nil {
				call.star, call.err = false, fmt.Errorf("the check of the star failed: %v", r)
			}
			starMu.Lock()
			delete(starFlights, key)
			starMu.Unlock()
			close(call.done)
		}()
		call.star, call.err = starAsk(d, shared, user, pm)
	}()
	if call.err == nil && starTTL > 0 {
		now := time.Now()
		starKept.Store(key, starAnswer{call.star, now})
		starPrune(now) // what is older than the answers are kept is forgotten
	}
	return call.star, call.err
}

func (d *Deps) semanticStarAsk(ctx context.Context, user *auth.User, pm protected.Model) (bool, error) {
	m, err := semanticmodels.Get(ctx, d.DB, pm.ID)
	if err != nil || m == nil {
		return false, err
	}
	publisher, why, err := semanticPublisher(ctx, d, m)
	if err != nil || why != "" {
		return false, err
	}
	def, problems := semanticmodels.Check([]byte(pm.Content), true)
	if len(problems) > 0 || len(def.RowRules) == 0 {
		return false, nil
	}
	res, gaps, err := semanticmodels.Resolve(ctx, publisher, d.DB, def)
	if err != nil || len(gaps) > 0 {
		return false, err
	}
	engineName, err := d.semanticEngineName(ctx, publisher, def)
	if err != nil {
		return false, err
	}
	reader, err := semanticmodels.ReaderOf(ctx, d.DB, user)
	if err != nil {
		return false, err
	}
	out, err := d.semanticReadersAsk(ctx, pm.Content, res, []semanticmodels.Reader{reader}, engineName,
		fmt.Sprintf("u%d:semh:%d:%s", user.ID, pm.ID, slotSuffix()))
	if err != nil {
		return false, err
	}
	return out.Count == 0, nil
}

// slotSuffix makes the engine's slot of each question its own: the preview worker takes down the request that was on the slot
// before, and two questions of one person must not do that to each other.
func slotSuffix() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
