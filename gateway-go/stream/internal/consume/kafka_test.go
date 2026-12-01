package consume

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// The loop against a real broker (run with KAFKA_TEST_BROKERS set, e.g. localhost:19092; skipped
// without). The gateway is still stood in, with the real one's rule. What is defended: a topic
// of several partitions is read whole, each message once, when the pod is killed after its
// upload and before its commit, and after its commit and before the answer; a new consumer
// starts where it is told; the group shows where the datasource is.

func broker(t *testing.T) []kgo.Opt {
	t.Helper()
	seeds := os.Getenv("KAFKA_TEST_BROKERS")
	if seeds == "" {
		t.Skip("KAFKA_TEST_BROKERS not set: no broker to read")
	}
	return []kgo.Opt{kgo.SeedBrokers(strings.Split(seeds, ",")...)}
}

// filled is a new topic of `partitions` partitions holding `n` messages.
func filled(t *testing.T, opts []kgo.Opt, partitions, n int) string {
	t.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("tabularia-test-%d", time.Now().UnixNano())
	cl, err := kgo.NewClient(append(opts, kgo.DefaultProduceTopic(name), kgo.RecordPartitioner(kgo.ManualPartitioner()))...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	adm := kadm.NewClient(cl)
	if _, err := adm.CreateTopic(ctx, int32(partitions), 1, nil, name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := kgo.NewClient(opts...)
		if err == nil {
			_, _ = kadm.NewClient(c).DeleteTopics(context.Background(), name)
			c.Close()
		}
	})
	produce(t, cl, name, partitions, 0, n)
	return name
}

func produce(t *testing.T, cl *kgo.Client, topic string, partitions, from, n int) {
	t.Helper()
	for i := from; i < from+n; i++ {
		cl.Produce(context.Background(), &kgo.Record{Topic: topic, Partition: int32(i % partitions), Key: []byte(fmt.Sprint(i % 17)),
			Value: []byte(fmt.Sprintf(`{"id": %d, "note": "message %d"}`, i, i))}, func(_ *kgo.Record, err error) {
			if err != nil {
				t.Errorf("produce: %v", err)
			}
		})
	}
	if err := cl.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// pod runs the loop on the topic until the catalog holds `want` rows, or the pod is killed.
func pod(t *testing.T, opts []kgo.Opt, topic string, c *catalog, start Start, want int64, kill func(cancel func())) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	src := &Kafka{Topic: topic, Start: start, Group: "tabularia-test-" + topic, Opts: opts}
	defer src.Close()
	c.mu.Lock()
	c.want, c.stop = want, cancel
	c.mu.Unlock()
	if kill != nil {
		kill(cancel)
	}
	l := &Loop{Source: src, Gateway: c, Decoder: decoder(t), Settings: Settings{BatchRows: 250, BatchSeconds: 2 * time.Second, Dir: t.TempDir()}}
	err := l.Run(ctx)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("the pod did not finish: %d rows still wanted", c.want)
	}
	return err
}

