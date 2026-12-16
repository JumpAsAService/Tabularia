package api

import (
	"reflect"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// _detail_for_observer: where and who go, at any depth; numbers under a hidden key stay.
func TestDetailForObserver(t *testing.T) {
	in, err := pyjson.Loads(`{"host": "db", "url": 5, "path": null, "prefix": "tab_x", "to": ["a@b.it"],
		"n": {"sql": "s", "owner": "carla@x.test", "l": ["x@y.z", 3, {"server": {"a": 1}}]}, "prefix2": "p", "who": "@n"}`)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := pyjson.Loads(`{"host": "…", "url": 5, "path": null, "prefix": "tab_…", "to": "…",
		"n": {"sql": "…", "owner": "c***@x.test", "l": ["x***@y.z", 3, {"server": "…"}]}, "prefix2": "p", "who": "***@n"}`)
	if got := detailForObserver(in, "", false); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
}

// the values somebody looked with (parameters, filters, clicks) are not for an observer when the entry reads a semantic model;
// every other entry is what it was, and so is what was done (how many, which format)
func TestAnObserverDoesNotSeeTheValuesSomebodyLookedWithAModel(t *testing.T) {
	read := AuditEntryOut{Detail: mustLoads(t, `{"format": "pdf", "reads_model": true, "rows": 12, "parameters": {"cliente": ["ACME"]},
		"filters": [{"attribute": "Cliente", "values": ["ACME"]}], "clicks": [{"dataset": "d", "values": ["ACME"]}]}`)}
	want := mustLoads(t, `{"format": "pdf", "reads_model": true, "rows": 12, "parameters": "…", "filters": "…", "clicks": "…"}`)
	if got := forObserver(read).Detail; !reflect.DeepEqual(got, want) {
		t.Errorf("an entry that reads a model: %#v", got)
	}
	plain := `{"format": "pdf", "parameters": {"year": ["2026"]}, "filters": [{"column": "region"}], "clicks": [{"dataset": "d"}]}`
	if got := forObserver(AuditEntryOut{Detail: mustLoads(t, plain)}).Detail; !reflect.DeepEqual(got, mustLoads(t, plain)) {
		t.Errorf("an entry that reads no model: %#v", got)
	}
}

func mustLoads(t *testing.T, s string) any {
	t.Helper()
	v, err := pyjson.Loads(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// zoneinfo with fold=0: in a gap and in an overlap, the offset before the change.
func TestWallIn(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		wall time.Time
		want string
	}{
		{time.Date(2026, 3, 29, 2, 30, 0, 0, time.UTC), "+01:00"},  // the gap: 02:30+01:00, as Python writes it
		{time.Date(2026, 10, 25, 2, 30, 0, 0, time.UTC), "+02:00"}, // the overlap
		{time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC), "+02:00"},
		{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), "+01:00"},
	} {
		got := wallIn(c.wall, rome)
		if got.Format("-07:00") != c.want || got.Hour() != c.wall.Hour() {
			t.Errorf("%v: %v", c.wall, got)
		}
	}
}

func TestSessionHandle(t *testing.T) {
	if h := sessionHandle("abc"); h != "h-ba7816bf8f01cfea" {
		t.Fatal(h)
	}
}
