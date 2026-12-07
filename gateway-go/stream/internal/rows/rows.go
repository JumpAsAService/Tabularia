// Package rows turns a message of a topic into a row of a consumer's declared columns
// (docs/specs/stream-service.md): each column is found by its path in the message's JSON object
// and must be of the column's type. A message is a row whole, or it is refused whole, with the
// column and the reason: nothing of a refused message is appended.
package rows

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
)

// The types a declared column may have.
const (
	Text        = "text"
	Integer     = "integer"      // 64 bits
	Number      = "number"       // floating point
	Boolean     = "boolean"      //
	Timestamp   = "timestamp"    // an RFC 3339 text, kept to the microsecond, in UTC
	TimestampMs = "timestamp_ms" // milliseconds since 1970, a number
	Date        = "date"         // 2026-12-01
	JSON        = "json"         // any value, kept as its JSON text
)

// The columns every row carries after the declared ones: where the message came from.
const (
	PartitionColumn = "_partition"
	OffsetColumn    = "_offset"
	TimestampColumn = "_timestamp"
	KeyColumn       = "_key"
)

var utcMicros = &arrow.TimestampType{Unit: arrow.Microsecond, TimeZone: "UTC"}

var arrowTypes = map[string]arrow.DataType{
	Text: arrow.BinaryTypes.String, Integer: arrow.PrimitiveTypes.Int64, Number: arrow.PrimitiveTypes.Float64,
	Boolean: arrow.FixedWidthTypes.Boolean, Timestamp: utcMicros, TimestampMs: utcMicros, Date: arrow.FixedWidthTypes.Date32,
	JSON: arrow.BinaryTypes.String,
}

// Column is a declared column: its name in the datasource, its type, and where its value is in
// a message (a path of keys joined by dots; empty: the name itself).
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
}

// Message is a message of the topic.
type Message struct {
	Partition int32
	Offset    int64
	Timestamp time.Time
	Key       []byte
	Value     []byte
}

// Mismatch is a message that is not a row of the declared columns.
type Mismatch struct {
	Partition int32
	Offset    int64
	Column    string // the column whose value did not fit; empty when the message is not a JSON object
	Reason    string
}

func (m *Mismatch) Error() string {
	return fmt.Sprintf("the message at offset %d of partition %d does not fit the consumer's columns: %s", m.Offset, m.Partition, m.Reason)
}

// Decoder turns messages into rows of its Schema.
type Decoder struct {
	Schema *arrow.Schema
	cols   []Column
	paths  [][]string
}

// NewDecoder checks the declared columns and makes their decoder.
func NewDecoder(cols []Column) (*Decoder, error) {
	if len(cols) == 0 {
		return nil, fmt.Errorf("a consumer declares at least one column")
	}
	fields := make([]arrow.Field, 0, len(cols)+4)
	paths := make([][]string, len(cols))
	seen := map[string]bool{}
	for i, c := range cols {
		name := strings.TrimSpace(c.Name)
		switch {
		case name == "":
			return nil, fmt.Errorf("column %d has no name", i+1)
		case strings.HasPrefix(name, "_"):
			return nil, fmt.Errorf("the column %s: a name that begins with _ is kept for the message's own columns", name)
		case seen[name]:
			return nil, fmt.Errorf("the column %s is declared twice", name)
		}
		t, ok := arrowTypes[c.Type]
		if !ok {
			return nil, fmt.Errorf("the column %s: %q is not a type (text, integer, number, boolean, timestamp, timestamp_ms, date, json)", name, c.Type)
		}
		seen[name] = true
		path := c.Path
		if strings.TrimSpace(path) == "" {
			path = name
		}
		paths[i] = strings.Split(path, ".")
		fields = append(fields, arrow.Field{Name: name, Type: t, Nullable: true})
	}
	fields = append(fields,
		arrow.Field{Name: PartitionColumn, Type: arrow.PrimitiveTypes.Int32},
		arrow.Field{Name: OffsetColumn, Type: arrow.PrimitiveTypes.Int64},
		arrow.Field{Name: TimestampColumn, Type: utcMicros},
		arrow.Field{Name: KeyColumn, Type: arrow.BinaryTypes.String, Nullable: true})
	return &Decoder{Schema: arrow.NewSchema(fields, nil), cols: cols, paths: paths}, nil
}

