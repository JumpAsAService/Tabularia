package kafkaconn

import (
	"bytes"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"
)

// Column is a column proposed from a sample: the name the datasource will have, the type of the
// consumers' rows (docs/specs/stream-service.md, «The types»), the path of its value in a message.
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
}

// MaxDepth is how deep nested objects are walked: an object deeper is one column of JSON.
const MaxDepth = 3

// The kinds a value can be seen as, before a type is chosen.
const (
	seenInt = 1 << iota
	seenFloat
	seenBool
	seenTimestamp
	seenDate
	seenText
	seenJSON
)

type field struct {
	path string
	seen int
	// low and high are the whole numbers seen, for a time in milliseconds
	low, high int64
}

func isObject(b []byte) bool {
	t := bytes.TrimSpace(b)
	return len(t) > 0 && t[0] == '{' && json.Valid(t)
}

// Propose gives the columns of the JSON objects among the values, in the order their fields first
// appear; and whether any value was a JSON object.
func Propose(values [][]byte) ([]Column, bool) {
	var order []string
	fields := map[string]*field{}
	note := func(path string, kind int, n int64) {
		f := fields[path]
		if f == nil {
			f = &field{path: path, low: n, high: n}
			fields[path] = f
			order = append(order, path)
		}
		if kind == seenInt {
			if f.seen&seenInt == 0 || n < f.low {
				f.low = n
			}
			if f.seen&seenInt == 0 || n > f.high {
				f.high = n
			}
		}
		f.seen |= kind
	}
	any := false
	for _, v := range values {
		if !isObject(v) {
			continue
		}
		any = true
		dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(v)))
		dec.UseNumber()
		if _, err := dec.Token(); err != nil { // the opening brace
			continue
		}
		walk(dec, "", 1, note)
	}
	out := []Column{}
	taken := map[string]bool{}
	for _, path := range order {
		f := fields[path]
		typ := typeOf(f)
		if typ == "" {
			continue
		}
		name := strings.ReplaceAll(path, ".", "_")
		if strings.HasPrefix(name, "_") {
			name = "f" + name
		}
		base, n := name, 2
		for taken[name] {
			name = base + "_" + strconv.Itoa(n)
			n++
		}
		taken[name] = true
		out = append(out, Column{Name: name, Type: typ, Path: path})
	}
	return out, any
}

// walk reads an object's members after its opening brace, up to its closing one.
func walk(dec *json.Decoder, prefix string, depth int, note func(string, int, int64)) {
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return
		}
		key, ok := t.(string)
		if !ok {
			return
		}
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		t, err = dec.Token()
		if err != nil {
			return
		}
		switch v := t.(type) {
		case json.Delim:
			if v == '{' && depth < MaxDepth {
				walk(dec, path, depth+1, note)
				continue
			}
			skip(dec, v)
			note(path, seenJSON, 0)
		case nil:
			note(path, 0, 0)
		case bool:
			note(path, seenBool, 0)
		case json.Number:
			s := v.String()
			if n, err := strconv.ParseInt(s, 10, 64); err == nil && !strings.ContainsAny(s, ".eE") {
				note(path, seenInt, n)
			} else {
				note(path, seenFloat, 0)
			}
		case string:
			switch {
			case isTimestamp(v):
				note(path, seenTimestamp, 0)
			case isDate(v):
				note(path, seenDate, 0)
			default:
				note(path, seenText, 0)
			}
		}
	}
	_, _ = dec.Token() // the closing brace
}

// skip reads past an array or an object whose opening was just read.
func skip(dec *json.Decoder, open json.Delim) {
	depth := 1
	for depth > 0 {
		t, err := dec.Token()
		if err == io.EOF || err != nil {
			return
		}
		if d, ok := t.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
			} else {
				depth--
			}
		}
	}
	_ = open
}

func isTimestamp(s string) bool {
	_, err := time.Parse(time.RFC3339Nano, s)
	return err == nil
}

func isDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil && len(s) == 10
}

// The whole numbers of a time in milliseconds: from 2001 to 2099.
const (
	msLow  = 1_000_000_000_000
	msHigh = 4_100_000_000_000
)

// namedTime says whether a field's name says it holds a time.
func namedTime(path string) bool {
	last := strings.ToLower(path[strings.LastIndex(path, ".")+1:])
	return strings.Contains(last, "time") || strings.Contains(last, "date") || last == "ts" ||
		strings.HasSuffix(last, "_ts") || strings.HasSuffix(last, "_at")
}

// typeOf is the type of a field from every kind of value seen: one kind, its type; whole and
// other numbers, a number; texts that are not all times or all days, a text; anything else
// mixed, JSON. A field seen only as null is a text.
func typeOf(f *field) string {
	switch s := f.seen; s {
	case 0:
		return "text"
	case seenInt:
		if f.low >= msLow && f.high <= msHigh && namedTime(f.path) {
			return "timestamp_ms"
		}
		return "integer"
	case seenFloat, seenInt | seenFloat:
		return "number"
	case seenBool:
		return "boolean"
	case seenTimestamp:
		return "timestamp"
	case seenDate:
		return "date"
	default:
		if s&^(seenText|seenTimestamp|seenDate) == 0 {
			return "text"
		}
		return "json"
	}
}