func TestARealTopicIsReadWholeEachMessageOnceWhateverThePodIsKilledDuring(t *testing.T) {
	opts := broker(t)
	const n = 3000
	topic := filled(t, opts, 3, n)
	c := newCatalog()

	// killed after its second upload, before the commit: the part is in the storage, nothing is recorded
	killed := false
	err := pod(t, opts, topic, c, Start{Where: Earliest}, n, func(cancel func()) {
		c.afterUpload = func(uploads int) {
			if uploads == 2 && !killed {
				killed = true
				cancel()
			}
		}
	})
	if err != nil || !killed {
		t.Fatalf("the first pod: %v, killed %v", err, killed)
	}
	c.afterUpload = nil
	first := len(c.files)

	// killed after its second commit went in, before it heard the answer
	killed = false
	remaining := int64(n)
	for _, at := range c.recorded {
		remaining -= at
	}
	err = pod(t, opts, topic, c, Start{Where: Earliest}, remaining, func(cancel func()) {
		c.afterCommit = func(files int) {
			if files == first+2 && !killed {
				killed = true
				c.loseAnswer = 1
				cancel()
			}
		}
	})
	if err != nil || !killed {
		t.Fatalf("the second pod: %v, killed %v", err, killed)
	}
	c.afterCommit = nil

	// and one that is left alone to the end
	remaining = int64(n)
	for _, at := range c.recorded {
		remaining -= at
	}
	if err := pod(t, opts, topic, c, Start{Where: Earliest}, remaining, nil); err != nil {
		t.Fatal(err)
	}
	got := c.positions(t)
	if len(got) != n {
		t.Fatalf("%d rows in the datasource, %d messages in the topic", len(got), n)
	}
	for p := 0; p < 3; p++ {
		for o := 0; o < n/3; o++ {
			if k := got[[2]int64{int64(p), int64(o)}]; k != 1 {
				t.Fatalf("partition %d offset %d is in the datasource %d times", p, o, k)
			}
		}
		if c.recorded[int32(p)] != n/3 {
			t.Errorf("partition %d is recorded at %d", p, c.recorded[int32(p)])
		}
	}

	// the group says where the datasource is, for the tools that show a lag
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	offsets, err := kadm.NewClient(cl).FetchOffsets(context.Background(), "tabularia-test-"+topic)
	if err != nil {
		t.Fatal(err)
	}
	for p := int32(0); p < 3; p++ {
		if o, ok := offsets.Lookup(topic, p); !ok || o.At != n/3 {
			t.Errorf("the group has partition %d at %d (%v)", p, o.At, ok)
		}
	}
}

func TestANewConsumerStartsWhereItIsTold(t *testing.T) {
	opts := broker(t)
	topic := filled(t, opts, 2, 100)
	// from now on: what was there is not read
	c := newCatalog()
	src := &Kafka{Topic: topic, Start: Start{Where: Latest}, Opts: opts}
	defer src.Close()
	at, err := src.Positions(context.Background(), nil)
	if err != nil || at[0] != 50 || at[1] != 50 {
		t.Fatalf("from now: %v %v", at, err)
	}
	// from the oldest: everything; a partition already recorded stays where it is recorded
	older := &Kafka{Topic: topic, Start: Start{Where: Earliest}, Opts: opts}
	defer older.Close()
	if at, err := older.Positions(context.Background(), map[int32]int64{1: 37}); err != nil || at[0] != 0 || at[1] != 37 {
		t.Fatalf("from the oldest: %v %v", at, err)
	}
	// from a moment in the future: nothing of what is there
	later := &Kafka{Topic: topic, Start: Start{Where: AtTime, At: time.Now().Add(time.Hour)}, Opts: opts}
	defer later.Close()
	if at, err := later.Positions(context.Background(), nil); err != nil || at[0] != 50 || at[1] != 50 {
		t.Fatalf("from a moment after everything: %v %v", at, err)
	}
	// a topic that is not there is said as that
	if _, err := (&Kafka{Topic: topic + "-nope", Opts: opts}).Positions(context.Background(), nil); err == nil {
		t.Errorf("a topic that is not on the broker gave positions")
	}
	// new messages reach a consumer that started from now
	cl, _ := kgo.NewClient(append(opts, kgo.RecordPartitioner(kgo.ManualPartitioner()))...)
	defer cl.Close()
	c.recorded = map[int32]int64{0: 50, 1: 50}
	produce(t, cl, topic, 2, 100, 40)
	if err := pod(t, opts, topic, c, Start{Where: Latest}, 40, nil); err != nil {
		t.Fatal(err)
	}
	if got := c.positions(t); len(got) != 40 || got[[2]int64{0, 49}] != 0 || got[[2]int64{0, 50}] != 1 {
		t.Errorf("a consumer from now read %d rows", len(got))
	}
}
