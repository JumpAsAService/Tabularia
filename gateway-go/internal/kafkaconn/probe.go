package kafkaconn

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The three actions on a connection, each within its time: a person is waiting.
const (
	TestTimeout   = 10 * time.Second
	SampleTimeout = 5 * time.Second
	// MaxTopics is how many topics a list holds at most.
	MaxTopics = 5000
	// MaxSample is how many messages a sample holds at most.
	MaxSample = 50
	// MaxKey and MaxValue are how much of a message's key and value a sample shows.
	MaxKey   = 1 << 10
	MaxValue = 64 << 10
)

// Failure is why an action did not go through: a code the pages translate, and the words of the
// error (the broker's, or the network's), which never hold the secret.
type Failure struct {
	// Code is unreachable, refused, timeout, tls, auth, topic
	Code   string
	Detail string
}

func (f *Failure) Error() string { return f.Code + ": " + f.Detail }

// conn is a client of the connection's brokers, with what its dials said.
type conn struct {
	options Options
	sasl    bool
	cl      *kgo.Client
	adm     *kadm.Client
	mu      sync.Mutex
	dial    error // the first failed dial or handshake, for a failure the request only times out on
	// connected says a connection to a broker was made and initialised (its ApiVersions answered,
	// and its SASL done when asked)
	connected bool
}

// OnBrokerConnect keeps the first error of a connection to a broker (franz-go's hook).
func (c *conn) OnBrokerConnect(_ kgo.BrokerMetadata, _ time.Duration, _ net.Conn, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.connected = true
		return
	}
	if c.dial == nil {
		c.dial = err
	}
}

func open(o Options, username, password string, more ...kgo.Opt) (*conn, *Failure) {
	opts, err := o.ClientOpts(username, password)
	if err != nil {
		return nil, &Failure{Code: "tls", Detail: err.Error()}
	}
	c := &conn{options: o, sasl: o.SASL()}
	cl, err := kgo.NewClient(append(append(opts, kgo.WithHooks(c)), more...)...)
	if err != nil {
		return nil, &Failure{Code: "unreachable", Detail: err.Error()}
	}
	c.cl, c.adm = cl, kadm.NewClient(cl)
	return c, nil
}

func (c *conn) close() { c.cl.Close() }

// failure says why a request failed: what the dial said first when the request only timed out
// or was refused for its connection.
func (c *conn) failure(err error) *Failure {
	c.mu.Lock()
	dial := c.dial
	c.mu.Unlock()
	if dial != nil && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || isConnection(err)) {
		err = dial
	}
	f := Classify(err)
	if f.Code == "tls" && c.sasl && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET)) {
		// A broker closes the connection when SASL fails, often without a word: the same EOF as a
		// TLS that does not match. Asked again without SASL, a broker that answers the protocol's
		// first request (ApiVersions, which needs no authentication) says the way there is right
		// and the credentials are not.
		if c.answersWithoutSASL() {
			return &Failure{Code: "auth", Detail: "the broker closed the connection when the client authenticated: check the user, the password and the mechanism"}
		}
	}
	return f
}

// answersWithoutSASL says whether a client of the same options without SASL gets a connection
// made: dialled, TLS done when asked, its first request (ApiVersions, which a broker answers
// before any authentication) answered. Whatever the broker then does with the next request, the
// way to it is right. (A broker answers one ApiVersions before SASL and closes at a second one:
// the connection's own is the one looked at.)
func (c *conn) answersWithoutSASL() bool {
	o := c.options
	o.Security = map[string]string{"sasl_plaintext": "plaintext", "sasl_tls": "tls"}[o.Security]
	probe, f := open(o, "", "")
	if f != nil {
		return false
	}
	defer probe.close()
	ctx, cancel := context.WithTimeout(context.Background(), DialTimeout+time.Second)
	defer cancel()
	_, _ = probe.cl.Request(ctx, kmsg.NewPtrMetadataRequest())
	probe.mu.Lock()
	defer probe.mu.Unlock()
	return probe.connected
}

func isConnection(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		strings.Contains(err.Error(), "unable to dial")
}

