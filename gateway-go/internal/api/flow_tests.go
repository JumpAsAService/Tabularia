package api

// The tests of a flow (docs/specs/flow-tests.md): test rows standing in for its sources, the node
// checked, what its result must be. They run on the draft, with the engine's preview on the test
// rows, and the gateway judges the expectations; every publication runs them first.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowresolver"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/objects"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

const (
	testRowsMax     = 200   // a source's test rows
	testResultLimit = 1_000 // the most rows of a checked node's result: the most the engine's preview gives
)

func init() {
	register("flow_tests", func(d *Deps) []server.Route {
		a := func(pattern string, h func(http.ResponseWriter, *http.Request, *auth.Principal)) http.Handler {
			return server.Authed(d.Auth, pattern, h)
		}
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/flows/{flow_id}/tests", Handler: a("/flows/{flow_id}/tests", d.listFlowTests)},
			{Method: http.MethodPost, Pattern: "/flows/{flow_id}/tests", Handler: a("/flows/{flow_id}/tests", d.createFlowTest)},
			{Method: http.MethodPost, Pattern: "/flows/{flow_id}/tests/run", Handler: a("/flows/{flow_id}/tests/run", d.runFlowTests)},
			{Method: http.MethodPatch, Pattern: "/flow-tests/{test_id}", Handler: a("/flow-tests/{test_id}", d.updateFlowTest)},
			{Method: http.MethodDelete, Pattern: "/flow-tests/{test_id}", Handler: a("/flow-tests/{test_id}", d.deleteFlowTest)},
		}
	})
}

// TestRule is one expectation on the checked node's result.
type TestRule struct {
	Kind    string   `json:"kind"` // row_count | not_null | unique | accepted_values | range
	Column  string   `json:"column,omitempty"`
	Columns []string `json:"columns,omitempty"`
	Values  []any    `json:"values,omitempty"`
	Min     any      `json:"min,omitempty"`
	Max     any      `json:"max,omitempty"`
}

// TestExpected is the expected result: its columns and rows.
type TestExpected struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
}

// TestSource is a source node's test rows, written in the engine's storage.
type TestSource struct {
	Bucket  string `json:"bucket"`
	Key     string `json:"key"`
	Rows    int64  `json:"rows"`
	Columns []any  `json:"columns"`
}

// RuleOutcome is what a rule found.
type RuleOutcome struct {
	Rule   TestRule `json:"rule"`
	Passed bool     `json:"passed"`
	Found  string   `json:"found,omitempty"`
}

// TestOutcome is a test's run.
type TestOutcome struct {
	TestID   int64         `json:"test_id"`
	Name     string        `json:"name"`
	Passed   bool          `json:"passed"`
	Error    string        `json:"error,omitempty"`
	Rows     int64         `json:"rows"`
	Rules    []RuleOutcome `json:"rules"`
	Expected *RuleOutcome  `json:"expected,omitempty"`
	At       string        `json:"at"`
}

// FlowTestOut is a test as the routes answer it.
type FlowTestOut struct {
	ID           int64                 `json:"id"`
	FlowID       int64                 `json:"flow_id"`
	Name         string                `json:"name"`
	NodeID       string                `json:"node_id"`
	Sources      map[string]TestSource `json:"sources"`
	Expectations []TestRule            `json:"expectations"`
	Expected     *TestExpected         `json:"expected"`
	LastOutcome  *TestOutcome          `json:"last_outcome"`
	LastRunAt    *string               `json:"last_run_at"`
	UpdatedAt    *string               `json:"updated_at"`
}

type flowTestRow struct {
	ID, FlowID            int64
	Name, NodeID          string
	Sources, Expectations string
	Expected, LastOutcome *string
	LastRunAt             *time.Time
	UpdatedAt             time.Time
}

const flowTestColumns = `id, flow_id, name, node_id, sources, expectations, expected, last_outcome, last_run_at, updated_at`

