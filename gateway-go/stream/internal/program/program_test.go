package program

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/gateway"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// The pod's program with the gateway and the topic stood in. The gateway here keeps the real
// one's rule (a batch is taken only from the recorded offsets) and answers a report with the
// consumer's state and revision. What is defended: the pod reads with the configuration it is
// given and reads it again when the revision moves; a consumer that is off is not read; a
// message that does not fit stops the reading, not the pod; a token refused ends the pod.

type topic struct {
	mu         sync.Mutex
	partitions map[int32][]string
	at         map[int32]int64
	closed     int
}

func (t *topic) add(p int32, values ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.partitions[p] = append(t.partitions[p], values...)
}

func (t *topic) Positions(_ context.Context, recorded map[int32]int64) (map[int32]int64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[int32]int64{}
	for p := range t.partitions {
		out[p] = recorded[p]
	}
	return out, nil
}

func (t *topic) Assign(_ context.Context, positions map[int32]int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.at = map[int32]int64{}
	for p, o := range positions {
		t.at[p] = o
	}
	return nil
}

func (t *topic) Poll(ctx context.Context) ([]rows.Message, error) {
	t.mu.Lock()
	var out []rows.Message
	keys := make([]int32, 0, len(t.partitions))
	for p := range t.partitions {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, p := range keys {
		for len(out) < 4 && t.at[p] < int64(len(t.partitions[p])) {
			out = append(out, rows.Message{Partition: p, Offset: t.at[p], Timestamp: time.UnixMilli(1000 + t.at[p]), Value: []byte(t.partitions[p][t.at[p]])})
			t.at[p]++
		}
	}
	t.mu.Unlock()
	if len(out) == 0 {
		_ = sleep(ctx, 2*time.Millisecond) // a broker's poll waits a moment for messages
	}
	return out, nil
}

func (t *topic) Changed(context.Context) (bool, error)            { return false, nil }
func (t *topic) Committed(context.Context, map[int32]int64) error { return nil }
func (t *topic) Close()                                           { t.mu.Lock(); t.closed++; t.mu.Unlock() }
func (t *topic) Lag(_ context.Context, at map[int32]int64) (map[int32]int64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[int32]int64{}
	for p, m := range t.partitions {
		out[p] = int64(len(m)) - at[p]
	}
	return out, nil
}

// catalog is the gateway.
type catalog struct {
	mu       sync.Mutex
	cfg      gateway.Config
	recorded map[int32]int64
	rows     int64
	rejected int64
	rejects  bool // begins with a link for the messages set aside, as the gateway that knows of them
	reports  []gateway.Report
	configs  int
	begins   int
	n        int
	token    bool          // refuses the pod's token
	refuse   string        // refuses the configuration (409) with this sentence
	inCommit chan struct{} // told when a commit has begun
	release  chan struct{} // a commit waits for it, when set
}

func newCatalog(columns ...rows.Column) *catalog {
	c := &catalog{recorded: map[int32]int64{}}
	c.cfg = gateway.Config{State: gateway.Active, Revision: "r1", Topic: "orders", Format: "json", Columns: columns, Group: "tabularia-stream-7"}
	c.cfg.Batch.Rows, c.cfg.Batch.Seconds = 10, 1
	c.cfg.Start.Where = "earliest"
	return c
}

func (c *catalog) Config(context.Context) (*gateway.Config, *gateway.Refusal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token {
		return nil, &gateway.Refusal{Status: 401}, gateway.ErrToken
	}
	if c.refuse != "" {
		return nil, &gateway.Refusal{Status: 409, Detail: c.refuse}, nil
	}
	c.configs++
	cfg := c.cfg
	cfg.Offsets = map[int32]int64{}
	for p, o := range c.recorded {
		cfg.Offsets[p] = o
	}
	return &cfg, nil, nil
}

func (c *catalog) Report(_ context.Context, r gateway.Report) (*gateway.Polled, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token {
		return nil, gateway.ErrToken
	}
	c.reports = append(c.reports, r)
	return &gateway.Polled{State: c.cfg.State, Revision: c.cfg.Revision}, nil
}

func (c *catalog) Offsets(ctx context.Context) (map[int32]int64, error) {
	cfg, _, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return cfg.Offsets, nil
}

func (c *catalog) Begin(context.Context) (*gateway.Begun, *gateway.Refusal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.State != gateway.Active {
		return nil, &gateway.Refusal{Status: 409, Code: gateway.Paused, Offsets: c.recorded}, nil
	}
	c.begins++
	c.n++
	b := &gateway.Begun{Batch: fmt.Sprintf("b%d", c.n), UploadURL: "https://storage.test/put"}
	if c.rejects {
		b.RejectsUploadURL = "https://storage.test/put-rejected"
	}
	return b, nil, nil
}

func (c *catalog) Upload(_ context.Context, _ string, path string) error {
	_, err := os.Stat(path)
	return err
}

func (c *catalog) Commit(ctx context.Context, _ string, in gateway.Commit) (*gateway.Committed, *gateway.Refusal, error) {
	c.mu.Lock()
	release, told := c.release, c.inCommit
	c.mu.Unlock()
	if release != nil {
		// a commit that takes its time; a request whose context ends meanwhile is dropped, as an
		// HTTP request is
		told <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for p, o := range in.From {
		if c.recorded[p] != o {
			return nil, &gateway.Refusal{Status: 409, Code: gateway.Stale, Offsets: clone(c.recorded)}, nil
		}
	}
	for p, o := range in.To {
		c.recorded[p] = o
	}
	c.rows += in.Rows
	c.rejected += in.Rejected
	return &gateway.Committed{Rows: c.rows, Rejected: c.rejected, Offsets: clone(c.recorded)}, nil, nil
}

func clone(m map[int32]int64) map[int32]int64 {
	out := map[int32]int64{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (c *catalog) with(f func(c *catalog)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c)
}

func (c *catalog) lastReport() gateway.Report {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.reports) == 0 {
		return gateway.Report{}
	}
	return c.reports[len(c.reports)-1]
}

// pod runs the program until the test ends it; `ended` gets what Run returned.
func pod(t *testing.T, c *catalog, tp *topic) (cancel func(), ended chan error, opened *int) {
	t.Helper()
	n := 0
	p := &Program{Env: Env{ConsumerID: 7, DataDir: t.TempDir(), ReportEvery: 20 * time.Millisecond, PodName: "consumer-7-x", Password: "not used"},
		Version: "test", Gateway: c, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), MinGap: time.Millisecond,
		LoopSleep: func(ctx context.Context, _ time.Duration) error { return sleep(ctx, time.Millisecond) },
		Open: func(cfg *gateway.Config, password string) (Topic, error) {
			if password != "not used" || cfg.Topic != "orders" {
				return nil, errors.New("not the configuration's topic or password")
			}
			n++
			return tp, nil
		}}
	ctx, stop := context.WithCancel(context.Background())
	ended = make(chan error, 1)
	go func() { ended <- p.Run(ctx) }()
	t.Cleanup(func() {
		stop()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
		}
	})
	return stop, ended, &n
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func values(n int, f string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf(f, i)
	}
	return out
}