// Append adds the message to the builder as one row, or returns the *Mismatch and adds nothing.
func (d *Decoder) Append(b *array.RecordBuilder, m Message) error {
	refused := func(format string, args ...any) *Mismatch {
		return &Mismatch{Partition: m.Partition, Offset: m.Offset, Reason: fmt.Sprintf(format, args...)}
	}
	dec := json.NewDecoder(bytes.NewReader(m.Value))
	dec.UseNumber() // a whole number of 64 bits is kept exactly
	var top any
	if err := dec.Decode(&top); err != nil {
		return refused("it is not JSON")
	}
	if dec.More() {
		return refused("it is more than one JSON value")
	}
	object, ok := top.(map[string]any)
	if !ok {
		return refused("it is not a JSON object")
	}
	// every value first: a message is appended whole, or not at all
	values := make([]any, len(d.cols))
	for i, c := range d.cols {
		raw, found := at(object, d.paths[i])
		if !found || raw == nil {
			continue
		}
		v, why := convert(c.Type, raw)
		if why != "" {
			mm := refused("the column %s (%s) %s", c.Name, c.Type, why)
			mm.Column = c.Name
			return mm
		}
		values[i] = v
	}
	for i, v := range values {
		f := b.Field(i)
		if v == nil {
			f.AppendNull()
			continue
		}
		switch x := v.(type) {
		case string:
			f.(*array.StringBuilder).Append(x)
		case int64:
			f.(*array.Int64Builder).Append(x)
		case float64:
			f.(*array.Float64Builder).Append(x)
		case bool:
			f.(*array.BooleanBuilder).Append(x)
		case arrow.Timestamp:
			f.(*array.TimestampBuilder).Append(x)
		case arrow.Date32:
			f.(*array.Date32Builder).Append(x)
		}
	}
	n := len(d.cols)
	b.Field(n).(*array.Int32Builder).Append(m.Partition)
	b.Field(n + 1).(*array.Int64Builder).Append(m.Offset)
	b.Field(n + 2).(*array.TimestampBuilder).Append(arrow.Timestamp(m.Timestamp.UnixMicro()))
	if m.Key == nil || !utf8.Valid(m.Key) {
		b.Field(n + 3).AppendNull() // a key that is not text has no text to keep
	} else {
		b.Field(n + 3).(*array.StringBuilder).Append(string(m.Key))
	}
	return nil
}

// at is the value at the path of keys in the object.
func at(object map[string]any, path []string) (any, bool) {
	var v any = object
	for _, key := range path {
		o, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = o[key]; !ok {
			return nil, false
		}
	}
	return v, true
}

// convert is the JSON value as a value of the column's type, or why it is not one.
func convert(t string, raw any) (any, string) {
	switch t {
	case Text:
		if s, ok := raw.(string); ok {
			return s, ""
		}
		return nil, "is not a text"
	case Integer:
		if n, ok := raw.(json.Number); ok {
			if i, err := n.Int64(); err == nil {
				return i, ""
			}
		}
		return nil, "is not a whole number of 64 bits"
	case Number:
		if n, ok := raw.(json.Number); ok {
			if f, err := n.Float64(); err == nil {
				return f, ""
			}
		}
		return nil, "is not a number"
	case Boolean:
		if b, ok := raw.(bool); ok {
			return b, ""
		}
		return nil, "is not true or false"
	case Timestamp:
		if s, ok := raw.(string); ok {
			if at, err := time.Parse(time.RFC3339Nano, s); err == nil {
				return arrow.Timestamp(at.UnixMicro()), ""
			}
		}
		return nil, "is not a moment written as 2026-12-01T08:30:00Z"
	case TimestampMs:
		if n, ok := raw.(json.Number); ok {
			if ms, err := n.Int64(); err == nil {
				return arrow.Timestamp(ms * 1000), ""
			}
		}
		return nil, "is not a whole number of milliseconds"
	case Date:
		if s, ok := raw.(string); ok {
			if day, err := time.Parse("2006-01-02", s); err == nil {
				return arrow.Date32FromTime(day), ""
			}
		}
		return nil, "is not a day written as 2026-12-01"
	case JSON:
		text, err := json.Marshal(raw)
		if err != nil {
			return nil, "cannot be written as JSON"
		}
		return string(text), ""
	}
	return nil, "has a type that is none"
}
