package consume

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"github.com/apache/arrow-go/v18/parquet/file"
	"github.com/apache/arrow-go/v18/parquet/pqarrow"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/gateway"
	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// The loop, with a topic and a gateway stood in. The gateway here keeps the rule of the real one
// (a batch is taken only from the recorded offsets, and its file is kept only when it is
// taken), so what is defended is what matters: every message of the topic is in the files the
// gateway took, once, whatever the gateway answered on the way.

// topic is a topic of some partitions, each a list of message values.
type topic struct {
	mu         sync.Mutex
	partitions map[int32][]string
	at         map[int32]int64
	perPoll    int
	twice      bool // hands the first message of every poll over again
	assigns    int
	pollErrs   int // the next polls that fail
}

func newTopic(perPartition ...int) *topic {
	t := &topic{partitions: map[int32][]string{}, perPoll: 7}
	n := 0
	for p, count := range perPartition {
		for i := 0; i < count; i++ {
			t.partitions[int32(p)] = append(t.partitions[int32(p)], fmt.Sprintf(`{"id": %d, "note": "p%d-%d"}`, n, p, i))
			n++
		}
	}
	return t
}

func (t *topic) Positions(_ context.Context, recorded map[int32]int64) (map[int32]int64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := map[int32]int64{}
	for p := range t.partitions {
		out[p] = recorded[p] // none recorded: from the oldest, 0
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
	t.assigns++
	return nil
}

func (t *topic) Poll(ctx context.Context) ([]rows.Message, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pollErrs > 0 {
		t.pollErrs--
		return nil, errors.New("the broker is away")
	}
	var out []rows.Message
	partitions := make([]int32, 0, len(t.partitions))
	for p := range t.partitions {
		partitions = append(partitions, p)
	}
	sort.Slice(partitions, func(i, j int) bool { return partitions[i] < partitions[j] })
	for _, p := range partitions {
		for len(out) < t.perPoll && t.at[p] < int64(len(t.partitions[p])) {
			out = append(out, rows.Message{Partition: p, Offset: t.at[p], Timestamp: time.UnixMicro(1 + t.at[p]), Value: []byte(t.partitions[p][t.at[p]])})
			t.at[p]++
		}
	}
	if t.twice && len(out) > 0 {
		out = append([]rows.Message{out[0]}, out...)
	}
	return out, nil
}

func (t *topic) Changed(context.Context) (bool, error) { return false, nil }

func (t *topic) Committed(context.Context, map[int32]int64) error { return nil }

func (t *topic) total() int {
	n := 0
	for _, m := range t.partitions {
		n += len(m)
	}
	return n
}

// catalog is the gateway: the recorded offsets, the batches begun, the files it took.
type catalog struct {
	mu       sync.Mutex
	recorded map[int32]int64
	begun    map[string]string // batch → the path uploaded
	n        int
	taken    [][2]any // (rows, the file's bytes)
	files    [][]byte
	// what it does to the next calls
	busy, loseAnswer, expire, beginFails, uploadFails, pausedBegins int
	refuseWith                                                      *gateway.Refusal
	stale                                                           map[int32]int64 // before the next commit, the datasource moves here
	commits, begins, uploads                                        int
	stop                                                            func() // called when everything is in
	want                                                            int64  // called with the count of uploads, and of files taken, after each has been done: a test
	// kills the pod there
	afterUpload, afterCommit func(n int)
}

func newCatalog() *catalog { return &catalog{recorded: map[int32]int64{}, begun: map[string]string{}} }

func (c *catalog) Offsets(context.Context) (map[int32]int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cloneOffsets(c.recorded), nil
}

func cloneOffsets(m map[int32]int64) map[int32]int64 {
	out := map[int32]int64{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (c *catalog) Begin(context.Context) (*gateway.Begun, *gateway.Refusal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.begins++
	if c.beginFails > 0 {
		c.beginFails--
		return nil, nil, errors.New("the gateway is away")
	}
	if c.pausedBegins > 0 {
		c.pausedBegins--
		return nil, &gateway.Refusal{Status: 409, Code: gateway.Paused, Detail: "The consumer is not on", Offsets: cloneOffsets(c.recorded)}, nil
	}
	c.n++
	name := fmt.Sprintf("batch-%d", c.n)
	c.begun[name] = ""
	return &gateway.Begun{Batch: name, UploadURL: name, ExpiresIn: 900}, nil, nil
}

func (c *catalog) Upload(_ context.Context, url, path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uploads++
	if c.uploadFails > 0 {
		c.uploadFails--
		return errors.New("the storage is away")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c.begun[url] = string(raw)
	if c.afterUpload != nil {
		c.afterUpload(c.uploads)
	}
	return nil
}

func (c *catalog) Commit(_ context.Context, batch string, in gateway.Commit) (*gateway.Committed, *gateway.Refusal, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.commits++
	refuse := func(code, detail string) (*gateway.Committed, *gateway.Refusal, error) {
		return nil, &gateway.Refusal{Status: 409, Code: code, Detail: detail, Offsets: cloneOffsets(c.recorded)}, nil
	}
	if c.refuseWith != nil {
		return nil, c.refuseWith, nil
	}
	if c.busy > 0 {
		c.busy--
		return refuse(gateway.Busy, "The datasource is being compacted")
	}
	if c.stale != nil {
		c.recorded, c.stale = c.stale, nil // another pod's batch went in meanwhile
	}
	raw, known := c.begun[batch]
	if c.expire > 0 {
		c.expire--
		delete(c.begun, batch)
		known = false
	}
	if !known || raw == "" {
		return refuse(gateway.Expired, "The batch waited too long")
	}
	for p, from := range in.From {
		if at, ok := c.recorded[p]; ok && at != from {
			return refuse(gateway.Stale, "not where the datasource is")
		}
	}
	for p, to := range in.To {
		c.recorded[p] = to
	}
	delete(c.begun, batch)
	c.files = append(c.files, []byte(raw))
	c.want -= in.Rows
	if c.want <= 0 && c.stop != nil {
		defer c.stop()
	}
	if c.afterCommit != nil {
		c.afterCommit(len(c.files))
	}
	if c.loseAnswer > 0 {
		c.loseAnswer--
		return nil, nil, errors.New("the answer was lost")
	}
	return &gateway.Committed{Rows: in.Rows, Offsets: cloneOffsets(c.recorded)}, nil, nil
}

// positions are the (partition, offset) of every row in the files the gateway took.
func (c *catalog) positions(t *testing.T) map[[2]int64]int {
	t.Helper()
	out := map[[2]int64]int{}
	dir := t.TempDir()
	for i, raw := range c.files {
		path := fmt.Sprintf("%s/%d.parquet", dir, i)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		rdr, err := file.OpenParquetFile(path, false)
		if err != nil {
			t.Fatal(err)
		}
		fr, err := pqarrow.NewFileReader(rdr, pqarrow.ArrowReadProperties{}, memory.NewGoAllocator())
		if err != nil {
			t.Fatal(err)
		}
		table, err := fr.ReadTable(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		parts, offsets := table.Column(2).Data(), table.Column(3).Data()
		for k, chunk := range parts.Chunks() {
			p, o := chunk.(*array.Int32), offsets.Chunk(k).(*array.Int64)
			for j := 0; j < p.Len(); j++ {
				out[[2]int64{int64(p.Value(j)), o.Value(j)}]++
			}
		}
		table.Release()
		rdr.Close()
	}
	return out
}

func decoder(t *testing.T) *rows.Decoder {
	t.Helper()
	dec, err := rows.NewDecoder([]rows.Column{{Name: "id", Type: rows.Integer}, {Name: "note", Type: rows.Text}})
	if err != nil {
		t.Fatal(err)
	}
	return dec
}

// run runs the loop until the gateway has taken every message of the topic (or the loop ends by
// itself), with a clock that jumps instead of waiting.
func run(t *testing.T, tp *topic, c *catalog, batchRows int64, batchSeconds time.Duration) (error, []State) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// done when everything the gateway does not have yet is in (a test may say how much that is)
	if c.want == 0 {
		c.want = int64(tp.total())
		for _, at := range c.recorded {
			c.want -= at
		}
	}
	c.stop = cancel
	clock := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	var states []State
	l := &Loop{Source: tp, Gateway: c, Decoder: decoder(t), Settings: Settings{BatchRows: batchRows, BatchSeconds: batchSeconds, Dir: t.TempDir()},
		Now: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			clock = clock.Add(100 * time.Millisecond)
			return clock
		},
		Sleep: func(ctx context.Context, d time.Duration) error {
			mu.Lock()
			clock = clock.Add(d)
			mu.Unlock()
			return ctx.Err()
		},
		Report: func(s State) { mu.Lock(); states = append(states, s); mu.Unlock() }}
	err := l.Run(ctx)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("the loop did not end: %d rows still wanted, the last state %+v", c.want, states[len(states)-1])
	}
	return err, states
}

// once fails the test unless every message of the topic is in the files exactly once.
func once(t *testing.T, tp *topic, c *catalog) {
	t.Helper()
	got := c.positions(t)
	for p, messages := range tp.partitions {
		for o := range messages {
			if n := got[[2]int64{int64(p), int64(o)}]; n != 1 {
				t.Errorf("partition %d offset %d is in the datasource %d times", p, o, n)
			}
		}
	}
	if len(got) != tp.total() {
		t.Errorf("%d rows in the datasource, %d messages in the topic", len(got), tp.total())
	}
	for p, messages := range tp.partitions {
		if c.recorded[p] != int64(len(messages)) {
			t.Errorf("partition %d is recorded at %d, its end is %d", p, c.recorded[p], len(messages))
		}
	}
}

func TestATopicIsReadIntoBatchesOfTheConsumersRowsEachMessageOnce(t *testing.T) {
	tp, c := newTopic(40, 23, 0, 12), newCatalog()
	if err, _ := run(t, tp, c, 10, time.Hour); err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
	// 75 messages in batches of ten: seven full ones and what is left only when its time comes
	if len(c.files) < 7 {
		t.Errorf("%d batches", len(c.files))
	}
	if tp.assigns != 1 {
		t.Errorf("the topic was assigned %d times: what a batch leaves is kept for the next, not read again", tp.assigns)
	}
}

func TestABatchClosesWhenItsSecondsHavePassedEvenWithFewRows(t *testing.T) {
	tp, c := newTopic(5), newCatalog()
	if err, _ := run(t, tp, c, 1000, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
	if len(c.files) != 1 {
		t.Errorf("%d batches for five messages", len(c.files))
	}
}

func TestItStartsFromTheRecordedOffsetsNotFromTheBeginning(t *testing.T) {
	tp, c := newTopic(30, 30), newCatalog()
	c.recorded = map[int32]int64{0: 25, 1: 30}
	if err, _ := run(t, tp, c, 10, time.Second); err != nil {
		t.Fatal(err)
	}
	got := c.positions(t)
	if len(got) != 5 || got[[2]int64{0, 24}] != 0 || got[[2]int64{0, 25}] != 1 || got[[2]int64{1, 29}] != 0 {
		t.Errorf("read from other offsets than the recorded ones: %d rows", len(got))
	}
}

func TestACompactionIsWaitedForWithTheSameFileAndNothingIsReadMeanwhile(t *testing.T) {
	tp, c := newTopic(30), newCatalog()
	c.busy = 4
	err, states := run(t, tp, c, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
	if c.begins != 3 || c.uploads != 3 {
		t.Errorf("%d batches begun and %d uploads for three batches: a busy commit is the same batch again", c.begins, c.uploads)
	}
	waited := false
	for _, s := range states {
		waited = waited || (s.Doing == "waiting" && s.Waiting == "a compaction of the datasource")
	}
	if !waited {
		t.Errorf("the wait was not reported")
	}
}

func TestACommitWhoseAnswerIsLostIsNotAddedTwice(t *testing.T) {
	tp, c := newTopic(30, 11), newCatalog()
	c.loseAnswer = 2
	if err, _ := run(t, tp, c, 10, time.Second); err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
}

func TestABatchThatWaitedTooLongIsBegunAgainWithTheSameFile(t *testing.T) {
	tp, c := newTopic(20), newCatalog()
	c.expire = 1
	if err, _ := run(t, tp, c, 10, time.Second); err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
	if c.begins != 3 {
		t.Errorf("%d batches begun for two batches and one that expired", c.begins)
	}
}

func TestABatchThatDoesNotStartWhereTheDatasourceIsIsDroppedAndReadingStartsFromThere(t *testing.T) {
	tp, c := newTopic(40), newCatalog()
	c.stale = map[int32]int64{0: 25} // another pod put the first 25 in while this one read its first batch
	c.want = 15
	if err, _ := run(t, tp, c, 10, time.Second); err != nil {
		t.Fatal(err)
	}
	got := c.positions(t)
	if len(got) != 15 || got[[2]int64{0, 24}] != 0 || got[[2]int64{0, 25}] != 1 || got[[2]int64{0, 39}] != 1 {
		t.Errorf("after a stale batch: %d rows, offset 24 %d times, offset 25 %d times", len(got), got[[2]int64{0, 24}], got[[2]int64{0, 25}])
	}
	if tp.assigns != 2 {
		t.Errorf("the topic was assigned %d times", tp.assigns)
	}
}

func TestAGatewayAStorageAndABrokerThatDoNotAnswerAreWaitedFor(t *testing.T) {
	tp, c := newTopic(25, 5), newCatalog()
	c.beginFails, c.uploadFails, c.pausedBegins, tp.pollErrs = 2, 2, 1, 2
	err, states := run(t, tp, c, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
	said := map[string]bool{}
	for _, s := range states {
		if s.Doing == "waiting" {
			said[s.Waiting] = true
		}
	}
	if !said["the gateway"] || !said["the broker"] {
		t.Errorf("what was waited for: %v", said)
	}
}

func TestAMessageHandedOverTwiceIsInItsBatchOnce(t *testing.T) {
	tp, c := newTopic(33, 9), newCatalog()
	tp.twice = true
	if err, _ := run(t, tp, c, 10, time.Second); err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
}

func TestAMessageThatDoesNotFitStopsTheConsumerAfterEverythingBeforeIt(t *testing.T) {
	tp, c := newTopic(20), newCatalog()
	tp.partitions[0][13] = `{"id": "thirteen"}`
	err, states := run(t, tp, c, 10, time.Second)
	var stopped *Stopped
	if !errors.As(err, &stopped) || stopped.Mismatch.Offset != 13 || stopped.Mismatch.Partition != 0 {
		t.Fatalf("the loop ended with %v", err)
	}
	got := c.positions(t)
	if len(got) != 13 || c.recorded[0] != 13 || got[[2]int64{0, 12}] != 1 || got[[2]int64{0, 14}] != 0 {
		t.Errorf("%d rows are in, recorded at %d: everything before the message, nothing after", len(got), c.recorded[0])
	}
	last := states[len(states)-1]
	if last.Doing != "stopped" || last.Error == "" {
		t.Errorf("the last state: %+v", last)
	}
}

func TestABatchTheGatewayWillNeverTakeEndsTheLoopInsteadOfRepeatingIt(t *testing.T) {
	tp, c := newTopic(20), newCatalog()
	c.refuseWith = &gateway.Refusal{Status: 422, Detail: "The new rows do not have this datasource's columns (removed: note): nothing was added."}
	err, _ := run(t, tp, c, 10, time.Second)
	var refused *Refused
	if !errors.As(err, &refused) || refused.Refusal.Status != 422 {
		t.Fatalf("the loop ended with %v", err)
	}
	if c.commits != 1 || len(c.files) != 0 {
		t.Errorf("%d commits, %d files taken", c.commits, len(c.files))
	}
}