var idColumn = rows.Column{Name: "id", Type: rows.Integer, Path: "id"}

func TestThePodReadsWithItsConfigurationAndSaysWhatItIsDoing(t *testing.T) {
	c := newCatalog(idColumn)
	tp := &topic{partitions: map[int32][]string{}}
	tp.add(0, values(13, `{"id": %d}`)...)
	tp.add(1, values(12, `{"id": %d}`)...)
	stop, ended, _ := pod(t, c, tp)
	eventually(t, "every message committed", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.rows == 25 && c.recorded[0] == 13 && c.recorded[1] == 12 })
		return done
	})
	eventually(t, "a report with no lag", func() bool {
		r := c.lastReport()
		return r.Doing == "reading" && r.Lag[0] == 0 && r.Lag[1] == 0 && r.Rows == 25
	})
	r := c.lastReport()
	if r.Pod != "consumer-7-x" || r.Version != "test" || r.Revision != "r1" || r.StartedAt == nil || r.LastBatchAt == nil || r.Batches < 3 {
		t.Fatalf("%+v", r)
	}
	// the topic grows: the lag is said, then read
	tp.add(0, values(4, `{"id": %d}`)...)
	eventually(t, "the new messages", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.rows == 29 })
		return done
	})
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if r := c.lastReport(); r.Doing != "stopped" || r.Error != "" || r.Stopped != nil || r.Revision != "r1" {
		t.Fatalf("the last report: %+v", r)
	}
}

