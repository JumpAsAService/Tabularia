package streams

// The pod's configuration and its report (docs/specs/stream-consumers.md, «Piece 3»): what a
// pod reads with (the topic, the columns, its batch, where a new partition starts, how the
// brokers are reached) and what it says of itself every half minute, whose answer is its poll.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kafkaconn"
)

// Settings are a consumer's own, read leniently from stream_consumers.settings: a value missing
// or out of bounds takes its default.
type Settings struct {
	BatchRows    int64
	BatchSeconds int64
	Start        string
	StartAt      *time.Time
	// the newest small parts are merged when there are MergeParts of them, each under
	// MergeBelowMB (docs/specs/stream-compaction.md): the gateway's, not the pod's
	MergeParts   int64
	MergeBelowMB int64
}

// The bounds and defaults of a consumer's settings.
const (
	DefaultBatchRows    = 100_000
	MaxBatchRows        = 1_000_000
	DefaultBatchSeconds = 60
	MinBatchSeconds     = 5
	MaxBatchSeconds     = 3600
	DefaultMergeParts   = 12
	MinMergeParts       = 2
	MaxMergeParts       = 60
	DefaultMergeBelowMB = 128
	MaxMergeBelowMB     = 1024
)

// Where a partition with no recorded offset starts.
const (
	StartEarliest = "earliest"
	StartLatest   = "latest"
	StartTime     = "time"
)

// ParseSettings reads the stored settings.
func ParseSettings(raw string) Settings {
	s := Settings{BatchRows: DefaultBatchRows, BatchSeconds: DefaultBatchSeconds, Start: StartEarliest,
		MergeParts: DefaultMergeParts, MergeBelowMB: DefaultMergeBelowMB}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return s
	}
	whole := func(key string, lo, hi int64) (int64, bool) {
		f, ok := m[key].(float64)
		if !ok || f != float64(int64(f)) || int64(f) < lo || int64(f) > hi {
			return 0, false
		}
		return int64(f), true
	}
	if n, ok := whole("batch_rows", 1, MaxBatchRows); ok {
		s.BatchRows = n
	}
	if n, ok := whole("batch_seconds", MinBatchSeconds, MaxBatchSeconds); ok {
		s.BatchSeconds = n
	}
	if n, ok := whole("merge_parts", MinMergeParts, MaxMergeParts); ok {
		s.MergeParts = n
	}
	if n, ok := whole("merge_below_mb", 1, MaxMergeBelowMB); ok {
		s.MergeBelowMB = n
	}
	switch v, _ := m["start"].(string); v {
	case StartLatest:
		s.Start = StartLatest
	case StartTime:
		if at, ok := m["start_at"].(string); ok {
			if t, err := time.Parse(time.RFC3339Nano, at); err == nil {
				t = t.UTC()
				s.Start, s.StartAt = StartTime, &t
			}
		}
	}
	return s
}

// PodConnection is how the pod reaches the brokers: the connection's options, never its
// password (the pod has it from its Secret).
type PodConnection struct {
	Servers   []string `json:"servers"`
	Security  string   `json:"security"`
	Mechanism string   `json:"mechanism"`
	Username  string   `json:"username"`
	VerifyTLS bool     `json:"verify_tls"`
	CACert    string   `json:"ca_cert"`
}

// PodBatch is when the pod closes a batch.
type PodBatch struct {
	Rows    int64 `json:"rows"`
	Seconds int64 `json:"seconds"`
}

// PodStart is where a partition with no recorded offset starts.
type PodStart struct {
	Where string     `json:"where"`
	At    *time.Time `json:"at"`
}

// PodConfig is GET /internal/stream-consumers/{id}/config.
type PodConfig struct {
	State      string          `json:"state"`
	Revision   string          `json:"revision"`
	Topic      string          `json:"topic"`
	Format     string          `json:"format"`
	Columns    json.RawMessage `json:"columns"`
	Batch      PodBatch        `json:"batch"`
	Start      PodStart        `json:"start"`
	Group      string          `json:"group"`
	Connection PodConnection   `json:"connection"`
	Offsets    map[int32]int64 `json:"offsets"`
}

// GroupOf is the broker's group a consumer's offsets are written to, for the tools that show a lag.
func GroupOf(id int64) string { return "tabularia-stream-" + strconv.FormatInt(id, 10) }

// ErrNotKafka is a consumer whose connection is not of the kind kafka.
var ErrNotKafka = errors.New("the consumer's connection is not a Kafka connection")

// ErrColumns is a consumer whose stored columns are not a list.
var ErrColumns = errors.New("the consumer's columns are not a list")

