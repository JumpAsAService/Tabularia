package settings

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// pyValue turns a json.loads value (pyd's) into pyjson's, its big integers too.
func pyValue(v any) any {
	switch x := v.(type) {
	case *pyd.Object:
		out := pyjson.Object{}
		for _, k := range x.Keys() {
			e, _ := x.Get(k)
			out = append(out, pyjson.KV{Key: k, Value: pyValue(e)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = pyValue(e)
		}
		return out
	}
	if b, ok := v.(interface{ String() string }); ok {
		if _, isStr := v.(string); !isStr {
			return pyjson.Int(b.String())
		}
	}
	return v
}

// TestCheckIsOverrides compares Check with overrides.check, case by case
// (testdata/check_golden.json, written by internal/contracts/testdata/gen_golden.py).
func TestCheckIsOverrides(t *testing.T) {
	raw, err := os.ReadFile("testdata/check_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Check []struct {
			Values, Good, Errors string
			Changed              []string
		}
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	env, err := config.PanelEnvOf(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range golden.Check {
		v, err := pyd.LoadsStr(c.Values)
		if err != nil {
			t.Fatal(err)
		}
		values := pyValue(v).(pyjson.Object)
		// Check takes pyd's values: the big integers back
		for i, kv := range values {
			if n, ok := kv.Value.(pyjson.Int); ok {
				big, _ := pyd.LoadsStr(string(n))
				values[i].Value = big
			}
		}
		changed := map[string]bool{}
		for _, k := range c.Changed {
			changed[k] = true
		}
		good, errs := Check(values, env, changed)
		g, _ := pyjson.Dumps(good, pyjson.Options{EnsureASCII: true})
		e, _ := pyjson.Dumps(errs, pyjson.Options{EnsureASCII: true})
		if g != c.Good || e != c.Errors {
			t.Errorf("%s\n  good   %s\n  python %s\n  errors %s\n  python %s", c.Values, g, c.Good, e, c.Errors)
		}
	}
}

func TestEveryItemHasItsEnvironment(t *testing.T) {
	env, err := config.PanelEnvOf(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range Items {
		if _, ok := env[it.Key]; !ok {
			t.Errorf("%s: no environment value", it.Key)
		}
	}
	if len(Items) != 79 {
		t.Errorf("%d items, overrides.ITEMS has 79", len(Items))
	}
	if env["engine.run_stale_timeout_seconds"] != int64(3900) || env["ai.dbt_export_timeout_seconds"] != int64(180) ||
		env["oidc.timeout_seconds"] != 10.0 || env["db.pool_size"] != nil {
		t.Errorf("defaults: %v %v %v %v", env["engine.run_stale_timeout_seconds"], env["ai.dbt_export_timeout_seconds"],
			env["oidc.timeout_seconds"], env["db.pool_size"])
	}
	set, _ := config.PanelEnvOf(func(k string) (string, bool) {
		return map[string]string{"AI__DBT_EXPORT_TIMEOUT_SECONDS": "90", "SCRIPTS__BUILD_CPU": " 3 "}[k],
			k == "AI__DBT_EXPORT_TIMEOUT_SECONDS" || k == "SCRIPTS__BUILD_CPU"
	})
	if set["ai.dbt_export_timeout_seconds"] != 90.0 || set["scripts.build_cpu"] != "3" {
		t.Errorf("from the environment: %v %q", set["ai.dbt_export_timeout_seconds"], set["scripts.build_cpu"])
	}
}

// The trash's days (docs/specs/trash-core.md): 7 from the environment, from 0 (the trash off)
// to 3650, and the panel's value over the environment's.
func TestTheTrashsDaysAreAPanelSetting(t *testing.T) {
	env, err := config.PanelEnvOf(func(string) (string, bool) { return "", false })
	if err != nil || env["trash.retention_days"] != int64(7) {
		t.Fatalf("the default: %v %v", env["trash.retention_days"], err)
	}
	set, _ := config.PanelEnvOf(func(k string) (string, bool) { return "30", k == "TRASH__RETENTION_DAYS" })
	if set["trash.retention_days"] != int64(30) {
		t.Fatalf("from the environment: %v", set["trash.retention_days"])
	}
	var item *Item
	for i := range Items {
		if Items[i].Key == "trash.retention_days" {
			item = &Items[i]
		}
	}
	if item == nil || item.Group != "history" || item.Unit != "days" || item.EnvVar() != "TRASH__RETENTION_DAYS" {
		t.Fatalf("the item: %+v", item)
	}
	for value, good := range map[int64]bool{0: true, 7: true, 3650: true, 3651: false, -1: false} {
		if _, problem := CheckOne(item, value); (problem == nil) != good {
			t.Errorf("%d days: accepted %v, want %v (%v)", value, problem == nil, good, problem)
		}
	}
	if got := Effective(set, pyjson.Object{{Key: "trash.retention_days", Value: int64(14)}}, "trash.retention_days"); got != int64(14) {
		t.Errorf("the panel's value over the environment's: %v", got)
	}
	if got := Effective(set, pyjson.Object{}, "trash.retention_days"); got != int64(30) {
		t.Errorf("the environment's when the panel has none: %v", got)
	}
}
