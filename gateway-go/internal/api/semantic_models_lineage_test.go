package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/openlineage"
)

// A semantic model in the lineage graph (docs/specs/semantic-models.md, «Around it»): its tables are its inputs,
// the wide table it writes its output, a flow group's cell orchestrates it; who does not read a table sees a
// restricted node for it (as for a flow's or a notebook's), and the permissions' datasource of a row rule is not
// drawn for whoever cannot read it.

type lineageAnswer struct {
	Nodes []map[string]any `json:"nodes"`
	Edges []map[string]any `json:"edges"`
}

func (w *semanticWorld) lineageOf(u *auth.User) lineageAnswer {
	w.t.Helper()
	rec := w.call(u, http.MethodGet, "/lineage", nil)
	var g lineageAnswer
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &g) != nil {
		w.t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return g
}

func (g lineageAnswer) node(id string) map[string]any {
	for _, n := range g.Nodes {
		if n["id"] == id {
			return n
		}
	}
	return nil
}

func (g lineageAnswer) has(source, target, kind string) bool {
	for _, e := range g.Edges {
		if e["source"] == source && e["target"] == target && e["kind"] == kind {
			return true
		}
	}
	return false
}

func TestTheLineageDrawsAModelBetweenItsTablesAndTheTableItWrites(t *testing.T) {
	w := newSemanticWorld(t)
	hidden := w.folderOf("Hidden", w.editor)
	dim, _ := w.ds("customers", hidden)
	perms, _ := w.ds("permissions", hidden)
	rules := []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": perms, "who": "utente", "value": "cliente"}}}
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, map[string]any{
		"tables": []any{map[string]any{"alias": "customer", "datasource_id": dim,
			"join": map[string]any{"from": "sales", "on": []any{[]any{"customer_id", "id"}}}}},
		"row_rules": rules}))

	mid := fmt.Sprintf("semantic:%d", m.ID)
	facts := fmt.Sprintf("ds:%d", w.facts)

	// a draft never published: its tables are read, nothing is written yet
	g := w.lineageOf(w.editor)
	n := g.node(mid)
	meta, _ := n["meta"].(map[string]any)
	if n == nil || n["type"] != "semantic_model" || n["label"] != "Sales" || meta["published"] != false || meta["mode"] != "materialized" || meta["version"] != nil {
		t.Fatalf("the model's node: %v", n)
	}
	if !g.has(facts, mid, "read") || !g.has(fmt.Sprintf("ds:%d", dim), mid, "read") || !g.has(fmt.Sprintf("ds:%d", perms), mid, "read") {
		t.Fatalf("its tables are its inputs: %v", g.Edges)
	}

	// published and run: the wide table is its output
	w.publish(w.editor, m.ID)
	a, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("the run: %d %s", code, body)
	}
	w.finish(w.editor, a.RunID)
	var written int64
	if err := w.db.QueryRow(w.ctx, `SELECT materialized_datasource_id FROM semantic_models WHERE id = $1`, m.ID).Scan(&written); err != nil {
		t.Fatal(err)
	}
	g = w.lineageOf(w.editor)
	meta, _ = g.node(mid)["meta"].(map[string]any)
	if meta["published"] != true || meta["version"] != float64(1) || !g.has(mid, fmt.Sprintf("ds:%d", written), "publish") {
		t.Fatalf("the model's output: %v %v", meta, g.Edges)
	}

	// a cell of a flow group runs it
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flow-groups", w.folder), map[string]any{
		"name": "Nightly", "definition": map[string]any{"steps": []any{[]any{map[string]any{"kind": "semantic_model", "id": m.ID}}}}})
	if rec.Code != http.StatusCreated {
		t.Fatalf("the group: %d %s", rec.Code, rec.Body)
	}
	var grp struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &grp)
	if g = w.lineageOf(w.editor); !g.has(fmt.Sprintf("group:%d", grp.ID), mid, "orchestrate") {
		t.Fatalf("the group's cell: %v", g.Edges)
	}

	// whoever reads the model's folder and not the tables': the dimension is a restricted node, the permissions are not drawn
	g = w.lineageOf(w.viewer)
	if g.node(mid) == nil || !g.has(facts, mid, "read") {
		t.Fatalf("the viewer's graph: %v %v", g.Nodes, g.Edges)
	}
	r := g.node(fmt.Sprintf("ds:%d", dim))
	if r == nil || r["restricted"] != true || r["label"] != fmt.Sprintf("Datasource #%d", dim) || !g.has(fmt.Sprintf("ds:%d", dim), mid, "read") {
		t.Fatalf("the dimension a viewer may not read: %v", r)
	}
	if g.node(fmt.Sprintf("ds:%d", perms)) != nil || g.has(fmt.Sprintf("ds:%d", perms), mid, "read") {
		t.Fatalf("the permissions of a row rule, drawn for whoever may not read them: %v", g.Edges)
	}
	// and whoever reads no folder of the model sees nothing of it
	if g := w.lineageOf(w.stranger); g.node(mid) != nil {
		t.Fatalf("a stranger sees the model: %v", g.Nodes)
	}
	// the subgraph around a model, as the picker asks it
	rec = w.call(w.editor, http.MethodGet, fmt.Sprintf("/lineage?type=semantic&id=%d&depth=1", m.ID), nil)
	var sub struct {
		Center string `json:"center"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &sub) != nil || sub.Center != mid {
		t.Fatalf("the subgraph of a model: %d %s", rec.Code, rec.Body)
	}
}

// The run of a model is told to OpenLineage as a SQL script's: a job named after the model's folder and name, its
// tables the run read as inputs, the table it wrote as output, the version it wrote in the run's facet.
func TestTheRunOfAModelIsAnOpenLineageJobWithItsTablesAndItsOutput(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Sales", w.materialized(w.folder, nil))
	w.publish(w.editor, m.ID)
	a, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("the run: %d %s", code, body)
	}
	w.finish(w.editor, a.RunID)
	b := &openlineage.Builder{S: openlineage.Settings{Namespace: "tabularia-test"}, Q: w.db}
	events, err := b.RunEvents(w.ctx, a.RunID)
	if err != nil || len(events) != 2 {
		t.Fatalf("the events: %d %v", len(events), err)
	}
	raw, _ := json.Marshal(events[1])
	var end struct {
		EventType string `json:"eventType"`
		Job       struct {
			Name   string                    `json:"name"`
			Facets map[string]map[string]any `json:"facets"`
		} `json:"job"`
		Run struct {
			Facets map[string]map[string]any `json:"facets"`
		} `json:"run"`
		Inputs  []map[string]any `json:"inputs"`
		Outputs []map[string]any `json:"outputs"`
	}
	if err := json.Unmarshal(raw, &end); err != nil {
		t.Fatal(err)
	}
	if end.EventType != "COMPLETE" || end.Job.Facets["jobType"]["jobType"] != "SEMANTIC_MODEL" || len(end.Inputs) == 0 || len(end.Outputs) != 1 {
		t.Fatalf("the closing event: %s", raw)
	}
	if end.Run.Facets["tabularia"]["kind"] != "semantic" || end.Run.Facets["tabularia"]["version"] != float64(1) {
		t.Fatalf("the run's facet: %v", end.Run.Facets)
	}
	if want := " (semantic model)"; len(end.Job.Name) < len(want) || end.Job.Name[len(end.Job.Name)-len(want):] != want {
		t.Fatalf("the job's name: %q", end.Job.Name)
	}
}
