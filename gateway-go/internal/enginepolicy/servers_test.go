package enginepolicy

import (
	"reflect"
	"testing"
)

func TestAServerIsUsedOnlyWhereSomebodyChoseIt(t *testing.T) {
	night := ServerID("nightly")
	if got := Default(map[string]bool{night: true}); got != DefaultEngine {
		t.Errorf("with only an additional server allowed the default is %q", got)
	}
	if got := Default(map[string]bool{night: true, "clickhouse": true}); got != "clickhouse" {
		t.Errorf("the default is %q, not the default ClickHouse", got)
	}
}

func TestAnIDThatCouldBeAServersCanBeSaved(t *testing.T) {
	for id, want := range map[string]bool{"duckdb": true, "clickhouse": true, "clickhouse:nightly": true,
		"": false, "clickhouse:": false, "clickhouse:Night": false, "duckdb:nightly": false, "spark": false} {
		if CanBe(id) != want {
			t.Errorf("CanBe(%q) = %v", id, !want)
		}
	}
	got := Sorted([]string{"polars", "duckdb", "clickhouse:b1", "clickhouse"}, map[string]bool{"polars": true})
	if want := []string{"clickhouse", "clickhouse:b1", "duckdb"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Sorted = %v", got)
	}
}