func scanFlowTest(row pgx.Row) (*flowTestRow, error) {
	var t flowTestRow
	err := row.Scan(&t.ID, &t.FlowID, &t.Name, &t.NodeID, &t.Sources, &t.Expectations, &t.Expected, &t.LastOutcome,
		&t.LastRunAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

func (t *flowTestRow) out() FlowTestOut {
	o := FlowTestOut{ID: t.ID, FlowID: t.FlowID, Name: t.Name, NodeID: t.NodeID, Sources: map[string]TestSource{},
		Expectations: []TestRule{}, LastRunAt: isoPtr(t.LastRunAt), UpdatedAt: iso(t.UpdatedAt)}
	_ = json.Unmarshal([]byte(t.Sources), &o.Sources)
	_ = json.Unmarshal([]byte(t.Expectations), &o.Expectations)
	if t.Expected != nil {
		var e TestExpected
		if json.Unmarshal([]byte(*t.Expected), &e) == nil {
			o.Expected = &e
		}
	}
	if t.LastOutcome != nil {
		var oc TestOutcome
		if json.Unmarshal([]byte(*t.LastOutcome), &oc) == nil {
			o.LastOutcome = &oc
		}
	}
	return o
}

func (q *request) flowTests(flowID int64) ([]*flowTestRow, error) {
	rows, err := q.d.DB.Query(q.ctx, `SELECT `+flowTestColumns+` FROM flow_tests WHERE flow_id = $1 ORDER BY id`, flowID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*flowTestRow{}
	for rows.Next() {
		t, err := scanFlowTest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// openFlow is a flow the person may open with the capability asked on its folder.
func (q *request) openFlow(id int64, c perm.Capability) *flowRow {
	f := q.flow(id)
	if f == nil || !q.ensure(f.ProjectID, c) || q.refused(q.acc.EnsureCanOpen(q.ctx, f.Definition)) {
		return nil
	}
	return f
}

func (d *Deps) listFlowTests(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "flow_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	if f := q.openFlow(ids[0], perm.View); f == nil {
		return
	}
	tests, err := q.flowTests(ids[0])
	if err != nil {
		q.fail(err)
		return
	}
	out := make([]FlowTestOut, len(tests))
	for i, t := range tests {
		out[i] = t.out()
	}
	server.JSON(w, http.StatusOK, out)
}

// testBody is what makes or changes a test.
type testBody struct {
	Name    *string `json:"name"`
	NodeID  *string `json:"node_id"`
	Sources map[string]struct {
		Columns []map[string]string `json:"columns"`
		Rows    [][]any             `json:"rows"`
	} `json:"sources"`
	Expectations  *[]TestRule   `json:"expectations"`
	Expected      *TestExpected `json:"expected"`
	ClearExpected bool          `json:"clear_expected"`
}

func readTestBody(w http.ResponseWriter, r *http.Request) (*testBody, *auth.Refusal) {
	var b testBody
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	dec.UseNumber()
	if err := dec.Decode(&b); err != nil && !errors.Is(err, io.EOF) {
		return nil, &auth.Refusal{Status: 422, Detail: "The test is not JSON, or larger than 4 MB"}
	}
	return &b, nil
}

var ruleKinds = map[string]bool{"row_count": true, "not_null": true, "unique": true, "accepted_values": true, "range": true}

func checkRules(rules []TestRule) *auth.Refusal {
	if len(rules) > 100 {
		return &auth.Refusal{Status: 422, Detail: "A test has at most 100 expectations"}
	}
	for i, rule := range rules {
		if !ruleKinds[rule.Kind] {
			return &auth.Refusal{Status: 422, Detail: fmt.Sprintf("Expectation %d: «%s» is not a kind of expectation", i+1, rule.Kind)}
		}
		switch rule.Kind {
		case "not_null", "accepted_values", "range":
			if strings.TrimSpace(rule.Column) == "" {
				return &auth.Refusal{Status: 422, Detail: fmt.Sprintf("Expectation %d needs its column", i+1)}
			}
		case "unique":
			if len(rule.Columns) == 0 {
				return &auth.Refusal{Status: 422, Detail: fmt.Sprintf("Expectation %d needs its columns", i+1)}
			}
		}
		if (rule.Kind == "row_count" || rule.Kind == "range") && rule.Min == nil && rule.Max == nil {
			return &auth.Refusal{Status: 422, Detail: fmt.Sprintf("Expectation %d needs a least or a most", i+1)}
		}
	}
	return nil
}

var unsafeKeyPart = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// writeTestRows writes each source's rows through the engine; the keys, per node.
func (q *request) writeTestRows(f *flowRow, sources map[string]struct {
	Columns []map[string]string `json:"columns"`
	Rows    [][]any             `json:"rows"`
}) (map[string]TestSource, *auth.Refusal, error) {
	flowID := f.ID
	// only the flow's own source nodes have test rows
	own := map[string]bool{}
	if parsed, err := pyjson.Loads(orEmptyObject(f.Definition)); err == nil {
		nodes, _ := pyjson.Obj(parsed).Value("nodes").([]any)
		for _, n := range nodes {
			if node := pyjson.Obj(n); node.Value("type") == "source" {
				own[pyjson.Str(node.Value("id"))] = true
			}
		}
	}
	for node := range sources {
		if !own[node] {
			return nil, &auth.Refusal{Status: 422, Detail: fmt.Sprintf("The flow has no source node %q", node)}, nil
		}
	}
	for _, s := range sources {
		if len(s.Rows) > testRowsMax {
			return nil, &auth.Refusal{Status: 422, Detail: fmt.Sprintf("A test holds at most %d rows a source", testRowsMax)}, nil
		}
	}
	out := map[string]TestSource{}
	// a source that fails: the ones written before it leave the storage (copies of real rows)
	failed := func() {
		written := make([]TestSource, 0, len(out))
		for _, w := range out {
			written = append(written, w)
		}
		q.dropTestRows(written)
	}
	for node, s := range sources {
		var nonce [6]byte
		_, _ = rand.Read(nonce[:])
		key := fmt.Sprintf("out/flow-tests/f%d-%s-%s.parquet", flowID, unsafeKeyPart.ReplaceAllString(node, "_"), hex.EncodeToString(nonce[:]))
		// a plain map: the columns and rows are Go values (pyjson would refuse their maps)
		resp, raw, err := q.d.Engine.JSON(q.ctx, http.MethodPost, "/files/rows-to-parquet", map[string]any{
			"key": key, "bucket": q.d.Config.EngineBucket, "columns": s.Columns, "rows": s.Rows})
		if err != nil {
			failed()
			return nil, nil, err
		}
		if resp.StatusCode >= 400 {
			failed()
			why, _ := scEngineDetail(raw)
			return nil, &auth.Refusal{Status: 422, Detail: fmt.Sprintf("The test rows of %s: %s", node, why)}, nil
		}
		var written struct {
			Bucket  string `json:"bucket"`
			Key     string `json:"key"`
			Rows    int64  `json:"rows"`
			Columns []any  `json:"columns"`
		}
		if err := json.Unmarshal(raw, &written); err != nil {
			failed()
			return nil, nil, err
		}
		out[node] = TestSource{Bucket: written.Bucket, Key: written.Key, Rows: written.Rows, Columns: written.Columns}
	}
	return out, nil, nil
}

func (d *Deps) createFlowTest(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "flow_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	f := q.openFlow(ids[0], perm.Edit)
	if f == nil {
		return
	}
	b, ref := readTestBody(w, r)
	if q.refused(ref, nil) {
		return
	}
	name := ""
	if b.Name != nil {
		name = strings.TrimSpace(*b.Name)
	}
	if name == "" || b.NodeID == nil || strings.TrimSpace(*b.NodeID) == "" {
		q.refuse(422, "A test needs a name and the node it checks")
		return
	}
	rules := []TestRule{}
	if b.Expectations != nil {
		rules = *b.Expectations
	}
	if q.refused(checkRules(rules), nil) {
		return
	}
	sources, ref, err := q.writeTestRows(f, b.Sources)
	if q.refused(ref, err) {
		return
	}
	srcJSON, _ := json.Marshal(sources)
	rulesJSON, _ := json.Marshal(rules)
	var expected *string
	if b.Expected != nil {
		e, _ := json.Marshal(b.Expected)
		s := string(e)
		expected = &s
	}
	now := time.Now().UTC()
	t, err := scanFlowTest(d.DB.QueryRow(q.ctx, `INSERT INTO flow_tests (flow_id, name, node_id, sources, expectations, expected,
		created_by, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8) RETURNING `+flowTestColumns,
		f.ID, name, strings.TrimSpace(*b.NodeID), string(srcJSON), string(rulesJSON), expected, p.User.ID, now))
	if err != nil {
		q.dropTestRows(testRowKeys(string(srcJSON)))
		q.fail(err)
		return
	}
	q.audit(audit.Event{Action: "flow.test.create", TargetType: strp("flow"), TargetID: &f.ID, TargetLabel: &f.Name,
		Detail: pyjson.Object{{Key: "test_id", Value: t.ID}, {Key: "name", Value: name}}})
	server.JSON(w, http.StatusCreated, t.out())
}

// testOf is a test and its flow, with the capability asked on the flow's folder.
func (q *request) testOf(id int64, c perm.Capability) (*flowTestRow, *flowRow) {
	t, err := scanFlowTest(q.d.DB.QueryRow(q.ctx, `SELECT `+flowTestColumns+` FROM flow_tests WHERE id = $1`, id))
	if err != nil {
		q.fail(err)
		return nil, nil
	}
	if t == nil {
		q.refuse(http.StatusNotFound, "Test not found")
		return nil, nil
	}
	f := q.openFlow(t.FlowID, c)
	if f == nil {
		return nil, nil
	}
	return t, f
}

func (d *Deps) updateFlowTest(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "test_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	t, f := q.testOf(ids[0], perm.Edit)
	if t == nil {
		return
	}
	b, ref := readTestBody(w, r)
	if q.refused(ref, nil) {
		return
	}
	if b.Name != nil {
		if n := strings.TrimSpace(*b.Name); n != "" {
			t.Name = n
		}
	}
	if b.NodeID != nil && strings.TrimSpace(*b.NodeID) != "" {
		t.NodeID = strings.TrimSpace(*b.NodeID)
	}
	if b.Expectations != nil {
		if q.refused(checkRules(*b.Expectations), nil) {
			return
		}
		raw, _ := json.Marshal(*b.Expectations)
		t.Expectations = string(raw)
	}
	var replaced, fresh []TestSource
	if len(b.Sources) > 0 {
		written, ref, err := q.writeTestRows(f, b.Sources)
		if q.refused(ref, err) {
			return
		}
		for _, v := range written {
			fresh = append(fresh, v)
		}
		held := map[string]TestSource{}
		_ = json.Unmarshal([]byte(t.Sources), &held)
		for k, v := range written {
			if old, had := held[k]; had && old.Key != "" && old.Key != v.Key {
				replaced = append(replaced, old)
			}
			held[k] = v
		}
		raw, _ := json.Marshal(held)
		t.Sources = string(raw)
	}
	if b.ClearExpected {
		t.Expected = nil
	} else if b.Expected != nil {
		raw, _ := json.Marshal(b.Expected)
		s := string(raw)
		t.Expected = &s
	}
	t, err := scanFlowTest(d.DB.QueryRow(q.ctx, `UPDATE flow_tests SET name = $2, node_id = $3, sources = $4, expectations = $5,
		expected = $6, updated_at = $7 WHERE id = $1 RETURNING `+flowTestColumns, t.ID, t.Name, t.NodeID, t.Sources, t.Expectations,
		t.Expected, time.Now().UTC()))
	if err != nil {
		q.dropTestRows(fresh)
		q.fail(err)
		return
	}
	if t == nil {
		q.dropTestRows(fresh)
		server.Refuse(w, &auth.Refusal{Status: 404, Detail: "Test not found"}) // deleted meanwhile
		return
	}
	q.dropTestRows(replaced)
	q.audit(audit.Event{Action: "flow.test.update", TargetType: strp("flow"), TargetID: &f.ID, TargetLabel: &f.Name,
		Detail: pyjson.Object{{Key: "test_id", Value: t.ID}, {Key: "name", Value: t.Name}}})
	server.JSON(w, http.StatusOK, t.out())
}

func (d *Deps) deleteFlowTest(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "test_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	t, f := q.testOf(ids[0], perm.Edit)
	if t == nil {
		return
	}
	if _, err := d.DB.Exec(q.ctx, `DELETE FROM flow_tests WHERE id = $1`, t.ID); err != nil {
		q.fail(err)
		return
	}
	q.dropTestRows(testRowKeys(t.Sources))
	q.audit(audit.Event{Action: "flow.test.delete", TargetType: strp("flow"), TargetID: &f.ID, TargetLabel: &f.Name,
		Detail: pyjson.Object{{Key: "test_id", Value: t.ID}, {Key: "name", Value: t.Name}}})
	w.WriteHeader(http.StatusNoContent)
}

// runTestsBody says which test to run; none: all the flow's.
type runTestsBody struct {
	TestID *int64 `json:"test_id"`
}

func (d *Deps) runFlowTests(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "flow_id")
	if !ok {
		return
	}
	var body runTestsBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		server.Refuse(w, &auth.Refusal{Status: 422, Detail: "The request is not JSON"})
		return
	}
	q := d.req(w, r, p)
	f := q.openFlow(ids[0], perm.View)
	if f == nil {
		return
	}
	outcomes, err := q.runTests(f, f.Definition, body.TestID)
	if err != nil {
		q.fail(err)
		return
	}
	if body.TestID != nil && len(outcomes) == 0 {
		server.Refuse(w, &auth.Refusal{Status: http.StatusNotFound, Detail: "Test not found"}) // not this flow's
		return
	}
	server.JSON(w, http.StatusOK, outcomes)
}

// runTests runs the flow's tests (one, when testID is given) on `definition` and records each
// outcome on its test.
func (q *request) runTests(f *flowRow, definition string, testID *int64) ([]TestOutcome, error) {
	tests, err := q.flowTests(f.ID)
	if err != nil {
		return nil, err
	}
	out := []TestOutcome{}
	for _, t := range tests {
		if testID != nil && t.ID != *testID {
			continue
		}
		o := q.runTest(t, definition, f.Engine)
		raw, _ := json.Marshal(o)
		if _, err := q.d.DB.Exec(q.ctx, `UPDATE flow_tests SET last_outcome = $2, last_run_at = $3 WHERE id = $1`,
			t.ID, string(raw), time.Now().UTC()); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// runTest is one test on `definition`: its sources replaced by the test rows, the checked node's
// result asked of the engine as a preview, the expectations judged on it.
func (q *request) runTest(t *flowTestRow, definition, engine string) TestOutcome {
	o := TestOutcome{TestID: t.ID, Name: t.Name, Rules: []RuleOutcome{}, At: *iso(time.Now().UTC())}
	fail := func(msg string) TestOutcome {
		o.Error, o.Passed = msg, false
		return o
	}
	sources := map[string]TestSource{}
	_ = json.Unmarshal([]byte(t.Sources), &sources)
	parsed, err := pyjson.Loads(orEmptyObject(definition))
	if err != nil {
		return fail("the flow's definition is not valid JSON")
	}
	nodes, _ := pyjson.Obj(parsed).Value("nodes").([]any)
	found := false
	for i, n := range nodes {
		node := pyjson.Obj(n)
		id := pyjson.Str(node.Value("id"))
		if id == t.NodeID {
			found = true
		}
		if node.Value("type") != "source" {
			continue
		}
		data := pyjson.Obj(pyjson.Or(node.Value("data"), pyjson.Object{}))
		if s, ok := sources[id]; ok {
			// the test rows stand in for the source's data: no datasource, no sample; its filters
			// stay, since the rows were taken before them
			data = data.Set("datasourceId", nil).Set("parquetKey", s.Key).Set("bucket", s.Bucket).Set("sample", nil)
			nodes[i] = node.Set("data", data)
		} else if pyjson.Truthy(data.Value("datasourceId")) || pyjson.Truthy(data.Value("parquetKey")) {
			// a source with no test rows would read real data: the test says so instead
			data = data.Set("datasourceId", nil).Set("parquetKey", nil)
			nodes[i] = node.Set("data", data)
		}
	}
	if !found {
		return fail(fmt.Sprintf("the node %s it checks is no longer in the flow", t.NodeID))
	}
	noReal := func(any) (*flowresolver.Source, error) { return nil, nil }
	src, ops, err := flowresolver.ResolveChain(parsed, t.NodeID, noReal, flowresolver.Mode{})
	if err != nil || src == nil {
		return fail("a source of the checked node has no test rows: make the test again with the flow's sources")
	}
	// the checks of every preview and run: the definition may hold a reference to a file written by
	// hand (the right side of a join with nothing connected, a query's tables), and what a rule
	// found is shown to whoever runs the test
	read := pyjson.Object{{Key: "bucket", Value: src.Bucket}, {Key: "input_key", Value: src.Key}, {Key: "operations", Value: ops}}
	ref, err := objects.EnsureReadsPinned(q.ctx, q.c, read, q.d.Config.EngineBucket)
	if ref == nil && err == nil {
		ref, err = objects.EnsureCanReadKeys(q.ctx, q.c, q.d.DB, &q.p.User, objects.CollectStorageKeys(read))
	}
	if err != nil {
		q.d.Log.Error("flow test: the right to read its files", "test", t.ID, "err", err)
		return fail("the right to read the files of the checked node could not be checked: run the test again")
	}
	if ref != nil {
		return fail("the checked node reads a file you may not read: " + pyjson.Str(ref.Detail))
	}
	resp, raw, err := q.d.Engine.JSON(q.ctx, http.MethodPost, "/tasks/preview", append(read, pyjson.Object{{Key: "limit", Value: testResultLimit},
		{Key: "no_cache", Value: true}, {Key: "engine", Value: nilIfBlank(engine)}}...))
	if err != nil {
		return fail("the engine is not answering: " + err.Error())
	}
	if resp.StatusCode >= 400 {
		why, _ := scEngineDetail(raw)
		return fail("the flow failed on the test rows: " + scClip(why, 500))
	}
	var result struct {
		Columns []struct {
			Name string `json:"name"`
		} `json:"columns"`
		Rows      []map[string]any `json:"rows"`
		Truncated bool             `json:"truncated"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&result); err != nil {
		return fail("the engine's answer is not a preview")
	}
	o.Rows = int64(len(result.Rows))
	if result.Truncated {
		// the preview stopped there: counts and the expected result would be judged on a part
		return fail(fmt.Sprintf("the checked node gives more than %d rows on the test rows, the most a test reads: make the test with fewer rows", testResultLimit))
	}
	rules := []TestRule{}
	_ = json.Unmarshal([]byte(t.Expectations), &rules)
	o.Passed = true
	present := map[string]bool{}
	for _, c := range result.Columns {
		present[c.Name] = true
	}
	for _, rule := range rules {
		ro := judge(rule, present, result.Rows)
		o.Passed = o.Passed && ro.Passed
		o.Rules = append(o.Rules, ro)
	}
	if t.Expected != nil {
		var e TestExpected
		if json.Unmarshal([]byte(*t.Expected), &e) == nil {
			names := make([]string, len(result.Columns))
			for i, c := range result.Columns {
				names[i] = c.Name
			}
			ro := sameRows(e, names, result.Rows)
			o.Expected = &ro
			o.Passed = o.Passed && ro.Passed
		}
	}
	return o
}

// number is a JSON value as a number, when it is one (or a text of one).
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

// compare is a's order against b: numbers as numbers, anything else as its text (an ISO date
// or time compares as text).
func compare(a, b any) int {
	if x, ok := number(a); ok {
		if y, ok := number(b); ok {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		}
	}
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}

// accepted says whether a result's value is an accepted one: a text is compared as text («01» is
// not 1), a number as a number; NaN is never accepted.
func accepted(v, a any) bool {
	if text, ok := v.(string); ok {
		return !isNaN(text) && text == fmt.Sprint(a)
	}
	if isNaN(v) {
		return false
	}
	return compare(v, a) == 0
}

// isNaN says whether a value is not a number the preview wrote as one (NaN, written as a text).
func isNaN(v any) bool {
	f, ok := number(v)
	return ok && math.IsNaN(f)
}

// judge is one rule on the rows.
func judge(rule TestRule, present map[string]bool, rows []map[string]any) RuleOutcome {
	ro := RuleOutcome{Rule: rule}
	// a column the result no longer has fails the rule (renamed or dropped: what a test is for)
	if (rule.Kind == "accepted_values" || rule.Kind == "range" || rule.Kind == "not_null") && !present[rule.Column] {
		ro.Found = fmt.Sprintf("no column %s", rule.Column)
		return ro
	}
	if rule.Kind == "unique" {
		for _, c := range rule.Columns {
			if !present[c] {
				ro.Found = fmt.Sprintf("no column %s", c)
				return ro
			}
		}
	}
	switch rule.Kind {
	case "row_count":
		n := int64(len(rows))
		ro.Passed = (rule.Min == nil || compare(n, rule.Min) >= 0) && (rule.Max == nil || compare(n, rule.Max) <= 0)
		ro.Found = fmt.Sprintf("%d rows", n)
	case "not_null":
		empty := 0
		for _, r := range rows {
			if v, ok := r[rule.Column]; !ok || v == nil {
				empty++
			}
		}
		ro.Passed, ro.Found = empty == 0, fmt.Sprintf("%d empty", empty)
	case "unique":
		seen, repeated := map[string]bool{}, 0
		for _, r := range rows {
			key := make([]any, len(rule.Columns))
			for i, c := range rule.Columns {
				key[i] = r[c]
			}
			k, _ := json.Marshal(key)
			if seen[string(k)] {
				repeated++
			}
			seen[string(k)] = true
		}
		ro.Passed, ro.Found = repeated == 0, fmt.Sprintf("%d repeated", repeated)
	case "accepted_values":
		var others []string
		for _, r := range rows {
			v := r[rule.Column]
			if v == nil {
				continue
			}
			ok := false
			for _, a := range rule.Values {
				if accepted(v, a) {
					ok = true
					break
				}
			}
			if !ok && len(others) < 5 {
				others = append(others, fmt.Sprint(v))
			}
		}
		ro.Passed = len(others) == 0
		if !ro.Passed {
			ro.Found = "also " + strings.Join(others, ", ")
		}
	case "range":
		outside := 0
		for _, r := range rows {
			v := r[rule.Column]
			if v == nil {
				continue
			}
			if isNaN(v) || (rule.Min != nil && compare(v, rule.Min) < 0) || (rule.Max != nil && compare(v, rule.Max) > 0) {
				outside++
			}
		}
		ro.Passed, ro.Found = outside == 0, fmt.Sprintf("%d outside", outside)
	}
	return ro
}

// sameRows says whether the rows are the expected ones: the same columns and the same rows, in
// any order.
func sameRows(e TestExpected, columns []string, rows []map[string]any) RuleOutcome {
	ro := RuleOutcome{Rule: TestRule{Kind: "expected"}}
	if !sameColumnNames(e.Columns, columns) {
		ro.Found = fmt.Sprintf("columns %s, expected %s", strings.Join(columns, ", "), strings.Join(e.Columns, ", "))
		return ro
	}
	encode := func(values []any) string {
		parts := make([]string, len(values))
		for i, v := range values {
			if v == nil {
				parts[i] = "\x00null"
				continue
			}
			if _, text := v.(string); !text {
				if f, ok := number(v); ok {
					parts[i] = strconv.FormatFloat(f, 'g', -1, 64)
					continue
				}
			}
			switch v.(type) {
			case []any, map[string]any:
				b, _ := json.Marshal(canonical(v)) // nested values: their numbers written one way
				parts[i] = "json:" + string(b)
				continue
			}
			parts[i] = fmt.Sprintf("%T:%v", v, v) // "1" and 1, "true" and true differ
		}
		return strings.Join(parts, "\x1f")
	}
	want := make([]string, len(e.Rows))
	for i, r := range e.Rows {
		want[i] = encode(r)
	}
	got := make([]string, len(rows))
	for i, r := range rows {
		values := make([]any, len(e.Columns))
		for j, c := range e.Columns {
			values[j] = r[c]
		}
		got[i] = encode(values)
	}
	sort.Strings(want)
	sort.Strings(got)
	ro.Passed = len(want) == len(got)
	missing, extra := 0, 0
	i, j := 0, 0
	for i < len(want) && j < len(got) {
		switch strings.Compare(want[i], got[j]) {
		case 0:
			i++
			j++
		case -1:
			missing++
			i++
		default:
			extra++
			j++
		}
	}
	missing += len(want) - i
	extra += len(got) - j
	ro.Passed = missing == 0 && extra == 0
	if !ro.Passed {
		ro.Found = fmt.Sprintf("%d expected rows missing, %d rows not expected", missing, extra)
	}
	return ro
}

// sameColumnNames says whether two lists hold the same columns, in any order.
func sameColumnNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, c := range a {
		seen[c]++
	}
	for _, c := range b {
		if seen[c] == 0 {
			return false
		}
		seen[c]--
	}
	return true
}

// canonical is a nested value with its numbers as float64, so that 1e+06 and 1000000 are one.
func canonical(v any) any {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = canonical(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = canonical(e)
		}
		return out
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f
		}
	case int64:
		return float64(x)
	}
	return v
}

// flowTestsReason is how the queue of the files to delete names the test rows of a flow in the
// trash.
func flowTestsReason(flow int64) string { return "flow " + strconv.FormatInt(flow, 10) + " tests" }

// testRowKeys are the files of a test's rows.
func testRowKeys(sources string) []TestSource {
	held := map[string]TestSource{}
	_ = json.Unmarshal([]byte(sources), &held)
	out := make([]TestSource, 0, len(held))
	for _, s := range held {
		if s.Key != "" {
			out = append(out, s)
		}
	}
	return out
}

// queueTestRows queues the files of a flow's tests' rows, in the transaction that moves the flow
// to the trash: for the trash's days (inTrash) and the grace of always.
func (q *request) queueTestRows(tx pgx.Tx, flowID int64, inTrash bool) error {
	rows, err := tx.Query(q.ctx, `SELECT sources FROM flow_tests WHERE flow_id = $1`, flowID)
	if err != nil {
		return err
	}
	var all []TestSource
	for rows.Next() {
		var sources string
		if err := rows.Scan(&sources); err != nil {
			rows.Close()
			return err
		}
		all = append(all, testRowKeys(sources)...)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := time.Now().UTC()
	grace := q.d.blobGrace()
	if inTrash {
		grace += time.Duration(q.d.trashDays()) * 24 * time.Hour
	}
	for _, s := range all {
		if _, err := tx.Exec(q.ctx, `INSERT INTO pending_blob_deletions (bucket, key, reason, delete_after, created_at, with_parts)
			VALUES ($1, $2, $3, $4, $5, false)`, s.Bucket, s.Key, flowTestsReason(flowID), now.Add(grace), now); err != nil {
			return err
		}
	}
	return nil
}

// dropTestRows queues the files no test points at any more (a test's rows replaced, a test
// deleted).
func (q *request) dropTestRows(gone []TestSource) {
	if len(gone) == 0 {
		return
	}
	err := pgx.BeginFunc(q.ctx, q.d.DB, func(tx pgx.Tx) error {
		for _, s := range gone {
			if err := q.dropObject(tx, s.Bucket, s.Key, "flow test rows replaced or deleted"); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		q.d.Log.Warn("flow tests: the old rows not queued for deletion", "err", err)
	}
}
