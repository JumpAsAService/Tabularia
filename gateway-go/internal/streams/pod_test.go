package streams

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The pod's configuration and report on the real schema. What is defended: the pod reads its
// connection as a test of it does, never its password; the revision moves with what the pod
// reads with and with nothing else; a report is checked, kept, and answered with the poll.

func TestASettingOutOfBoundsTakesItsDefault(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)
	cases := []struct {
		raw  string
		want Settings
	}{
		{``, Settings{BatchRows: 100_000, BatchSeconds: 60, Start: StartEarliest}},
		{`{"batch_rows": 5000, "batch_seconds": 10, "start": "latest"}`, Settings{BatchRows: 5000, BatchSeconds: 10, Start: StartLatest}},
		{`{"batch_rows": 0, "batch_seconds": 4, "start": "sometime"}`, Settings{BatchRows: 100_000, BatchSeconds: 60, Start: StartEarliest}},
		{`{"batch_rows": 1000001, "batch_seconds": 3601}`, Settings{BatchRows: 100_000, BatchSeconds: 60, Start: StartEarliest}},
		{`{"batch_rows": 12.5, "batch_seconds": "30"}`, Settings{BatchRows: 100_000, BatchSeconds: 60, Start: StartEarliest}},
		{`{"start": "time", "start_at": "2026-12-01T09:30:00+01:00"}`, Settings{BatchRows: 100_000, BatchSeconds: 60, Start: StartTime, StartAt: &at}},
		{`{"start": "time"}`, Settings{BatchRows: 100_000, BatchSeconds: 60, Start: StartEarliest}},
		{`{"start": "time", "start_at": "yesterday"}`, Settings{BatchRows: 100_000, BatchSeconds: 60, Start: StartEarliest}},
	}
	for _, c := range cases {
		got := ParseSettings(c.raw)
		same := got.BatchRows == c.want.BatchRows && got.BatchSeconds == c.want.BatchSeconds && got.Start == c.want.Start &&
			(got.StartAt == nil) == (c.want.StartAt == nil) && (got.StartAt == nil || got.StartAt.Equal(*c.want.StartAt))
		if !same {
			t.Errorf("%s: %+v, want %+v", c.raw, got, c.want)
		}
	}
}

func (w *world) config() *PodConfig {
	w.t.Helper()
	c, err := ConfigOf(w.ctx, w.tx, w.consumer)
	if err != nil || c == nil {
		w.t.Fatalf("config: %v %v", c, err)
	}
	return c
}

func TestThePodReadsItsConnectionAsATestDoesWithoutItsPassword(t *testing.T) {
	w := newWorld(t)
	w.exec(`UPDATE connections SET host = 'b1:9093, b2:9093', username = 'app', password_encrypted = 'gAAAA-not-a-real-token',
		extra = '{"security": "sasl_tls", "mechanism": "SCRAM-SHA-512", "verify_tls": true, "ca_cert": "-----BEGIN CERTIFICATE-----"}' WHERE id = $1`, w.conn)
	w.exec(`UPDATE stream_consumers SET columns = '[{"name": "id", "type": "integer", "path": "id"}]',
		settings = '{"batch_rows": 500, "batch_seconds": 15, "start": "latest"}' WHERE id = $1`, w.consumer)
	w.exec(`INSERT INTO stream_offsets (consumer_id, partition, next_offset, updated_at) VALUES ($1, 0, 120, now()), ($1, 2, 7, now())`, w.consumer)
	c := w.config()
	if c.State != Active || c.Topic != "orders" || c.Format != "json" || c.Group != GroupOf(w.consumer) {
		t.Fatalf("%+v", c)
	}
	if c.Batch != (PodBatch{Rows: 500, Seconds: 15}) || c.Start.Where != StartLatest || c.Start.At != nil {
		t.Fatalf("%+v %+v", c.Batch, c.Start)
	}
	want := PodConnection{Servers: []string{"b1:9093", "b2:9093"}, Security: "sasl_tls", Mechanism: "SCRAM-SHA-512", Username: "app",
		VerifyTLS: true, CACert: "-----BEGIN CERTIFICATE-----"}
	if got := c.Connection; strings.Join(got.Servers, ",") != strings.Join(want.Servers, ",") || got.Security != want.Security ||
		got.Mechanism != want.Mechanism || got.Username != want.Username || got.VerifyTLS != want.VerifyTLS || got.CACert != want.CACert {
		t.Fatalf("%+v", got)
	}
	if len(c.Offsets) != 2 || c.Offsets[0] != 120 || c.Offsets[2] != 7 {
		t.Fatalf("%v", c.Offsets)
	}
	raw, _ := json.Marshal(c)
	if strings.Contains(string(raw), "gAAAA") || strings.Contains(string(raw), "password") {
		t.Fatalf("the secret reached the pod's configuration: %s", raw)
	}
	// without SASL the user is nobody's business
	w.exec(`UPDATE connections SET extra = '{"security": "tls"}' WHERE id = $1`, w.conn)
	if c := w.config(); c.Connection.Username != "" || c.Connection.Security != "tls" {
		t.Fatalf("%+v", c.Connection)
	}
}

