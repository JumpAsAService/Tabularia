package kafkaconn

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/egress"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// The broker of these tests listens on a local port: loopback is allowed here, and only here.
func TestMain(m *testing.M) {
	ForbiddenAddress = func(a netip.Addr) bool { return !a.Unmap().IsLoopback() && egress.Forbidden(a) }
	m.Run()
}

func TestTheServers(t *testing.T) {
	got, e := Servers(" a.example:9092, 10.0.0.2:19092 ,, ")
	if e != "" || strings.Join(got, " ") != "a.example:9092 10.0.0.2:19092" {
		t.Fatalf("%v %q", got, e)
	}
	for _, bad := range []string{"", " , ", "a.example", "kafka://a:9092", "a:0", "a:70000", ":9092",
		strings.Repeat("h:1,", MaxServers+1)} {
		if _, e := Servers(bad); e == "" {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestTheOptions(t *testing.T) {
	o := ParseOptions("a:9092", "")
	if o.Security != "tls" || o.Mechanism != "PLAIN" || !o.VerifyTLS || !o.TLS() || o.SASL() {
		t.Fatalf("the defaults: %+v", o)
	}
	o = ParseOptions("a:9092", `{"security": "sasl_plaintext", "mechanism": "SCRAM-SHA-512", "verify_tls": false, "ca_cert": "x"}`)
	if o.Security != "sasl_plaintext" || o.Mechanism != "SCRAM-SHA-512" || o.VerifyTLS || o.CACert != "" || o.TLS() || !o.SASL() {
		t.Fatalf("stored: %+v", o)
	}
	if o := ParseOptions("a:9092", `{"security": "nonsense", "mechanism": 3}`); o.Security != "tls" || o.Mechanism != "PLAIN" {
		t.Fatalf("lenient: %+v", o)
	}
	obj := func(s string) pyjson.Object {
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		out := pyjson.Object{}
		for k, v := range m {
			out = out.Set(k, v)
		}
		return out
	}
	for extra, want := range map[string]string{
		`{}`: "", `{"security": "plaintext"}`: "", `{"security": "sasl_tls", "mechanism": "SCRAM-SHA-256"}`: "",
		`{"security": "ssl"}`:                            "security must be",
		`{"mechanism": "GSSAPI"}`:                        "mechanism must be",
		`{"verify_tls": "no"}`:                           "verify_tls must be",
		`{"security": "plaintext", "verify_tls": false}`: "only with tls",
		`{"security": "plaintext", "ca_cert": "x"}`:      "used only with TLS",
		`{"verify_tls": false, "ca_cert": "x"}`:          "used only to verify",
		`{"ca_cert": "not a certificate"}`:               "certificate",
	} {
		got := OptionError(obj(extra))
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", extra, got, want)
		}
	}
}

func TestTheColumnsProposed(t *testing.T) {
	msgs := [][]byte{
		[]byte(`{"id": 1, "amount": 2, "paid": true, "at": "2026-12-01T10:00:00Z", "day": "2026-12-01", "customer": {"id": "c1", "address": {"city": "Roma", "geo": {"lat": 1}}}, "tags": ["a"], "_key": "x", "created_ts": 1764583200000, "big": 1764583200000, "note": null}`),
		[]byte(`{"id": 2, "amount": 2.5, "paid": false, "at": "2026-12-01T11:00:00.5+01:00", "day": "2026-12-02", "customer": {"id": "c2"}, "tags": [], "mixed": 1, "created_ts": 1764586800000}`),
		[]byte(`{"mixed": "one", "when": "2026-12-01", "when2": "soon"}`),
		[]byte(`{"when": "2026-12-01T10:00:00Z"}`),
		[]byte(`not json`), []byte(`[1, 2]`), []byte(`  `),
	}
	cols, any := Propose(msgs)
	if !any {
		t.Fatal("JSON objects were seen")
	}
	got := map[string]string{}
	var names []string
	for _, c := range cols {
		got[c.Path] = c.Name + ":" + c.Type
		names = append(names, c.Name)
	}
	want := map[string]string{
		"id": "id:integer", "amount": "amount:number", "paid": "paid:boolean", "at": "at:timestamp", "day": "day:date",
		"customer.id": "customer_id:text", "customer.address.city": "customer_address_city:text",
		"customer.address.geo": "customer_address_geo:json", "tags": "tags:json", "_key": "f_key:text",
		"created_ts": "created_ts:timestamp_ms", "big": "big:integer", "note": "note:text", "mixed": "mixed:json",
		"when": "when:text", "when2": "when2:text",
	}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: %q, want %q", p, got[p], w)
		}
	}
	if len(cols) != len(want) {
		t.Errorf("%d columns, want %d: %v", len(cols), len(want), names)
	}
	// in the order the fields first appear
	if names[0] != "id" || names[1] != "amount" || names[len(names)-1] != "when2" {
		t.Errorf("the order: %v", names)
	}
	if cols, any := Propose([][]byte{[]byte("plain text"), []byte("42")}); any || len(cols) != 0 {
		t.Errorf("no JSON object: %v %v", cols, any)
	}
	// a name made twice by the path's dots
	cols, _ = Propose([][]byte{[]byte(`{"a": {"b": 1}, "a_b": 2}`)})
	if len(cols) != 2 || cols[0].Name != "a_b" || cols[1].Name != "a_b_2" {
		t.Errorf("names made twice: %v", cols)
	}
}

