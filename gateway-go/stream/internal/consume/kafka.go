package consume

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/JumpAsAService/Tabularia/gateway-go/stream/internal/rows"
)

// Where a partition with no recorded offset starts.
const (
	Earliest = "earliest" // the oldest message the broker still keeps
	Latest   = "latest"   // only what arrives from now on
	AtTime   = "time"     // the first message at or after a moment
)

// Start is where a new consumer starts a partition.
type Start struct {
	Where string
	At    time.Time
}

// Kafka is a topic of a broker that speaks the Kafka protocol, as the loop's Source. The
// partitions are assigned by hand at exact offsets: the consumer's position is the gateway's,
// not a group's, and no group rebalances it.
type Kafka struct {
	Topic string
	Start Start
	Group string    // the group the datasource's offsets are written to, for tools; "" for none
	Opts  []kgo.Opt // the brokers, and how to reach them (TLS, SASL)

	// the admin client is used by the loop and by the report's lag, from two goroutines
	mu         sync.Mutex
	admin      *kgo.Client
	reader     *kgo.Client
	partitions int
}

// pollWait is how long a Poll waits for messages before it answers with none.
const pollWait = time.Second

// pollRecords are the most messages a Poll hands over.
const pollRecords = 5000

func (k *Kafka) adm() (*kadm.Client, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.admin == nil {
		cl, err := kgo.NewClient(k.Opts...)
		if err != nil {
			return nil, err
		}
		k.admin = cl
	}
	return kadm.NewClient(k.admin), nil
}

func (k *Kafka) partitionsNow(ctx context.Context, adm *kadm.Client) ([]int32, error) {
	topics, err := adm.ListTopics(ctx, k.Topic)
	if err != nil {
		return nil, err
	}
	detail, ok := topics[k.Topic]
	if !ok {
		return nil, fmt.Errorf("the topic %s is not on the broker", k.Topic)
	}
	if detail.Err != nil {
		return nil, fmt.Errorf("the topic %s: %w", k.Topic, detail.Err)
	}
	out := make([]int32, 0, len(detail.Partitions))
	for p := range detail.Partitions {
		out = append(out, p)
	}
	return out, nil
}

// Positions implements Source.
func (k *Kafka) Positions(ctx context.Context, recorded map[int32]int64) (map[int32]int64, error) {
	adm, err := k.adm()
	if err != nil {
		return nil, err
	}
	partitions, err := k.partitionsNow(ctx, adm)
	if err != nil {
		return nil, err
	}
	out := map[int32]int64{}
	var fresh []int32
	for _, p := range partitions {
		if at, ok := recorded[p]; ok {
			out[p] = at
		} else {
			fresh = append(fresh, p)
		}
	}
	if len(fresh) > 0 {
		var listed kadm.ListedOffsets
		switch k.Start.Where {
		case Latest:
			listed, err = adm.ListEndOffsets(ctx, k.Topic)
		case AtTime:
			listed, err = adm.ListOffsetsAfterMilli(ctx, k.Start.At.UnixMilli(), k.Topic)
		default:
			listed, err = adm.ListStartOffsets(ctx, k.Topic)
		}
		if err != nil {
			return nil, err
		}
		for _, p := range fresh {
			o, ok := listed.Lookup(k.Topic, p)
			if !ok || o.Err != nil {
				return nil, fmt.Errorf("partition %d of %s: where it starts could not be read: %v", p, k.Topic, errors.Join(o.Err))
			}
			out[p] = o.Offset
		}
	}
	k.partitions = len(partitions)
	return out, nil
}

// Assign implements Source: a reader of its own, at exactly these offsets.
func (k *Kafka) Assign(_ context.Context, positions map[int32]int64) error {
	if k.reader != nil {
		k.reader.Close()
		k.reader = nil
	}
	at := map[int32]kgo.Offset{}
	for p, o := range positions {
		at[p] = kgo.NewOffset().At(o)
	}
	// an offset the broker no longer keeps (its messages went with the topic's retention) is
	// read from the oldest it has: the batch still says the offset it starts at
	opts := append([]kgo.Opt{}, k.Opts...)
	opts = append(opts, kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{k.Topic: at}),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()), kgo.FetchMaxBytes(16<<20), kgo.FetchMaxPartitionBytes(4<<20))
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return err
	}
	k.reader = cl
	return nil
}

// Poll implements Source.
func (k *Kafka) Poll(ctx context.Context) ([]rows.Message, error) {
	if k.reader == nil {
		return nil, errors.New("the topic is read before its partitions are assigned")
	}
	pctx, cancel := context.WithTimeout(ctx, pollWait)
	defer cancel()
	fetches := k.reader.PollRecords(pctx, pollRecords)
	for _, e := range fetches.Errors() {
		if errors.Is(e.Err, context.DeadlineExceeded) || errors.Is(e.Err, context.Canceled) {
			continue // nothing came in the wait
		}
		return nil, fmt.Errorf("partition %d of %s: %w", e.Partition, e.Topic, e.Err)
	}
	var out []rows.Message
	fetches.EachRecord(func(r *kgo.Record) {
		out = append(out, rows.Message{Partition: r.Partition, Offset: r.Offset, Timestamp: r.Timestamp, Key: r.Key, Value: r.Value})
	})
	return out, nil
}

// Changed implements Source.
func (k *Kafka) Changed(ctx context.Context) (bool, error) {
	adm, err := k.adm()
	if err != nil {
		return false, err
	}
	partitions, err := k.partitionsNow(ctx, adm)
	if err != nil {
		return false, err
	}
	return len(partitions) != k.partitions, nil
}

// Committed implements Source.
func (k *Kafka) Committed(ctx context.Context, offsets map[int32]int64) error {
	if k.Group == "" {
		return nil
	}
	adm, err := k.adm()
	if err != nil {
		return err
	}
	var os kadm.Offsets
	for p, o := range offsets {
		os.Add(kadm.Offset{Topic: k.Topic, Partition: p, At: o, LeaderEpoch: -1})
	}
	_, err = adm.CommitOffsets(ctx, k.Group, os)
	return err
}

// Lag is, for every partition of the topic, how many messages the broker keeps past `at` (a
// partition not in `at` is behind by all it has): for the report, never for reading.
func (k *Kafka) Lag(ctx context.Context, at map[int32]int64) (map[int32]int64, error) {
	adm, err := k.adm()
	if err != nil {
		return nil, err
	}
	starts, err := adm.ListStartOffsets(ctx, k.Topic)
	if err != nil {
		return nil, err
	}
	ends, err := adm.ListEndOffsets(ctx, k.Topic)
	if err != nil {
		return nil, err
	}
	out := map[int32]int64{}
	ends.Each(func(o kadm.ListedOffset) {
		if o.Topic != k.Topic || o.Err != nil {
			return
		}
		from, ok := at[o.Partition]
		if !ok {
			if s, found := starts.Lookup(k.Topic, o.Partition); found && s.Err == nil {
				from = s.Offset
			}
		}
		out[o.Partition] = max(o.Offset-from, 0)
	})
	return out, nil
}

// Close ends the connections to the broker; a second Close does nothing.
func (k *Kafka) Close() {
	if k.reader != nil {
		k.reader.Close()
		k.reader = nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.admin != nil {
		k.admin.Close()
		k.admin = nil
	}
}
