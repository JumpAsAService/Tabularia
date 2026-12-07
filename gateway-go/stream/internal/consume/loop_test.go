package consume

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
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
	mu         sync.Mutex
	recorded   map[int32]int64
	begun      map[string]string // batch → the path uploaded
	n          int
	taken      [][2]any // (rows, the file's bytes)
	files      [][]byte
	rejected   [][]byte // the files of messages set aside the gateway took
	oldGateway bool     // begins without a link for the messages set aside
	commitsOf  []gateway.Commit
	// what it does to the next calls
	fullCommits                                                     int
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
	b := &gateway.Begun{Batch: name, UploadURL: name, RejectsUploadURL: name + "-rejects", ExpiresIn: 900}
	if c.oldGateway {
		b.RejectsUploadURL = ""
	}
	return b, nil, nil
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
	if c.fullCommits > 0 {
		c.fullCommits--
		return refuse(gateway.Full, "The datasource has too many parts")
	}
	if c.busy > 0 {
		c.busy--
		return refuse(gateway.Busy, "The datasource is being compacted")
	}
	if c.stale != nil {
		c.recorded, c.stale = c.stale, nil // another pod's batch went in meanwhile
	}
	c.commitsOf = append(c.commitsOf, in)
	raw, known := c.begun[batch]
	rawRejected := c.begun[batch+"-rejects"]
	if c.expire > 0 {
		c.expire--
		delete(c.begun, batch)
		known = false
	}
	if !known || (in.Rows > 0 && raw == "") || (in.Rejected > 0 && rawRejected == "") || (in.Rows == 0 && raw != "") || (in.Rejected == 0 && rawRejected != "") {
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
	delete(c.begun, batch+"-rejects")
	if in.Rows > 0 {
		c.files = append(c.files, []byte(raw))
	}
	if in.Rejected > 0 {
		c.rejected = append(c.rejected, []byte(rawRejected))
	}
	c.want -= in.Rows + in.Rejected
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
	return &gateway.Committed{Rows: in.Rows, Rejected: in.Rejected, Offsets: cloneOffsets(c.recorded)}, nil, nil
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

// aside is a row of a file of messages set aside.
type aside struct {
	partition       int32
	offset          int64
	timestamp       int64
	key             *string
	value, col, why string
}

// setAside reads the files of messages set aside the gateway took.
func (c *catalog) setAside(t *testing.T) []aside {
	t.Helper()
	var out []aside
	dir := t.TempDir()
	for i, raw := range c.rejected {
		path := fmt.Sprintf("%s/r%d.parquet", dir, i)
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
		names := []string{}
		for _, f := range table.Schema().Fields() {
			names = append(names, f.Name+":"+f.Type.String())
		}
		want := "_partition:int32 _offset:int64 _timestamp:timestamp[us, tz=UTC] _key:utf8 _value:utf8 _column:utf8 _reason:utf8"
		if got := strings.Join(names, " "); got != want {
			t.Fatalf("the columns of the file: %s", got)
		}
		cols := make([]arrow.Array, table.NumCols())
		for k := range cols {
			chunks := table.Column(k).Data().Chunks()
			if len(chunks) != 1 {
				t.Fatalf("%d chunks", len(chunks))
			}
			cols[k] = chunks[0]
		}
		for j := 0; j < int(table.NumRows()); j++ {
			a := aside{partition: cols[0].(*array.Int32).Value(j), offset: cols[1].(*array.Int64).Value(j), timestamp: int64(cols[2].(*array.Timestamp).Value(j)),
				value: cols[4].(*array.String).Value(j), col: cols[5].(*array.String).Value(j), why: cols[6].(*array.String).Value(j)}
			if !cols[3].IsNull(j) {
				k := cols[3].(*array.String).Value(j)
				a.key = &k
			}
			out = append(out, a)
		}
		table.Release()
		rdr.Close()
	}
	return out
}

func TestAMessageThatDoesNotFitIsSetAsideAndTheConsumerGoesOnPastIt(t *testing.T) {
	tp, c := newTopic(20), newCatalog()
	tp.partitions[0][13] = `{"id": "thirteen"}`
	tp.partitions[0][4] = "not json at all"
	err, states := run(t, tp, c, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got := c.positions(t)
	if len(got) != 18 || got[[2]int64{0, 13}] != 0 || got[[2]int64{0, 4}] != 0 || got[[2]int64{0, 14}] != 1 || c.recorded[0] != 20 {
		t.Errorf("%d rows are in, recorded at %d: every message but the two set aside", len(got), c.recorded[0])
	}
	away := c.setAside(t)
	if len(away) != 2 || away[0].offset != 4 || away[1].offset != 13 {
		t.Fatalf("set aside: %+v", away)
	}
	if away[0].col != "" || away[0].value != "not json at all" || away[0].why != "it is not JSON" {
		t.Errorf("a message that is not JSON: %+v", away[0])
	}
	if away[1].col != "id" || away[1].value != `{"id": "thirteen"}` || !strings.Contains(away[1].why, "the column id (integer)") || away[1].timestamp != 14 || away[1].key != nil {
		t.Errorf("a value of another type: %+v", away[1])
	}
	var rowsIn, rejected int64
	for _, in := range c.commitsOf {
		rowsIn += in.Rows
		rejected += in.Rejected
	}
	if rowsIn != 18 || rejected != 2 {
		t.Errorf("the commits say %d rows and %d set aside", rowsIn, rejected)
	}
	last := states[len(states)-1]
	if last.Rows != 18 || last.Rejected != 2 || last.Doing == "stopped" {
		t.Errorf("the last state: %+v", last)
	}
}

func TestTheBatchCountsTheMessagesSetAsideAgainstItsSize(t *testing.T) {
	tp, c := newTopic(20), newCatalog()
	for _, o := range []int{1, 2, 3, 4} {
		tp.partitions[0][o] = "[]"
	}
	if err, _ := run(t, tp, c, 5, time.Hour); err != nil {
		t.Fatal(err)
	}
	for _, in := range c.commitsOf {
		if in.Rows+in.Rejected > 5 {
			t.Errorf("a batch of %d rows and %d set aside", in.Rows, in.Rejected)
		}
	}
	if len(c.commitsOf) != 4 || c.commitsOf[0].Rows != 1 || c.commitsOf[0].Rejected != 4 {
		t.Errorf("the commits: %+v", c.commitsOf)
	}
}

func TestABatchOfMessagesSetAsideOnlyIsCommittedAndTheOffsetsMove(t *testing.T) {
	tp, c := newTopic(6), newCatalog()
	for o := range tp.partitions[0] {
		tp.partitions[0][o] = fmt.Sprintf(`{"id": "x%d"}`, o)
	}
	if err, _ := run(t, tp, c, 10, time.Second); err != nil {
		t.Fatal(err)
	}
	if len(c.files) != 0 || len(c.rejected) != 1 || c.recorded[0] != 6 {
		t.Fatalf("%d files of rows, %d of messages set aside, recorded at %d", len(c.files), len(c.rejected), c.recorded[0])
	}
	if in := c.commitsOf[0]; in.Rows != 0 || in.Rejected != 6 {
		t.Errorf("the commit: %+v", in)
	}
	if c.uploads != 1 {
		t.Errorf("%d uploads: no file of rows for a batch without rows", c.uploads)
	}
}

func TestAKeyThatIsNotTextAndBytesThatAreNotUTF8AreKeptAsTheyCanBe(t *testing.T) {
	c := newCatalog()
	tp := &oneMessage{m: rows.Message{Partition: 2, Offset: 0, Timestamp: time.UnixMicro(42), Key: []byte{0xff, 0xfe}, Value: []byte("bad \xff byte")}}
	c.want = 1
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c.stop = cancel
	l := &Loop{Source: tp, Gateway: c, Decoder: decoder(t), Settings: Settings{BatchRows: 10, BatchSeconds: 5 * time.Millisecond, Dir: t.TempDir()},
		Sleep: func(ctx context.Context, d time.Duration) error { return ctx.Err() }}
	if err := l.Run(ctx); err != nil {
		t.Fatal(err)
	}
	away := c.setAside(t)
	if len(away) != 1 || away[0].key != nil || away[0].value != "bad \uFFFD byte" || away[0].partition != 2 || away[0].timestamp != 42 {
		t.Fatalf("%+v", away)
	}
}

// oneMessage is a topic of one message.
type oneMessage struct {
	m    rows.Message
	done bool
}

func (o *oneMessage) Positions(_ context.Context, r map[int32]int64) (map[int32]int64, error) {
	return map[int32]int64{o.m.Partition: r[o.m.Partition]}, nil
}
func (o *oneMessage) Assign(context.Context, map[int32]int64) error { return nil }
func (o *oneMessage) Poll(ctx context.Context) ([]rows.Message, error) {
	if o.done {
		time.Sleep(time.Millisecond)
		return nil, ctx.Err()
	}
	o.done = true
	return []rows.Message{o.m}, nil
}
func (o *oneMessage) Changed(context.Context) (bool, error)            { return false, nil }
func (o *oneMessage) Committed(context.Context, map[int32]int64) error { return nil }

func TestAFullDatasourceIsWaitedForLikeACompactionAndTheBatchGoesIn(t *testing.T) {
	tp, c := newTopic(30), newCatalog()
	c.fullCommits = 3
	err, states := run(t, tp, c, 10, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	once(t, tp, c)
	if c.begins != 3 || c.uploads != 3 {
		t.Errorf("%d batches begun and %d uploads: a full commit is the same batch again", c.begins, c.uploads)
	}
	said := false
	for _, s := range states {
		if s.Doing == "waiting" && s.Waiting == "the merge of the datasource's parts" {
			said = true
		}
	}
	if !said {
		t.Error("the wait for the merge was not said")
	}
	if last := states[len(states)-1]; last.Doing == "stopped" {
		t.Errorf("the last state: %+v", last)
	}
}

func TestAGatewayWithoutALinkForTheMessagesSetAsideStopsAtTheFirstOneAfterTheRowsBeforeIt(t *testing.T) {
	tp, c := newTopic(20), newCatalog()
	c.oldGateway = true
	tp.partitions[0][13] = `{"id": "thirteen"}`
	tp.partitions[0][17] = `{"id": "seventeen"}`
	err, states := run(t, tp, c, 10, time.Second)
	var stopped *Stopped
	if !errors.As(err, &stopped) || stopped.Mismatch.Offset != 13 || stopped.Mismatch.Partition != 0 || stopped.Mismatch.Column != "id" {
		t.Fatalf("the loop ended with %v", err)
	}
	got := c.positions(t)
	if len(got) != 13 || c.recorded[0] != 13 || got[[2]int64{0, 12}] != 1 || got[[2]int64{0, 14}] != 0 || len(c.rejected) != 0 {
		t.Errorf("%d rows are in, recorded at %d: everything before the message, nothing after", len(got), c.recorded[0])
	}
	if last := states[len(states)-1]; last.Doing != "stopped" || last.Error == "" {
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
