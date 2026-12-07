package rows

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
)

// A message becomes a row of the declared columns whole, or is refused whole with the column
// and the reason. What is defended: every type from its JSON form, exactly (a whole number of 64
// bits, a moment to the microsecond); a field that is not there is a NULL, a field of another
// type is never guessed; nothing of a refused message is appended.

var declared = []Column{
	{Name: "id", Type: Integer}, {Name: "customer", Type: Text, Path: "customer.name"}, {Name: "amount", Type: Number},
	{Name: "paid", Type: Boolean}, {Name: "at", Type: Timestamp}, {Name: "seen", Type: TimestampMs, Path: "meta.seen_ms"},
	{Name: "day", Type: Date}, {Name: "extra", Type: JSON},
}

func one(t *testing.T, value string) (arrow.Record, error) {
	t.Helper()
	dec, err := NewDecoder(declared)
	if err != nil {
		t.Fatal(err)
	}
	b := array.NewRecordBuilder(memory.NewGoAllocator(), dec.Schema)
	err = dec.Append(b, Message{Partition: 2, Offset: 41, Timestamp: time.UnixMicro(1_764_547_200_123_456), Key: []byte("k1"), Value: []byte(value)})
	return b.NewRecord(), err
}

func TestAMessageBecomesARowOfTheDeclaredColumnsAndOfItsOwnFour(t *testing.T) {
	rec, err := one(t, `{"id": 9007199254740993, "customer": {"name": "Ada", "vat": "x"}, "amount": 12.5, "paid": true,
		"at": "2026-12-01T08:30:00.123456+01:00", "meta": {"seen_ms": 1764547200123}, "day": "2026-12-01", "extra": {"a": [1, 2], "b": null}}`)
	if err != nil {
		t.Fatal(err)
	}
	if rec.NumRows() != 1 || rec.NumCols() != 12 {
		t.Fatalf("the row: %d rows, %d columns", rec.NumRows(), rec.NumCols())
	}
	names := make([]string, rec.NumCols())
	for i, f := range rec.Schema().Fields() {
		names[i] = f.Name + ":" + f.Type.String()
	}
	if got := strings.Join(names, " "); got != "id:int64 customer:utf8 amount:float64 paid:bool at:timestamp[us, tz=UTC] seen:timestamp[us, tz=UTC] "+
		"day:date32 extra:utf8 _partition:int32 _offset:int64 _timestamp:timestamp[us, tz=UTC] _key:utf8" {
		t.Errorf("the columns: %s", got)
	}
	// a whole number past what a double holds, kept as it is
	if v := rec.Column(0).(*array.Int64).Value(0); v != 9007199254740993 {
		t.Errorf("id: %d", v)
	}
	if v := rec.Column(1).(*array.String).Value(0); v != "Ada" {
		t.Errorf("customer: %q", v)
	}
	if v := rec.Column(2).(*array.Float64).Value(0); v != 12.5 {
		t.Errorf("amount: %v", v)
	}
	if !rec.Column(3).(*array.Boolean).Value(0) {
		t.Errorf("paid is false")
	}
	// the moment, whatever zone it was written in, to the microsecond in UTC
	if v := time.UnixMicro(int64(rec.Column(4).(*array.Timestamp).Value(0))).UTC().Format(time.RFC3339Nano); v != "2026-12-01T07:30:00.123456Z" {
		t.Errorf("at: %s", v)
	}
	if v := int64(rec.Column(5).(*array.Timestamp).Value(0)); v != 1764547200123000 {
		t.Errorf("seen: %d", v)
	}
	if v := rec.Column(6).(*array.Date32).Value(0).ToTime().Format("2006-01-02"); v != "2026-12-01" {
		t.Errorf("day: %s", v)
	}
	if v := rec.Column(7).(*array.String).Value(0); v != `{"a":[1,2],"b":null}` {
		t.Errorf("extra: %s", v)
	}
	if p, o := rec.Column(8).(*array.Int32).Value(0), rec.Column(9).(*array.Int64).Value(0); p != 2 || o != 41 {
		t.Errorf("where it came from: partition %d, offset %d", p, o)
	}
	if ts, k := int64(rec.Column(10).(*array.Timestamp).Value(0)), rec.Column(11).(*array.String).Value(0); ts != 1_764_547_200_123_456 || k != "k1" {
		t.Errorf("the message's time and key: %d %q", ts, k)
	}
}