func TestANewRevisionIsReadAgainInTheSameProcess(t *testing.T) {
	c := newCatalog(idColumn)
	tp := &topic{partitions: map[int32][]string{}}
	tp.add(0, values(10, `{"id": %d, "note": "n%d"}`)...)
	_, _, opened := pod(t, c, tp)
	eventually(t, "the first batch", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.rows == 10 })
		return done
	})
	c.with(func(c *catalog) {
		c.cfg.Revision = "r2"
		c.cfg.Columns = []rows.Column{idColumn, {Name: "note", Type: rows.Text, Path: "note"}}
	})
	tp.add(0, values(10, `{"id": %d, "note": "m%d"}`)...)
	eventually(t, "read again with the new revision", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.configs >= 2 && c.rows == 20 })
		return done && c.lastReport().Revision == "r2"
	})
	if *opened < 2 {
		t.Fatalf("the topic was opened %d times", *opened)
	}
	if tp.closed < 1 {
		t.Fatal("the topic of the first revision was not closed")
	}
}

func TestAConsumerThatIsOffIsNotRead(t *testing.T) {
	c := newCatalog(idColumn)
	c.cfg.State = "paused"
	tp := &topic{partitions: map[int32][]string{}}
	tp.add(0, values(10, `{"id": %d}`)...)
	_, _, opened := pod(t, c, tp)
	eventually(t, "a few reports of a pod that waits", func() bool {
		var n int
		c.with(func(c *catalog) { n = len(c.reports) })
		return n >= 3
	})
	if r := c.lastReport(); r.Doing != "paused" || *opened != 0 {
		t.Fatalf("%+v %d", r, *opened)
	}
	c.with(func(c *catalog) { c.cfg.State = gateway.Active })
	eventually(t, "read once on", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.rows == 10 })
		return done
	})
	// turned off while reading: the reading stops, the pod waits
	c.with(func(c *catalog) { c.cfg.State = "paused" })
	eventually(t, "said paused", func() bool { return c.lastReport().Doing == "paused" })
	before := 0
	c.with(func(c *catalog) { before = c.begins })
	tp.add(0, values(5, `{"id": %d}`)...)
	time.Sleep(100 * time.Millisecond)
	c.with(func(c *catalog) {
		if c.begins != before || c.rows != 10 {
			t.Fatalf("a paused consumer was read: %d begins, %d rows", c.begins-before, c.rows)
		}
	})
}

// A gateway that does not know of the messages set aside (no link in its begin): the pod stops
// at the message, as it did before.
func TestAMessageThatDoesNotFitStopsTheReadingNotThePodWithAGatewayWithoutALinkForIt(t *testing.T) {
	c := newCatalog(idColumn)
	tp := &topic{partitions: map[int32][]string{}}
	tp.add(0, `{"id": 1}`, `{"id": 2}`, `{"id": 3}`, `{"id": "four"}`, `{"id": 5}`)
	_, ended, _ := pod(t, c, tp)
	eventually(t, "said stopped at the message", func() bool {
		r := c.lastReport()
		return r.Doing == "stopped" && r.Stopped != nil && r.Stopped.Partition == 0 && r.Stopped.Offset == 3
	})
	if r := c.lastReport(); !strings.Contains(r.Error, "offset 3") || !strings.Contains(r.Stopped.Reason, "id") {
		t.Fatalf("%+v %+v", r, r.Stopped)
	}
	c.with(func(c *catalog) {
		if c.rows != 3 || c.recorded[0] != 3 {
			t.Fatalf("what came before it is not committed: %d rows, at %d", c.rows, c.recorded[0])
		}
	})
	// the pod waits, saying it again, and does not end
	n := 0
	c.with(func(c *catalog) { n = len(c.reports) })
	eventually(t, "said again", func() bool {
		var m int
		c.with(func(c *catalog) { m = len(c.reports) })
		return m >= n+2
	})
	select {
	case err := <-ended:
		t.Fatalf("the pod ended: %v", err)
	default:
	}
	// the columns mended (any JSON value): from that message on
	c.with(func(c *catalog) {
		c.cfg.Revision = "r2"
		c.cfg.Columns = []rows.Column{{Name: "id", Type: rows.JSON, Path: "id"}}
	})
	eventually(t, "the rest read", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.rows == 5 })
		return done && c.lastReport().Stopped == nil
	})
}