// Classify gives an error its code. The words are the error's own.
func Classify(err error) *Failure {
	if err == nil {
		return nil
	}
	detail := err.Error()
	var unknown x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	var verify *tls.CertificateVerificationError
	var handshake *HandshakeError
	if errors.As(err, &handshake) && (errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) ||
		strings.Contains(detail, "timeout")) {
		return &Failure{Code: "tls", Detail: "the broker did not complete a TLS handshake: check whether it expects TLS on that port (" + detail + ")"}
	}
	switch {
	case errors.As(err, &handshake):
		return &Failure{Code: "tls", Detail: detail}
	case errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &invalid), errors.As(err, &record),
		errors.As(err, &alert), errors.As(err, &verify), strings.Contains(detail, "tls:"):
		return &Failure{Code: "tls", Detail: detail}
	case errors.Is(err, kerr.SaslAuthenticationFailed), errors.Is(err, kerr.UnsupportedSaslMechanism),
		errors.Is(err, kerr.IllegalSaslState), errors.Is(err, kerr.TopicAuthorizationFailed),
		errors.Is(err, kerr.ClusterAuthorizationFailed), strings.Contains(strings.ToLower(detail), "sasl"):
		return &Failure{Code: "auth", Detail: detail}
	case errors.Is(err, errForbiddenAddress):
		return &Failure{Code: "unreachable", Detail: errForbiddenAddress.Error()}
	case errors.Is(err, syscall.ECONNREFUSED):
		return &Failure{Code: "refused", Detail: detail}
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		// a broker that closes at once: most often TLS spoken to a plain listener, or the reverse
		return &Failure{Code: "tls", Detail: "the broker closed the connection at once: check whether it expects TLS (" + detail + ")"}
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return &Failure{Code: "timeout", Detail: "the brokers did not answer in time"}
	case errors.Is(err, kerr.UnknownTopicOrPartition):
		return &Failure{Code: "topic", Detail: detail}
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return &Failure{Code: "unreachable", Detail: detail}
	}
	return &Failure{Code: "unreachable", Detail: detail}
}

// Tested is what a test found.
type Tested struct {
	Brokers   int    `json:"brokers"`
	ClusterID string `json:"cluster_id"`
	Topics    int    `json:"topics"`
}

// Test connects and reads the cluster's metadata.
func Test(ctx context.Context, o Options, username, password string) (*Tested, *Failure) {
	ctx, cancel := context.WithTimeout(ctx, TestTimeout)
	defer cancel()
	c, f := open(o, username, password)
	if f != nil {
		return nil, f
	}
	defer c.close()
	m, err := c.adm.BrokerMetadata(ctx)
	if err != nil {
		return nil, c.failure(err)
	}
	topics, err := c.adm.ListTopics(ctx)
	if err != nil {
		return nil, c.failure(err)
	}
	return &Tested{Brokers: len(m.Brokers), ClusterID: m.Cluster, Topics: len(topics.Names())}, nil
}

// Topic is a topic of the connection's.
type Topic struct {
	Name       string `json:"name"`
	Partitions int    `json:"partitions"`
}

// Internal says whether a topic is the cluster's own: the offsets, the registry's schemas…
func Internal(name string) bool { return strings.HasPrefix(name, "__") || name == "_schemas" }