func TestTheRevisionMovesWithWhatThePodReadsWithAndNothingElse(t *testing.T) {
	w := newWorld(t)
	first := w.config().Revision
	if len(first) != 64 {
		t.Fatalf("%q", first)
	}
	// the state and the offsets: the same revision
	w.exec(`UPDATE stream_consumers SET state = 'paused' WHERE id = $1`, w.consumer)
	w.exec(`INSERT INTO stream_offsets (consumer_id, partition, next_offset, updated_at) VALUES ($1, 0, 9, now())`, w.consumer)
	if got := w.config().Revision; got != first {
		t.Fatal("the state or the offsets moved the revision")
	}
	seen := map[string]string{first: "first"}
	for what, sql := range map[string]string{
		"columns":  `UPDATE stream_consumers SET columns = '[{"name": "n", "type": "number", "path": "n"}]' WHERE id = $1`,
		"settings": `UPDATE stream_consumers SET settings = '{"batch_seconds": 30}' WHERE id = $1`,
		"topic":    `UPDATE stream_consumers SET topic = 'payments' WHERE id = $1`,
		"servers":  `UPDATE connections SET host = 'other:9092' WHERE id = (SELECT connection_id FROM stream_consumers WHERE id = $1)`,
	} {
		w.exec(sql, w.consumer)
		got := w.config().Revision
		if before, ok := seen[got]; ok {
			t.Fatalf("%s did not move the revision (the same as after %s)", what, before)
		}
		seen[got] = what
	}
}

func TestAConsumerThePodCannotReadWithSaysSo(t *testing.T) {
	w := newWorld(t)
	if c, err := ConfigOf(w.ctx, w.tx, w.consumer+1_000_000); c != nil || err != nil {
		t.Fatalf("no such consumer: %v %v", c, err)
	}
	w.exec(`UPDATE stream_consumers SET columns = '{"id": "integer"}' WHERE id = $1`, w.consumer)
	if _, err := ConfigOf(w.ctx, w.tx, w.consumer); err != ErrColumns {
		t.Fatalf("columns that are not a list: %v", err)
	}
	w.exec(`UPDATE stream_consumers SET columns = '[]' WHERE id = $1`, w.consumer)
	w.exec(`UPDATE connections SET db_type = 'postgresql' WHERE id = $1`, w.conn)
	if _, err := ConfigOf(w.ctx, w.tx, w.consumer); err != ErrNotKafka {
		t.Fatalf("a connection that is not kafka: %v", err)
	}
}

