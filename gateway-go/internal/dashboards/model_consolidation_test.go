package dashboards

import (
	"strings"
	"testing"
)

// The corrections of the consolidation of the consumers of a semantic model: what a click on a date-time says in the model's time.

func momentsDashboard(zone string) string {
	return `{"v":1,"timezone":"` + zone + `",
 "datasets":[
  {"name":"by_moment","source":{"kind":"semantic_model","model_id":7,"attributes":["Momento"],"measures":["Ricavi"]},
   "fields":[{"name":"Momento","type":"datetime","model":{"role":"attribute"}},{"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[]},
  {"name":"company","source":{"kind":"semantic_model","model_id":7,"measures":["Ricavi"]},
   "fields":[{"name":"Ricavi","type":"float","model":{"role":"measure","reagg":"sum"}}],"calculated":[]}],
 "tiles":[
  {"id":"bars","type":"chart","kind":"bar","dataset":"by_moment","category":"[Momento]","series":[{"value":"SUM([Ricavi])"}]},
  {"id":"kpi","type":"kpi","dataset":"company","value":"MAX([Ricavi])"}]}`
}

func filterOf(t *testing.T, zone string, value string) string {
	t.Helper()
	got := ModelClicks(parse(t, momentsDashboard(zone)), []any{click("bars", value)})
	if len(got) != 1 {
		t.Fatalf("clicks: %d", len(got))
	}
	return dump(got[0].Filters())
}

func TestAClickOnADateTimeIsTheModelsMomentInUTCWhateverZoneTheDashboardIsShownIn(t *testing.T) {
	// the tile's keys are in the dashboard's zone (a key without a zone is a local time); the model compares in UTC
	cases := []struct{ zone, in, want string }{
		{"Europe/Rome", "2024-01-15 10:30:00", "2024-01-15T09:30:00"},               // winter: UTC+1
		{"Europe/Rome", "2024-07-15 10:30:00", "2024-07-15T08:30:00"},               // summer: UTC+2
		{"Europe/Rome", "2024-07-10 01:00:00", "2024-07-09T23:00:00"},               // across midnight
		{"Europe/Rome", "2024-07-15T10:30:00.250000", "2024-07-15T08:30:00.250000"}, // microseconds kept
		{"Europe/Rome", "2024-07-15", "2024-07-14T22:00:00"},                        // a date alone is midnight there
		{"America/New_York", "2024-01-15 10:30", "2024-01-15T15:30:00"},
		{"Europe/Rome", "2024-07-15T10:30:00Z", "2024-07-15T10:30:00"}, // a key that says its zone is an instant
		{"UTC", "2024-07-15 10:30:00", "2024-07-15T10:30:00"},          // as it was
		{"", "2024-07-15 10:30:00", "2024-07-15T10:30:00"},
		{"Not/AZone", "2024-07-15 10:30:00", "2024-07-15T10:30:00"},
	}
	for _, c := range cases {
		got := filterOf(t, c.zone, c.in)
		want := `[{"attribute":"Momento","op":"in","value":["` + c.want + `"]}]`
		if got != want {
			t.Errorf("%s %q: %s, want %s", c.zone, c.in, got, want)
		}
	}
	// the engine writes a fraction as microseconds, all six, and none when there is none
	if got := filterOf(t, "Europe/Rome", "2024-07-15 10:30:00.5"); !strings.Contains(got, `"2024-07-15T08:30:00.500000"`) {
		t.Errorf("a fraction: %s", got)
	}
	// the hour a clock change repeats is two instants, and the key does not say which: both are asked
	if got := filterOf(t, "Europe/Rome", "2024-10-27 02:30:00"); got != `[{"attribute":"Momento","op":"in","value":["2024-10-27T00:30:00","2024-10-27T01:30:00"]}]` {
		t.Errorf("the repeated hour: %s", got)
	}
	if got := filterOf(t, "Europe/Rome", "2024-10-27 01:30:00"); got != `[{"attribute":"Momento","op":"in","value":["2024-10-26T23:30:00"]}]` {
		t.Errorf("the hour before the change: %s", got)
	}
	// the same instant reached from two zones is one filter
	if a, b := filterOf(t, "Europe/Rome", "2024-07-15 10:30:00"), filterOf(t, "UTC", "2024-07-15 08:30:00"); a != b {
		t.Errorf("one instant, two filters: %s %s", a, b)
	}
	if got := filterOf(t, "Europe/Rome", "2024-07-15 10:30:00"); !strings.Contains(got, "08:30") {
		t.Errorf("rome in summer: %s", got)
	}
}