// Topics lists the topics, by name; the cluster's own only when asked.
func Topics(ctx context.Context, o Options, username, password string, internal bool) ([]Topic, *Failure) {
	ctx, cancel := context.WithTimeout(ctx, TestTimeout)
	defer cancel()
	c, f := open(o, username, password)
	if f != nil {
		return nil, f
	}
	defer c.close()
	list, err := c.adm.ListTopicsWithInternal(ctx)
	if err != nil {
		return nil, c.failure(err)
	}
	out := []Topic{}
	for _, t := range list.Sorted() {
		if t.Err != nil || (!internal && (t.IsInternal || Internal(t.Topic))) {
			continue
		}
		out = append(out, Topic{Name: t.Topic, Partitions: len(t.Partitions)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	if len(out) > MaxTopics {
		out = out[:MaxTopics]
	}
	return out, nil
}

// Message is a message of a sample.
type Message struct {
	Partition int32     `json:"partition"`
	Offset    int64     `json:"offset"`
	Timestamp time.Time `json:"timestamp"`
	Key       *string   `json:"key"`
	Value     string    `json:"value"`
	Truncated bool      `json:"truncated"`
	// JSON says whether the value is a JSON object
	JSON bool `json:"json"`

	raw []byte
}

// Sampled is a sample of a topic.
type Sampled struct {
	Partitions int       `json:"partitions"`
	Messages   []Message `json:"messages"`
	Columns    []Column  `json:"columns"`
	// AnyJSON says whether a message of the sample is a JSON object: none, no column is proposed
	AnyJSON bool `json:"any_json"`
}

// text is a key or a value as text, cut on a character, and whether it was cut.
func text(b []byte, most int) (string, bool) {
	s := strings.ToValidUTF8(string(b), "�")
	if len(s) <= most {
		return s, false
	}
	cut := most
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut], true
}

// Sample reads up to count messages of a topic, from its oldest or its newest, spread over its
// partitions: no consumer group, nothing committed.
func Sample(ctx context.Context, o Options, username, password, topic, from string, count int) (*Sampled, *Failure) {
	if count < 1 {
		count = 1
	}
	if count > MaxSample {
		count = MaxSample
	}
	ctx, cancel := context.WithTimeout(ctx, TestTimeout)
	defer cancel()
	meta, f := open(o, username, password)
	if f != nil {
		return nil, f
	}
	defer meta.close()
	c := meta
	starts, err := c.adm.ListStartOffsets(ctx, topic)
	if err != nil {
		return nil, c.failure(err)
	}
	ends, err := c.adm.ListEndOffsets(ctx, topic)
	if err != nil {
		return nil, c.failure(err)
	}
	if e := starts.Error(); e != nil {
		return nil, c.failure(e)
	}
	if e := ends.Error(); e != nil {
		return nil, c.failure(e)
	}
	type span struct{ start, end int64 }
	spans := map[int32]span{}
	var parts []int32
	starts.Each(func(l kadm.ListedOffset) {
		if l.Topic != topic {
			return
		}
		e, ok := ends.Lookup(topic, l.Partition)
		if !ok {
			return
		}
		spans[l.Partition] = span{l.Offset, e.Offset}
		parts = append(parts, l.Partition)
	})
	if len(parts) == 0 {
		return nil, &Failure{Code: "topic", Detail: "the topic " + topic + " does not exist, or it has no partition"}
	}
	sort.Slice(parts, func(i, j int) bool { return parts[i] < parts[j] })
	// count spread over the partitions that have messages, a message at a time
	want := map[int32]int64{}
	for left, more := count, true; left > 0 && more; {
		more = false
		for _, p := range parts {
			if left == 0 {
				break
			}
			if s := spans[p]; s.end-s.start > want[p] {
				want[p]++
				left--
				more = true
			}
		}
	}
	out := &Sampled{Partitions: len(parts), Messages: []Message{}, Columns: []Column{}}
	consume := map[int32]kgo.Offset{}
	until := map[int32]int64{}
	for p, n := range want {
		s := spans[p]
		at := s.start
		if from == "newest" {
			at = s.end - n
		}
		consume[p] = kgo.NewOffset().At(at)
		until[p] = at + n
	}
	if len(consume) == 0 {
		return out, nil
	}
	// a client of its own reads the chosen partitions from the chosen offsets
	c, f = open(o, username, password, kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: consume}),
		kgo.FetchMaxWait(time.Second), kgo.FetchMaxBytes(16<<20), kgo.FetchMaxPartitionBytes(4<<20))
	if f != nil {
		return nil, f
	}
	defer c.close()
	read, cancelRead := context.WithTimeout(ctx, SampleTimeout)
	defer cancelRead()
	got := map[int32]int64{}
	done := func() bool {
		for p, n := range want {
			if got[p] < n {
				return false
			}
		}
		return true
	}
	for !done() {
		fetches := c.cl.PollFetches(read)
		if read.Err() != nil {
			break // what came within its time is the sample
		}
		var failed error
		fetches.EachError(func(_ string, _ int32, err error) {
			if failed == nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
				failed = err
			}
		})
		if failed != nil {
			return nil, c.failure(failed)
		}
		fetches.EachRecord(func(r *kgo.Record) {
			if r.Offset >= until[r.Partition] || got[r.Partition] >= want[r.Partition] {
				return
			}
			got[r.Partition]++
			m := Message{Partition: r.Partition, Offset: r.Offset, Timestamp: r.Timestamp.UTC(), raw: r.Value}
			if r.Key != nil {
				k, _ := text(r.Key, MaxKey)
				m.Key = &k
			}
			m.Value, m.Truncated = text(r.Value, MaxValue)
			m.JSON = isObject(r.Value)
			out.Messages = append(out.Messages, m)
		})
	}
	sort.Slice(out.Messages, func(i, j int) bool {
		a, b := out.Messages[i], out.Messages[j]
		return a.Partition < b.Partition || (a.Partition == b.Partition && a.Offset < b.Offset)
	})
	values := make([][]byte, 0, len(out.Messages))
	for _, m := range out.Messages {
		values = append(values, m.raw)
	}
	out.Columns, out.AnyJSON = Propose(values)
	return out, nil
}