func TestAMessageThatDoesNotFitIsSetAsideAndSaidInTheReportWithoutStopping(t *testing.T) {
	c := newCatalog(idColumn)
	c.rejects = true
	tp := &topic{partitions: map[int32][]string{}}
	tp.add(0, `{"id": 1}`, `{"id": 2}`, `{"id": 3}`, `{"id": "four"}`, `{"id": 5}`)
	_, ended, _ := pod(t, c, tp)
	eventually(t, "read past the message", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.rows == 4 && c.rejected == 1 && c.recorded[0] == 5 })
		return done && c.lastReport().Rejected == 1
	})
	if r := c.lastReport(); r.Doing == "stopped" || r.Stopped != nil || r.Rows != 4 {
		t.Fatalf("%+v", r)
	}
	select {
	case err := <-ended:
		t.Fatalf("the pod ended: %v", err)
	default:
	}
}

func TestAPodStoppedWhileItWaitsSaysWhereItStopped(t *testing.T) {
	c := newCatalog(idColumn)
	tp := &topic{partitions: map[int32][]string{0: {`{"id": 1}`, `{"id": "two"}`}}}
	stop, ended, _ := pod(t, c, tp)
	eventually(t, "stopped at the message", func() bool { r := c.lastReport(); return r.Doing == "stopped" && r.Stopped != nil })
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if r := c.lastReport(); r.Doing != "stopped" || r.Stopped == nil || r.Stopped.Offset != 1 || r.Revision != "r1" || !strings.Contains(r.Error, "offset 1") {
		t.Fatalf("the last report: %+v %+v", r, r.Stopped)
	}
}

func TestAPodBeingStoppedFinishesTheCommitInFlight(t *testing.T) {
	c := newCatalog(idColumn)
	c.inCommit, c.release = make(chan struct{}, 1), make(chan struct{})
	tp := &topic{partitions: map[int32][]string{0: values(10, `{"id": %d}`)}}
	stop, ended, _ := pod(t, c, tp)
	select {
	case <-c.inCommit:
	case <-time.After(10 * time.Second):
		t.Fatal("no commit began")
	}
	stop() // SIGTERM while the batch is being committed
	time.Sleep(50 * time.Millisecond)
	close(c.release)
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	c.with(func(c *catalog) {
		if c.rows != 10 || c.recorded[0] != 10 {
			t.Fatalf("the commit in flight was dropped: %d rows, at %d", c.rows, c.recorded[0])
		}
	})
}

func TestAConfigurationRefusedIsSaidAndAskedAgain(t *testing.T) {
	c := newCatalog(idColumn)
	c.refuse = "the consumer's connection is not a Kafka connection"
	tp := &topic{partitions: map[int32][]string{0: {`{"id": 1}`}}}
	_, _, opened := pod(t, c, tp)
	eventually(t, "said", func() bool {
		r := c.lastReport()
		return r.Doing == "stopped" && strings.Contains(r.Error, "not a Kafka")
	})
	if *opened != 0 {
		t.Fatal("a topic was opened without a configuration")
	}
	c.with(func(c *catalog) { c.refuse = "" })
	eventually(t, "read once mended", func() bool {
		var done bool
		c.with(func(c *catalog) { done = c.rows == 1 })
		return done
	})
}

