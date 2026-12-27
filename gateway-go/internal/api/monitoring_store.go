package api

// The Prometheus-compatible store Administration → Monitoring is drawn from
// (MONITORING__QUERY_URL): a fixed list of queries, sent together. No error names the address,
// which may hold a password.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	// storeTimeout is for the queries sent together, whatever their number
	storeTimeout  = 5 * time.Second
	storeMaxBytes = 8 << 20
)

// storeSeries is one series of an answer: its labels and its points (one, for a query of now).
type storeSeries struct {
	labels map[string]string
	points []storePoint
}

// storePoint is [seconds, "value"], as the store writes it.
type storePoint struct{ at, value float64 }

func (p *storePoint) UnmarshalJSON(b []byte) error {
	var pair []json.RawMessage
	if err := json.Unmarshal(b, &pair); err != nil {
		return err
	}
	if len(pair) != 2 {
		return errors.New("a point is a pair")
	}
	var text string
	if err := json.Unmarshal(pair[0], &p.at); err != nil {
		return err
	}
	if err := json.Unmarshal(pair[1], &text); err != nil {
		return err
	}
	v, err := strconv.ParseFloat(text, 64) // NaN and +Inf too
	p.value = v
	return err
}

// storeQuery is a query over the page's grid, or (now) of this moment.
type storeQuery struct {
	expr string
	now  bool
}

// askStore sends the queries together and gives their answers in the same order. One that
// fails is the error of them all: a page with half its figures would look like a fall.
func askStore(ctx context.Context, store *url.URL, g grid, queries []storeQuery) ([][]storeSeries, error) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	out := make([][]storeSeries, len(queries))
	var first error
	var once sync.Once
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Go(func() {
			var err error
			if out[i], err = askOne(ctx, store, g, q); err != nil {
				once.Do(func() { first = err; cancel() })
			}
		})
	}
	wg.Wait()
	return out, first
}

func askOne(ctx context.Context, store *url.URL, g grid, q storeQuery) ([]storeSeries, error) {
	// nocache: VictoriaMetrics would otherwise move the points to a grid of its own, and
	// answer 30 seconds late; Prometheus ignores it
	params := url.Values{"query": {q.expr}, "nocache": {"1"}}
	path := "api/v1/query"
	if !q.now {
		path = "api/v1/query_range"
		params.Set("start", strconv.FormatInt(g.start.Unix(), 10))
		params.Set("end", strconv.FormatInt(g.end().Unix(), 10))
		params.Set("step", strconv.Itoa(int(g.step/time.Second)))
	}
	u := store.JoinPath(path)
	u.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("the address is not valid")
	}
	res, err := noRedirects.Do(req)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil, errors.New("no answer in time")
		}
		return nil, errors.New("not reachable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("it answered %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, storeMaxBytes+1))
	if err != nil {
		return nil, errors.New("the answer stopped halfway")
	}
	if len(raw) > storeMaxBytes {
		return nil, errors.New("the answer is too large")
	}
	var body struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string `json:"metric"`
				Value  *storePoint       `json:"value"`
				Values []storePoint      `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	want := "matrix"
	if q.now {
		want = "vector"
	}
	if json.Unmarshal(raw, &body) != nil || body.Status != "success" || body.Data.ResultType != want {
		return nil, errors.New("the answer is not a Prometheus one")
	}
	out := make([]storeSeries, 0, len(body.Data.Result))
	for _, r := range body.Data.Result {
		if r.Value != nil {
			r.Values = []storePoint{*r.Value}
		}
		out = append(out, storeSeries{r.Metric, r.Values})
	}
	return out, nil
}

// grid is the moments of a chart: `points` of them, `step` apart, from `start`.
type grid struct {
	start  time.Time
	step   time.Duration
	points int
}

func (g grid) end() time.Time { return g.start.Add(g.step * time.Duration(g.points-1)) }

// values lays a series on the grid: null where the store has nothing (or no number).
func (g grid) values(points []storePoint) []*float64 {
	out := make([]*float64, g.points)
	for _, p := range points {
		i := math.Round((p.at - float64(g.start.Unix())) / g.step.Seconds())
		if i < 0 || i >= float64(g.points) || math.IsNaN(p.value) || math.IsInf(p.value, 0) {
			continue
		}
		v := p.value
		out[int(i)] = &v
	}
	return out
}