func TestAReportIsCheckedAndItsTextsCut(t *testing.T) {
	for _, r := range []Report{{Doing: "dancing"}, {Doing: ""}, {Doing: "reading", Rows: -1}} {
		if r.Check() == "" {
			t.Errorf("%+v passed", r)
		}
	}
	many := Report{Doing: "reading", Lag: map[int32]int64{}}
	for p := range int32(ReportMaxPartitions + 1) {
		many.Lag[p] = 1
	}
	if many.Check() == "" {
		t.Error("the lag of too many partitions passed")
	}
	long := strings.Repeat("è", ReportMaxText+10)
	r := Report{Doing: "stopped", Error: long, Stopped: &ReportStopped{Partition: 1, Offset: 2, Reason: long}}
	if wrong := r.Check(); wrong != "" {
		t.Fatal(wrong)
	}
	if len([]rune(r.Error)) != ReportMaxText || len([]rune(r.Stopped.Reason)) != ReportMaxText {
		t.Fatalf("%d %d", len([]rune(r.Error)), len([]rune(r.Stopped.Reason)))
	}
}

func TestAReportIsKeptAndAnsweredWithThePoll(t *testing.T) {
	w := newWorld(t)
	// a commit's totals are there already: a report does not touch them
	w.exec(`INSERT INTO stream_status (consumer_id, batches, rows) VALUES ($1, 3, 300)`, w.consumer)
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	r := Report{Doing: "reading", Lag: map[int32]int64{0: 12, 1: 0}, Batches: 1, Rows: 40, Pod: "consumer-7-abc", Version: "dev"}
	polled, err := SaveReport(w.ctx, w.tx, w.consumer, r, now)
	if err != nil || polled == nil {
		t.Fatalf("%v %v", polled, err)
	}
	if polled.State != Active || polled.Revision != w.config().Revision {
		t.Fatalf("%+v", polled)
	}
	var kept string
	var at time.Time
	var batches, rows int64
	if err := w.tx.QueryRow(w.ctx, `SELECT report, reported_at, batches, rows FROM stream_status WHERE consumer_id = $1`, w.consumer).
		Scan(&kept, &at, &batches, &rows); err != nil {
		t.Fatal(err)
	}
	var back Report
	if json.Unmarshal([]byte(kept), &back) != nil || back.Doing != "reading" || back.Lag[0] != 12 || back.Pod != "consumer-7-abc" {
		t.Fatalf("%s", kept)
	}
	if !at.Equal(now) || batches != 3 || rows != 300 {
		t.Fatalf("%v %d %d", at, batches, rows)
	}
	// the next replaces it; a paused consumer is answered so
	w.exec(`UPDATE stream_consumers SET state = 'paused' WHERE id = $1`, w.consumer)
	polled, err = SaveReport(w.ctx, w.tx, w.consumer, Report{Doing: "paused"}, now.Add(time.Minute))
	if err != nil || polled.State != Paused {
		t.Fatalf("%v %v", polled, err)
	}
	if n := w.one(`SELECT count(*) FROM stream_status WHERE consumer_id = $1 AND report LIKE '%"paused"%'`, w.consumer); n != 1 {
		t.Fatalf("%d", n)
	}
	// a consumer the pod cannot read with: its report is kept, answered with no revision
	w.exec(`UPDATE stream_consumers SET columns = '{}' WHERE id = $1`, w.consumer)
	polled, err = SaveReport(w.ctx, w.tx, w.consumer, Report{Doing: "stopped", Error: "the consumer's columns are not a list"}, now.Add(2*time.Minute))
	if err != nil || polled.State != Paused || polled.Revision != "" {
		t.Fatalf("%+v %v", polled, err)
	}
	if n := w.one(`SELECT count(*) FROM stream_status WHERE consumer_id = $1 AND report LIKE '%not a list%'`, w.consumer); n != 1 {
		t.Fatalf("%d", n)
	}
	w.exec(`UPDATE stream_consumers SET columns = '[]' WHERE id = $1`, w.consumer)
	// a consumer's first report makes its row
	w.exec(`DELETE FROM stream_status WHERE consumer_id = $1`, w.consumer)
	if _, err := SaveReport(w.ctx, w.tx, w.consumer, Report{Doing: "starting"}, now); err != nil {
		t.Fatal(err)
	}
	if n := w.one(`SELECT count(*) FROM stream_status WHERE consumer_id = $1 AND batches = 0`, w.consumer); n != 1 {
		t.Fatalf("%d", n)
	}
}