// ConfigOf is the pod's configuration of the consumer `id`; nil when there is no consumer.
func ConfigOf(ctx context.Context, q Querier, id int64) (*PodConfig, error) {
	var (
		c                         PodConfig
		columns, settings         string
		dbType, host, user, extra string
	)
	err := q.QueryRow(ctx, `SELECT s.state, s.topic, s.format, s.columns, s.settings,
		       c.db_type, c.host, c.username, c.extra
		  FROM stream_consumers s JOIN connections c ON c.id = s.connection_id
		 WHERE s.id = $1`, id).Scan(&c.State, &c.Topic, &c.Format, &columns, &settings, &dbType, &host, &user, &extra)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if dbType != "kafka" {
		return nil, ErrNotKafka
	}
	var list []json.RawMessage
	if json.Unmarshal([]byte(columns), &list) != nil {
		return nil, ErrColumns
	}
	c.Columns = json.RawMessage(columns)
	s := ParseSettings(settings)
	c.Batch = PodBatch{Rows: s.BatchRows, Seconds: s.BatchSeconds}
	c.Start = PodStart{Where: s.Start, At: s.StartAt}
	c.Group = GroupOf(id)
	o := kafkaconn.ParseOptions(host, extra)
	c.Connection = PodConnection{Servers: o.Servers, Security: o.Security, Mechanism: o.Mechanism,
		VerifyTLS: o.VerifyTLS, CACert: o.CACert}
	if o.SASL() {
		c.Connection.Username = user
	}
	if c.Connection.Servers == nil {
		c.Connection.Servers = []string{}
	}
	c.Revision, err = revisionOf(c)
	if err != nil {
		return nil, err
	}
	if c.Offsets, err = Offsets(ctx, q, id); err != nil {
		return nil, err
	}
	return &c, nil
}

// revisionOf is the sha-256 of what the pod reads with: everything but the state, the offsets
// and the revision itself.
func revisionOf(c PodConfig) (string, error) {
	c.State, c.Revision, c.Offsets = "", "", nil
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// The bounds of a report.
const (
	ReportMaxBytes      = 1 << 20
	ReportMaxText       = 2000
	ReportMaxPartitions = 10_000
)

// Doings are what a pod may say it is doing.
var Doings = []string{"starting", "reading", "committing", "waiting", "stopped", "paused"}

// ReportStopped is the message the pod stopped at.
type ReportStopped struct {
	Partition int32  `json:"partition"`
	Offset    int64  `json:"offset"`
	Reason    string `json:"reason"`
}

// Report is what a pod says of itself.
type Report struct {
	Doing       string          `json:"doing"`
	Waiting     string          `json:"waiting"`
	Error       string          `json:"error"`
	Stopped     *ReportStopped  `json:"stopped"`
	Lag         map[int32]int64 `json:"lag"`
	Batches     int64           `json:"batches"`
	Rows        int64           `json:"rows"`
	Rejected    int64           `json:"rejected"` // the messages set aside since it started
	LastBatchAt *time.Time      `json:"last_batch_at"`
	Pod         string          `json:"pod"`
	Version     string          `json:"version"`
	StartedAt   *time.Time      `json:"started_at"`
	Revision    string          `json:"revision"`
}

// Check says what is wrong with a report, "" when nothing; the texts too long are cut.
func (r *Report) Check() string {
	known := false
	for _, d := range Doings {
		known = known || r.Doing == d
	}
	if !known {
		return "doing is one of " + strings.Join(Doings, ", ")
	}
	if len(r.Lag) > ReportMaxPartitions {
		return fmt.Sprintf("a report holds the lag of at most %d partitions", ReportMaxPartitions)
	}
	if r.Batches < 0 || r.Rows < 0 || r.Rejected < 0 {
		return "batches, rows and rejected are not negative"
	}
	for _, s := range []*string{&r.Waiting, &r.Error, &r.Pod, &r.Version, &r.Revision} {
		*s = cutText(*s)
	}
	if r.Stopped != nil {
		r.Stopped.Reason = cutText(r.Stopped.Reason)
	}
	return ""
}

// cutText keeps the first ReportMaxText characters, whole.
func cutText(s string) string {
	if utf8.RuneCountInString(s) <= ReportMaxText {
		return s
	}
	return string([]rune(s)[:ReportMaxText])
}

// Polled is the answer to a report: the pod's poll as well.
type Polled struct {
	State    string `json:"state"`
	Revision string `json:"revision"`
}

// SaveReport keeps the pod's report (checked) in stream_status and answers with the consumer's
// state and revision now; nil when there is no consumer. A consumer the pod cannot read with
// (ErrNotKafka, ErrColumns) has its report kept too, so that its page says why, and is answered
// with no revision: the pod asks for its configuration, and is told why again.
func SaveReport(ctx context.Context, q Querier, id int64, r Report, now time.Time) (*Polled, error) {
	var polled *Polled
	c, err := ConfigOf(ctx, q, id)
	switch {
	case errors.Is(err, ErrNotKafka), errors.Is(err, ErrColumns):
		consumer, err := Get(ctx, q, id)
		if err != nil || consumer == nil {
			return nil, err
		}
		polled = &Polled{State: consumer.State}
	case err != nil || c == nil:
		return nil, err
	default:
		polled = &Polled{State: c.State, Revision: c.Revision}
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if _, err := q.Exec(ctx, `INSERT INTO stream_status (consumer_id, report, reported_at) VALUES ($1, $2, $3)
		ON CONFLICT (consumer_id) DO UPDATE SET report = EXCLUDED.report, reported_at = EXCLUDED.reported_at`,
		id, string(raw), now.UTC()); err != nil {
		return nil, err
	}
	// only a consumer that is on fails: the last report of a pod being stopped, or a consumer's
	// that cannot read with its configuration (said on its page), is no failure of a run
	if polled.State == Active && polled.Revision != "" {
		if err := NoteHealth(ctx, q, id, SourcePod, r.Failing(), r.Working(), now); err != nil {
			return nil, err
		}
	}
	return polled, nil
}