func TestTextIsCutOnACharacter(t *testing.T) {
	s, cut := text([]byte(strings.Repeat("é", 10)), 5)
	if !cut || s != "éé" {
		t.Fatalf("%q %v", s, cut)
	}
	if s, cut := text([]byte{0xff, 'a'}, 10); cut || s != "�a" {
		t.Fatalf("invalid UTF-8: %q", s)
	}
}

// broker is a Kafka in the test's own process.
func broker(t *testing.T, opts ...kfake.Opt) (*kfake.Cluster, string) {
	t.Helper()
	c, err := kfake.NewCluster(append([]kfake.Opt{kfake.NumBrokers(1)}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c, strings.Join(c.ListenAddrs(), ",")
}

func produce(t *testing.T, seeds string, extra []kgo.Opt, records ...*kgo.Record) {
	t.Helper()
	cl, err := kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(strings.Split(seeds, ",")...), kgo.RecordPartitioner(kgo.ManualPartitioner())}, extra...)...)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := cl.ProduceSync(ctx, records...).FirstErr(); err != nil {
		t.Fatal(err)
	}
}

func TestATestAndItsFailures(t *testing.T) {
	_, seeds := broker(t, kfake.SeedTopics(3, "orders", "events"), kfake.SeedTopics(1, "__internal_thing"))
	got, f := Test(context.Background(), ParseOptions(seeds, `{"security": "plaintext"}`), "", "")
	if f != nil || got.Brokers != 1 || got.Topics < 2 || got.ClusterID == "" {
		t.Fatalf("plain: %+v %v", got, f)
	}
	// nothing listens there
	if _, f := Test(context.Background(), ParseOptions("127.0.0.1:1", `{"security": "plaintext"}`), "", ""); f == nil || f.Code != "refused" {
		t.Fatalf("nothing listening: %v", f)
	}
	// TLS spoken to a plain listener
	if _, f := Test(context.Background(), ParseOptions(seeds, `{"security": "tls"}`), "", ""); f == nil || f.Code != "tls" {
		t.Fatalf("TLS to a plain broker: %v", f)
	}
	// an address the gateway does not call
	was := ForbiddenAddress
	ForbiddenAddress = egress.Forbidden
	defer func() { ForbiddenAddress = was }()
	if _, f := Test(context.Background(), ParseOptions(seeds, `{"security": "plaintext"}`), "", ""); f == nil || f.Code != "unreachable" ||
		!strings.Contains(f.Detail, "not one Tabularia calls") {
		t.Fatalf("a loopback broker from the gateway: %v", f)
	}
}