func TestAFieldThatIsNotThereOrIsNullIsANull(t *testing.T) {
	rec, err := one(t, `{"id": 1, "customer": null, "meta": {}, "extra": null}`)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 7; i++ {
		if !rec.Column(i).IsNull(0) {
			t.Errorf("the column %s is not NULL", rec.ColumnName(i))
		}
	}
	if rec.Column(0).IsNull(0) {
		t.Errorf("id is NULL")
	}
}

func TestAMessageThatDoesNotFitIsRefusedWholeNamingTheColumn(t *testing.T) {
	for value, said := range map[string]string{
		`not json`:                      "it is not JSON",
		`[1, 2]`:                        "it is not a JSON object",
		`{"id": 1} {"id": 2}`:           "it is more than one JSON value",
		`{"id": "7"}`:                   "the column id (integer) is not a whole number of 64 bits",
		`{"id": 7.5}`:                   "the column id (integer) is not a whole number of 64 bits",
		`{"id": 99999999999999999999}`:  "the column id (integer) is not a whole number of 64 bits",
		`{"customer": {"name": 5}}`:     "the column customer (text) is not a text",
		`{"amount": "12.5"}`:            "the column amount (number) is not a number",
		`{"paid": "yes"}`:               "the column paid (boolean) is not true or false",
		`{"at": "01/12/2026"}`:          "the column at (timestamp) is not a moment written as 2026-12-01T08:30:00Z",
		`{"at": 1764547200}`:            "the column at (timestamp) is not a moment written as 2026-12-01T08:30:00Z",
		`{"meta": {"seen_ms": "soon"}}`: "the column seen (timestamp_ms) is not a whole number of milliseconds",
		`{"day": "2026-13-40"}`:         "the column day (date) is not a day written as 2026-12-01",
	} {
		rec, err := one(t, value)
		var m *Mismatch
		if !errors.As(err, &m) || m.Partition != 2 || m.Offset != 41 || m.Reason != said {
			t.Errorf("%s: %v, wanted %q", value, err, said)
		}
		if rec.NumRows() != 0 {
			t.Errorf("%s: a refused message left %d rows", value, rec.NumRows())
		}
	}
	// a field that fits before one that does not: still nothing is appended
	rec, err := one(t, `{"id": 5, "customer": {"name": "Ada"}, "paid": 3}`)
	if err == nil || rec.NumRows() != 0 {
		t.Errorf("half a row was appended: %v, %d rows", err, rec.NumRows())
	}
}

func TestAMismatchNamesTheColumnWhenThereIsOne(t *testing.T) {
	for value, column := range map[string]string{`not json`: "", `[1]`: "", `{"id": "7"}`: "id", `{"amount": "x"}`: "amount"} {
		_, err := one(t, value)
		var m *Mismatch
		if !errors.As(err, &m) || m.Column != column {
			t.Errorf("%s: %v, wanted the column %q", value, err, column)
		}
	}
}

func TestAKeyThatIsNotTextIsANull(t *testing.T) {
	dec, _ := NewDecoder([]Column{{Name: "id", Type: Integer}})
	b := array.NewRecordBuilder(memory.NewGoAllocator(), dec.Schema)
	for _, key := range [][]byte{nil, {0xff, 0xfe}, []byte("ok")} {
		if err := dec.Append(b, Message{Key: key, Value: []byte(`{"id": 1}`)}); err != nil {
			t.Fatal(err)
		}
	}
	keys := b.NewRecord().Column(4).(*array.String)
	if !keys.IsNull(0) || !keys.IsNull(1) || keys.Value(2) != "ok" {
		t.Errorf("the keys: %v", keys)
	}
}

func TestTheDeclaredColumnsAreChecked(t *testing.T) {
	for name, cols := range map[string][]Column{
		"none":                 {},
		"no name":              {{Name: " ", Type: Text}},
		"twice":                {{Name: "a", Type: Text}, {Name: "a", Type: Integer}},
		"a type that is none":  {{Name: "a", Type: "varchar"}},
		"a name of the engine": {{Name: "_offset", Type: Integer}},
	} {
		if _, err := NewDecoder(cols); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}
