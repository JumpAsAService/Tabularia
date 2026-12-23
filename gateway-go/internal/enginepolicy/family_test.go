package enginepolicy

import "testing"

func TestAnAdditionalServerIsAClickHouseAndNothingElseChanges(t *testing.T) {
	for id, want := range map[string]string{
		"clickhouse:nightly": "clickhouse", "clickhouse:a1": "clickhouse", "clickhouse:night-2": "clickhouse",
		"clickhouse:abcdefghijklmnopqrstuvwx": "clickhouse", // 24 characters
	} {
		if got := Family(id); got != want {
			t.Errorf("Family(%q) = %q, want %q", id, got, want)
		}
	}
	for _, id := range append([]string{"", "clickhouse:", "clickhouse:a", "clickhouse:Night", "clickhouse:a_b", "clickhouse:1a",
		"clickhouse:abcdefghijklmnopqrstuvwxy", "clickhouse:ab\n", "clickhouse:ab:cd", "duckdb:nightly", "clickhousex", " clickhouse:ab"},
		Known...) {
		if got := Family(id); got != id {
			t.Errorf("Family(%q) = %q: it should stay itself", id, got)
		}
	}
	// no server exists yet: an id of one is not an engine that can be chosen
	if IsKnown("clickhouse:nightly") {
		t.Error("an additional server is known before it is defined")
	}
}