func TestSASL(t *testing.T) {
	for _, mech := range Mechanisms {
		t.Run(mech, func(t *testing.T) {
			_, seeds := broker(t, kfake.EnableSASL(), kfake.Superuser(mech, "ann", "the right one"), kfake.SeedTopics(1, "orders"))
			o := ParseOptions(seeds, fmt.Sprintf(`{"security": "sasl_plaintext", "mechanism": %q}`, mech))
			if got, f := Test(context.Background(), o, "ann", "the right one"); f != nil || got.Topics != 1 {
				t.Fatalf("the right password: %+v %v", got, f)
			}
			if _, f := Test(context.Background(), o, "ann", "a wrong one"); f == nil || f.Code != "auth" {
				t.Fatalf("a wrong password: %v", f)
			}
			if strings.Contains(fmt.Sprint(Classify(fmt.Errorf("x"))), "the right one") {
				t.Fatal("a secret in a failure")
			}
		})
	}
}

func TestTopicsAndASample(t *testing.T) {
	_, seeds := broker(t, kfake.SeedTopics(3, "orders"), kfake.SeedTopics(1, "empty"))
	o := ParseOptions(seeds, `{"security": "plaintext"}`)
	var recs []*kgo.Record
	for i := 0; i < 30; i++ {
		v := fmt.Sprintf(`{"id": %d, "customer": {"name": "c%d"}, "at": "2026-12-01T10:00:%02dZ"}`, i, i, i)
		recs = append(recs, &kgo.Record{Topic: "orders", Partition: int32(i % 3), Key: []byte(fmt.Sprint(i)), Value: []byte(v)})
	}
	recs = append(recs, &kgo.Record{Topic: "orders", Partition: 0, Value: []byte(strings.Repeat("x", MaxValue+10))})
	produce(t, seeds, nil, recs...)

	topics, f := Topics(context.Background(), o, "", "", false)
	if f != nil || len(topics) != 2 || topics[0].Name != "empty" || topics[1].Name != "orders" || topics[1].Partitions != 3 {
		t.Fatalf("topics: %+v %v", topics, f)
	}

	old, f := Sample(context.Background(), o, "", "", "orders", "oldest", 6)
	if f != nil || old.Partitions != 3 || len(old.Messages) != 6 {
		t.Fatalf("oldest: %+v %v", old, f)
	}
	for i, m := range old.Messages {
		if m.Partition != int32(i/2) || m.Offset != int64(i%2) || !m.JSON || m.Key == nil {
			t.Errorf("oldest %d: %+v", i, m)
		}
	}
	if len(old.Columns) != 3 || old.Columns[0].Name != "id" || old.Columns[1].Name != "customer_name" || old.Columns[2].Type != "timestamp" {
		t.Errorf("the columns: %+v", old.Columns)
	}
	newest, f := Sample(context.Background(), o, "", "", "orders", "newest", 3)
	if f != nil || len(newest.Messages) != 3 {
		t.Fatalf("newest: %+v %v", newest, f)
	}
	// partition 0's newest is the long one: cut, and not JSON
	if m := newest.Messages[0]; m.Partition != 0 || !m.Truncated || len(m.Value) != MaxValue || m.JSON || m.Offset != 10 {
		t.Errorf("the long one: partition %d offset %d truncated %v length %d json %v", m.Partition, m.Offset, m.Truncated, len(m.Value), m.JSON)
	}
	// a topic with nothing in it, one that does not exist
	if s, f := Sample(context.Background(), o, "", "", "empty", "oldest", 5); f != nil || len(s.Messages) != 0 || s.AnyJSON {
		t.Fatalf("empty: %+v %v", s, f)
	}
	if _, f := Sample(context.Background(), o, "", "", "nowhere", "oldest", 5); f == nil || f.Code != "topic" {
		t.Fatalf("no such topic: %v", f)
	}
	// nothing was committed: no group exists
	cl, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(seeds, ",")...))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	groups, err := kadm.NewClient(cl).ListGroups(context.Background())
	if err != nil || len(groups.Groups()) != 0 {
		t.Fatalf("a sample left a consumer group: %v %v", groups.Groups(), err)
	}
}