func TestWhatThePodCannotReadWithIsSaidAndWaited(t *testing.T) {
	for name, change := range map[string]func(c *catalog){
		"no columns":   func(c *catalog) { c.cfg.Columns = nil },
		"avro":         func(c *catalog) { c.cfg.Format = "avro" },
		"a wrong type": func(c *catalog) { c.cfg.Columns = []rows.Column{{Name: "id", Type: "money"}} },
	} {
		t.Run(name, func(t *testing.T) {
			c := newCatalog(idColumn)
			change(c)
			tp := &topic{partitions: map[int32][]string{0: {`{"id": 1}`}}}
			_, ended, _ := pod(t, c, tp)
			eventually(t, "said stopped", func() bool { r := c.lastReport(); return r.Doing == "stopped" && r.Error != "" })
			select {
			case err := <-ended:
				t.Fatalf("the pod ended: %v", err)
			default:
			}
		})
	}
}

func TestATokenRefusedEndsThePod(t *testing.T) {
	c := newCatalog(idColumn)
	c.token = true
	_, ended, _ := pod(t, c, &topic{partitions: map[int32][]string{}})
	select {
	case err := <-ended:
		if !errors.Is(err, gateway.ErrToken) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pod did not end")
	}
	// while reading: the next report ends it
	c = newCatalog(idColumn)
	tp := &topic{partitions: map[int32][]string{0: values(3, `{"id": %d}`)}}
	_, ended, _ = pod(t, c, tp)
	eventually(t, "reading", func() bool { return c.lastReport().Doing == "reading" })
	c.with(func(c *catalog) { c.token = true })
	select {
	case err := <-ended:
		if !errors.Is(err, gateway.ErrToken) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the pod did not end")
	}
}

func TestTheEnvironmentNamesWhatIsMissing(t *testing.T) {
	_, err := LoadEnv(func(string) string { return "" })
	for _, v := range []string{"STREAM__CONSUMER_ID", "STREAM__GATEWAY_URL", "STREAM__POD_TOKEN"} {
		if err == nil || !strings.Contains(err.Error(), v) {
			t.Fatalf("%v does not name %s", err, v)
		}
	}
	env := map[string]string{"STREAM__CONSUMER_ID": "12", "STREAM__GATEWAY_URL": "http://gateway:8000/", "STREAM__POD_TOKEN": "tsp_x",
		"STREAM__PASSWORD": " spaced ", "HOSTNAME": "consumer-12-abc"}
	e, err := LoadEnv(func(k string) string { return env[k] })
	if err != nil || e.ConsumerID != 12 || e.GatewayURL != "http://gateway:8000" || e.Password != " spaced " || e.DataDir != "/data" ||
		e.ReportEvery != 30*time.Second || e.PodName != "consumer-12-abc" {
		t.Fatalf("%+v %v", e, err)
	}
	env["STREAM__REPORT_SECONDS"] = "2"
	if _, err := LoadEnv(func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), "STREAM__REPORT_SECONDS") {
		t.Fatal(err)
	}
}

func TestGoKeepsWithinTheContainersMemory(t *testing.T) {
	dir := t.TempDir()
	limit := filepath.Join(dir, "memory.max")
	_ = os.WriteFile(limit, []byte("268435456\n"), 0o600)
	defer LimitMemory(func(string) string { return "" }, filepath.Join(dir, "none")) // nothing to restore: a missing file sets nothing
	if got := LimitMemory(func(string) string { return "" }, limit); got != 268435456*8/10 {
		t.Fatalf("%d", got)
	}
	if got := LimitMemory(func(k string) string { return map[string]string{"GOMEMLIMIT": "100MiB"}[k] }, limit); got != 0 {
		t.Fatalf("GOMEMLIMIT is the person's: %d", got)
	}
	_ = os.WriteFile(limit, []byte("max\n"), 0o600)
	if got := LimitMemory(func(string) string { return "" }, limit); got != 0 {
		t.Fatalf("no limit: %d", got)
	}
}
