package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/engine"
)

// The tests of a flow (docs/specs/flow-tests.md). What is defended: every kind of expectation
// passes and fails as it says; the expected result is the same rows in any order; a test that
// fails stops the publication, which only an administrator may force, with a reason kept on the
// version and in the audit.

func rowsOf(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestEveryKindOfExpectationPassesAndFailsAsItSays(t *testing.T) {
	rows := rowsOf(t, `[{"id": 1, "region": "n", "amount": 10.5, "day": "2026-12-01"},
		{"id": 2, "region": "s", "amount": 20, "day": "2026-12-02"},
		{"id": 2, "region": null, "amount": -1, "day": "2026-12-03"}]`)
	for _, c := range []struct {
		rule   TestRule
		passed bool
		found  string
	}{
		{TestRule{Kind: "row_count", Min: 3, Max: 3}, true, "3 rows"},
		{TestRule{Kind: "row_count", Min: 4}, false, "3 rows"},
		{TestRule{Kind: "not_null", Column: "id"}, true, "0 empty"},
		{TestRule{Kind: "not_null", Column: "region"}, false, "1 empty"},
		{TestRule{Kind: "unique", Columns: []string{"id"}}, false, "1 repeated"},
		{TestRule{Kind: "unique", Columns: []string{"id", "region"}}, true, "0 repeated"},
		{TestRule{Kind: "accepted_values", Column: "region", Values: []any{"n", "s"}}, true, ""},
		{TestRule{Kind: "accepted_values", Column: "region", Values: []any{"n"}}, false, "also s"},
		{TestRule{Kind: "range", Column: "amount", Min: 0}, false, "1 outside"},
		{TestRule{Kind: "range", Column: "amount", Min: -5, Max: 25}, true, "0 outside"},
		{TestRule{Kind: "range", Column: "day", Min: "2026-12-01", Max: "2026-12-02"}, false, "1 outside"},
		// a column the result no longer has fails, it is not skipped
		{TestRule{Kind: "accepted_values", Column: "zone", Values: []any{"n"}}, false, "no column zone"},
		{TestRule{Kind: "range", Column: "zone", Min: 0}, false, "no column zone"},
		{TestRule{Kind: "not_null", Column: "zone"}, false, "no column zone"},
	} {
		got := judge(c.rule, map[string]bool{"id": true, "region": true, "amount": true, "day": true}, rows)
		if got.Passed != c.passed || got.Found != c.found {
			t.Errorf("%+v: %v %q", c.rule, got.Passed, got.Found)
		}
	}
	// NaN (the preview writes it as a text) is never in a range nor accepted; a text is compared
	// as text
	odd := rowsOf(t, `[{"ratio": "NaN", "code": "01"}]`)
	cols := map[string]bool{"ratio": true, "code": true}
	if got := judge(TestRule{Kind: "range", Column: "ratio", Min: 0, Max: 100}, cols, odd); got.Passed {
		t.Error("NaN is within a range")
	}
	if got := judge(TestRule{Kind: "accepted_values", Column: "code", Values: []any{json.Number("1")}}, cols, odd); got.Passed {
		t.Error("the text 01 is accepted as the number 1")
	}
	if got := judge(TestRule{Kind: "accepted_values", Column: "code", Values: []any{"01"}}, cols, odd); !got.Passed {
		t.Error("the text 01 is not accepted as itself")
	}
	if ref := checkRules([]TestRule{{Kind: "guess"}}); ref == nil || !strings.Contains(ref.Detail, "not a kind") {
		t.Errorf("an unknown kind: %v", ref)
	}
	if ref := checkRules([]TestRule{{Kind: "range", Column: "x"}}); ref == nil {
		t.Error("a range with no bound is accepted")
	}
}

func TestTheExpectedResultIsTheSameRowsInAnyOrder(t *testing.T) {
	rows := rowsOf(t, `[{"id": 2, "name": "b"}, {"id": 1, "name": null}]`)
	same := sameRows(TestExpected{Columns: []string{"id", "name"}, Rows: [][]any{{1.0, nil}, {2, "b"}}}, []string{"name", "id"}, rows)
	if !same.Passed {
		t.Fatalf("%+v", same)
	}
	other := sameRows(TestExpected{Columns: []string{"id", "name"}, Rows: [][]any{{1, nil}, {3, "c"}}}, []string{"id", "name"}, rows)
	if other.Passed || other.Found != "1 expected rows missing, 1 rows not expected" {
		t.Fatalf("%+v", other)
	}
	// a column more, or a number become a text, is not the same result
	if more := sameRows(TestExpected{Columns: []string{"id"}, Rows: [][]any{{1}, {2}}}, []string{"id", "name"}, rows); more.Passed ||
		!strings.Contains(more.Found, "columns id, name") {
		t.Fatalf("%+v", more)
	}
	texts := rowsOf(t, `[{"id": "2", "name": "b"}, {"id": "1", "name": null}]`)
	if typed := sameRows(TestExpected{Columns: []string{"id", "name"}, Rows: [][]any{{1, nil}, {2, "b"}}}, []string{"id", "name"}, texts); typed.Passed {
		t.Fatalf("a text is taken for a number: %+v", typed)
	}
}

func TestAFailedTestStopsThePublicationAndOnlyAnAdministratorForcesIt(t *testing.T) {
	w := newTrashWorld(t)
	id := w.draftFlow("Tested")
	// a test whose checked node has no test rows: it fails, as a broken test does
	test := w.mk("flow_tests", row{"flow_id": id, "name": "totals", "node_id": "o", "sources": "{}",
		"expectations": `[{"kind": "row_count", "min": 1}]`})
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/tests/run", id), map[string]any{})
	var outcomes []map[string]any
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &outcomes) != nil || len(outcomes) != 1 ||
		outcomes[0]["passed"] != false || !strings.Contains(fmt.Sprint(outcomes[0]["error"]), "no test rows") {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM flow_tests WHERE id = $1 AND last_outcome IS NOT NULL AND last_run_at IS NOT NULL`, test); n != 1 {
		t.Fatal("the outcome is not kept on the test")
	}
	// the editor cannot publish, nor force
	for _, body := range []map[string]any{{}, {"force_reason": "trust me"}} {
		rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), body)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "1 of the flow's 1 tests failed") ||
			!strings.Contains(rec.Body.String(), `"can_force":false`) {
			t.Fatalf("publish %v: %d %s", body, rec.Code, rec.Body)
		}
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE id = $1 AND published_definition IS NULL`, id); n != 1 {
		t.Fatal("a flow whose tests failed was published")
	}
	// an administrator may, saying why
	w.mk("permissions", row{"project_id": w.folder, "user_id": w.admin.ID, "capability": "edit"})
	rec = w.call(w.admin, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{"force_reason": "the source is fixed tomorrow"})
	if rec.Code != http.StatusOK {
		t.Fatalf("forced: %d %s", rec.Code, rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1 AND publish_forced_reason = 'the source is fixed tomorrow'`, id); n != 1 {
		t.Fatal("the reason is not on the version")
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'flow.publish' AND target_id = $1 AND detail::text LIKE '%forced%'`, id); n != 1 {
		t.Fatal("the forced publication is not in the audit")
	}
	// the tests' routes: listed, deleted by whoever may edit
	var list []map[string]any
	if rec := w.call(w.editor, http.MethodGet, fmt.Sprintf("/flows/%d/tests", id), nil); json.Unmarshal(rec.Body.Bytes(), &list) != nil ||
		len(list) != 1 || list[0]["name"] != "totals" || list[0]["last_outcome"] == nil {
		t.Fatalf("list: %s", rec.Body)
	}
	if rec := w.call(w.editor, http.MethodDelete, fmt.Sprintf("/flow-tests/%d", test), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
}

// A test made from a source's rows and run, through a stand-in engine that writes the rows and
// answers the checked node's preview: the rows reach the engine as they were given, the test
// keeps the key it was told, the source is replaced by it in the chain asked, and the
// expectations and the expected result are judged on the preview.
func TestATestIsMadeFromRowsAndRunOnThemThroughTheEngine(t *testing.T) {
	w := newTrashWorld(t)
	var asked []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["_path"] = r.URL.Path
		asked = append(asked, body)
		rw.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/files/rows-to-parquet":
			_, _ = fmt.Fprintf(rw, `{"bucket": "data-prep", "key": %q, "rows": 2, "columns": [{"name": "id", "dtype": "Int64"}]}`, body["key"])
		case "/tasks/preview":
			_, _ = rw.Write([]byte(`{"columns": [{"name": "id", "dtype": "Int64"}], "rows": [{"id": 1}, {"id": 2}]}`))
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	e, err := engine.New(srv.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	w.d.Engine = e
	def := fmt.Sprintf(`{"nodes": [{"id": "s", "type": "source", "data": {"datasourceId": 99, "parquetKey": "datasets/9/x.parquet", "bucket": "data-prep"}},
		{"id": "f", "type": "operation", "data": {"opType": "filter", "params": {"column": "id", "operator": "gt", "value": 0}}},
		{"id": "o", "type": "output", "data": {"destType": "datasource", "name": "out", "projectId": %d}}],
		"edges": [{"id": "e1", "source": "s", "target": "f"}, {"id": "e2", "source": "f", "target": "o"}]}`, w.folder)
	id := w.mk("flows", row{"name": "With tests", "project_id": w.folder, "definition": def, "engine": "duckdb"})
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/tests", id), map[string]any{
		"name": "two rows", "node_id": "f",
		"sources":      map[string]any{"s": map[string]any{"columns": []map[string]string{{"name": "id", "dtype": "Int64"}}, "rows": [][]any{{1}, {2}}}},
		"expectations": []map[string]any{{"kind": "row_count", "min": 2, "max": 2}, {"kind": "unique", "columns": []string{"id"}}},
		"expected":     map[string]any{"columns": []string{"id"}, "rows": [][]any{{2}, {1}}}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if len(asked) != 1 || asked[0]["_path"] != "/files/rows-to-parquet" || fmt.Sprint(asked[0]["rows"]) != "[[1] [2]]" ||
		!strings.HasPrefix(fmt.Sprint(asked[0]["key"]), fmt.Sprintf("out/flow-tests/f%d-s-", id)) {
		t.Fatalf("the engine was asked: %v", asked)
	}
	key := fmt.Sprint(asked[0]["key"])
	var outcomes []map[string]any
	rec = w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/tests/run", id), map[string]any{})
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &outcomes) != nil || len(outcomes) != 1 || outcomes[0]["passed"] != true {
		t.Fatalf("run: %d %s", rec.Code, rec.Body)
	}
	preview := asked[len(asked)-1]
	if preview["_path"] != "/tasks/preview" || preview["input_key"] != key || len(preview["operations"].([]any)) != 1 {
		t.Fatalf("the preview asked: %v", preview)
	}
	// a failing expectation fails the test, and the publication
	if n := w.count(`UPDATE flow_tests SET expectations = '[{"kind": "row_count", "min": 3}]' WHERE flow_id = $1 RETURNING 1`, id); n != 1 {
		t.Fatal("the test was not changed")
	}
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/flows/%d/publish", id), map[string]any{}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), `"found":"2 rows"`) {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
}

// A test reads only what whoever runs it may read: a reference written by hand into the definition
// (the right side of a join with nothing connected, a query's tables) meets the checks of a preview.
func TestAFlowTestReadsNoFileOfOthers(t *testing.T) {
	w := newTrashWorld(t)
	previews := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		previews++
		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"columns": [{"name": "id", "dtype": "Int64"}], "rows": [{"id": 1}]}`))
	}))
	t.Cleanup(srv.Close)
	e, err := engine.New(srv.URL, "a test fernet key, not of anything")
	if err != nil {
		t.Fatal(err)
	}
	w.d.Engine = e
	closed := w.mk("projects", row{"name": "Closed", "owner_id": w.admin.ID})
	w.mk("datasources", row{"name": "Salaries", "project_id": closed, "bucket": "data-prep", "key": "datasets/7/salaries.parquet"})
	w.mk("datasources", row{"name": "Orders", "project_id": w.folder, "bucket": "data-prep", "key": "datasets/8/orders.parquet"})
	const rows = "out/flow-tests/f1-s-aa.parquet"
	outcome := func(op, params string) map[string]any {
		t.Helper()
		// the row as it would be had it been written before the save's checks, or around them
		def := fmt.Sprintf(`{"nodes": [{"id": "s", "type": "source", "data": {"datasourceId": 1}},
			{"id": "n", "type": "operation", "data": {"opType": %q, "params": %s}}], "edges": [{"id": "e", "source": "s", "target": "n"}]}`, op, params)
		id := w.mk("flows", row{"name": "F", "project_id": w.folder, "definition": "{}", "engine": "duckdb"})
		w.mk("flow_tests", row{"flow_id": id, "name": "t", "node_id": "n", "expectations": `[{"kind": "row_count", "min": 1}]`,
			"sources": fmt.Sprintf(`{"s": {"bucket": "data-prep", "key": %q, "rows": 1, "columns": []}}`, rows)})
		q := w.d.req(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), &auth.Principal{User: *w.editor})
		tests, err := q.flowTests(id)
		if err != nil || len(tests) != 1 {
			t.Fatal(tests, err)
		}
		raw, _ := json.Marshal(q.runTest(tests[0], def, "duckdb"))
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	side := func(bucket, key string) string {
		return fmt.Sprintf(`{"source": {"bucket": %q, "key": %q}, "operations": []}`, bucket, key)
	}
	for name, c := range map[string][2]string{
		"another folder's file":         {"union", `{"right": ` + side("data-prep", "datasets/7/salaries.parquet") + `}`},
		"a folder hidden in the bucket": {"union", `{"right": ` + side("data-prep/datasets", "7/salaries.parquet") + `}`},
		"another bucket":                {"join", `{"right": ` + side("other", "datasets/8/orders.parquet") + `}`},
		"outside the managed areas":     {"union", `{"right": ` + side("data-prep", "secret/x.parquet") + `}`},
		"a query's table":               {"sql", `{"query": "SELECT * FROM t", "tables": {"t": ` + side("data-prep", "datasets/7/salaries.parquet") + `}}`},
		"inside the right side's own":   {"union", `{"right": {"source": {"bucket": "data-prep", "key": "datasets/8/orders.parquet"}, "operations": [{"type": "union", "params": {"right": ` + side("data-prep", "datasets/7/salaries.parquet") + `}}]}}`},
	} {
		out := outcome(c[0], c[1])
		if out["passed"] != false || !strings.Contains(fmt.Sprint(out["error"]), "may not read") || previews != 0 {
			t.Errorf("%s: %v, previews %d", name, out, previews)
		}
	}
	// the test's own rows, and a file of a folder they read
	for _, c := range [][2]string{{"filter", `{"column": "id", "operator": "gt", "value": 0}`}, {"union", `{"right": ` + side("data-prep", "datasets/8/orders.parquet") + `}`}} {
		if out := outcome(c[0], c[1]); out["passed"] != true {
			t.Errorf("%s: %v", c[0], out)
		}
	}
	if previews != 2 {
		t.Errorf("%d previews asked", previews)
	}
}
