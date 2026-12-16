package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dashboards"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reportdef"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/versioned"
)

// What a dashboard, a report or a send that use no semantic model do is what they did in release 1.5.3: the engine is sent the
// definition as the gateway wrote it, the clicks as the browser sent them and checked (never with a `base`), and a Pushmail cell
// of such documents gives the messages it gave and asks nothing of the models.

// plainDatasets are two datasets of a datasource each, as a dashboard of the first releases has them.
func (w *semanticWorld) plainDatasets() []any {
	orders, _ := w.ds("orders_plain", w.folder)
	targets, _ := w.ds("targets_plain", w.folder)
	return []any{
		map[string]any{"name": "orders", "source": map[string]any{"kind": "datasource", "datasource_id": orders}},
		map[string]any{"name": "targets", "source": map[string]any{"kind": "datasource", "datasource_id": targets}},
	}
}

func plainTiles() []any {
	return []any{
		boardTile("bars", "chart", "orders", map[string]any{"kind": "bar", "category": "[region]", "series": []any{map[string]any{"value": "SUM([amount])"}}}),
		boardTile("kpi", "kpi", "orders", map[string]any{"value": "SUM([amount])"}),
		boardTile("goal", "chart", "targets", map[string]any{"kind": "bar", "category": "[region]", "series": []any{map[string]any{"value": "SUM([target])"}}}),
		boardTile("goal_kpi", "kpi", "targets", map[string]any{"value": "SUM([target])"}),
		boardTile("grid", "table", "orders", map[string]any{"groups": []any{map[string]any{"by": "[region]"}}, "grand_total": true,
			"columns": []any{map[string]any{"value": "[amount]", "total": "SUM([amount])"}}}),
	}
}

func TestADashboardWithNoModelIsSentToTheEngineAsItWasInRelease153(t *testing.T) {
	w := newSemanticWorld(t)
	w.tilesEngine()
	id, content, version := w.object(w.editor, "dashboards", w.folder, "Plain board")
	content["tiles"] = plainTiles()
	if rec := w.save(w.editor, "dashboards", id, content, version, w.plainDatasets()); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// clicks between datasets: on the bars (orders) and on the goal chart (targets), and on a group of the table
	clicks := []any{map[string]any{"tile": "bars", "values": []any{"Nord", "Sud"}}, map[string]any{"tile": "goal", "values": []any{"Centro"}},
		map[string]any{"tile": "grid", "on": "rows", "values": []any{"Sud"}}}
	if rec := w.call(w.viewer, http.MethodPost, fmt.Sprintf("/dashboards/%d/data", id), map[string]any{"clicks": clicks}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	body := w.eng.last(t, "/reports/tiles").Body
	// the clicks are as the browser sent them, checked: `on` said, and never a `base`
	sent, _ := json.Marshal(body["clicks"])
	want := `[{"on":"rows","tile":"bars","values":["Nord","Sud"]},{"on":"rows","tile":"goal","values":["Centro"]},{"on":"rows","tile":"grid","values":["Sud"]}]`
	if string(sent) != want {
		t.Errorf("the clicks the engine was sent:\n got %s\nwant %s", sent, want)
	}
	// the definition has the datasets it was saved with, none made by a click, and every tile keeps its dataset
	def, _ := body["definition"].(map[string]any)
	names := map[string]bool{}
	for _, d := range def["datasets"].([]any) {
		names[fmt.Sprint(d.(map[string]any)["name"])] = true
	}
	if len(names) != 2 || !names["orders"] || !names["targets"] {
		t.Errorf("the datasets of the definition: %v", names)
	}
	reads := map[string]string{}
	for _, it := range def["sections"].(map[string]any)["body"].(map[string]any)["items"].([]any) {
		reads[fmt.Sprint(it.(map[string]any)["id"])] = fmt.Sprint(it.(map[string]any)["dataset"])
	}
	if reads["bars"] != "orders" || reads["kpi"] != "orders" || reads["goal"] != "targets" || reads["goal_kpi"] != "targets" || reads["grid"] != "orders" {
		t.Errorf("what the tiles read: %v", reads)
	}
	if datasets, _ := body["datasets"].(map[string]any); len(datasets) != 2 {
		t.Errorf("%d datasets sent, want the two the dashboard has", len(datasets))
	}
}

func TestThePlanOfADashboardWithNoModelChangesNothingOfWhatItIsGiven(t *testing.T) {
	w := newSemanticWorld(t)
	board := boardOf(t, nil, []map[string]any{
		{"name": "orders", "source": map[string]any{"kind": "datasource", "datasource_id": w.facts}, "fields": []any{
			map[string]any{"name": "region", "type": "string"}, map[string]any{"name": "amount", "type": "float"}}, "calculated": []any{}},
		{"name": "targets", "source": map[string]any{"kind": "datasource", "datasource_id": w.facts}, "fields": []any{}, "calculated": []any{}}},
		boardTile("bars", "chart", "orders", map[string]any{"kind": "bar", "category": "[region]", "series": []any{map[string]any{"value": "SUM([amount])"}}}),
		boardTile("kpi", "kpi", "orders", map[string]any{"value": "SUM([amount])"}),
		boardTile("goal", "kpi", "targets", map[string]any{"value": "SUM([target])"}))
	asked := &dashboards.Asked{Clicks: clicksOf(t, `[{"tile":"bars","values":["Nord"]}]`)}
	if err := dashboards.CheckAsked(board, asked); err != nil {
		t.Fatal(err)
	}
	plan, err := dashboards.PlanOf(w.ctx, w.resolverFor(w.viewer), board, asked, nil)
	if err != nil {
		t.Fatal(err)
	}
	// the definition the engine is sent is the dashboard written as a report, and nothing else
	if got, want := compactJSON(plan.Shaped), compactJSON(reportdef.WithoutImages(dashboards.AsReport(board))); got != want {
		t.Errorf("the definition was rewritten:\n got %s\nwant %s", got, want)
	}
	// the clicks are the checked ones, with no base
	if got := compactJSON(plan.Clicks); got != `[{"tile":"bars","on":"rows","values":["Nord"]}]` {
		t.Errorf("the clicks: %s", got)
	}
	if len(plan.Model.Variants) != 0 || len(plan.Model.TileDataset) != 0 {
		t.Errorf("a click made datasets: %v %v", plan.Model.Variants, plan.Model.TileDataset)
	}
	// and what a document is laid out from does not depend on there being a plan
	if compactJSON(dashboards.LaidOut(board, plan.Model)) != compactJSON(dashboards.LaidOut(board, nil)) {
		t.Error("LaidOut with the plan of a dashboard without models differs from LaidOut without a plan")
	}
}

func compactJSON(v any) string {
	text, _ := pyjson.Dumps(v, pyjson.Options{Compact: true})
	return text
}

func TestABaseSentByTheBrowserIsRefused(t *testing.T) {
	board := boardOf(t, nil, []map[string]any{
		{"name": "orders", "source": map[string]any{"kind": "datasource", "datasource_id": 1}, "fields": []any{}, "calculated": []any{}}},
		boardTile("bars", "chart", "orders", map[string]any{"kind": "bar", "category": "[region]", "series": []any{map[string]any{"value": "COUNT()"}}}))
	for _, base := range []string{"orders", "nowhere", ""} {
		_, err := dashboards.CheckedClicks(board, clicksOf(t, fmt.Sprintf(`[{"tile":"bars","values":["Nord"],"base":%q}]`, base)))
		if err == nil || !strings.Contains(err.Error(), "A click is a tile and its values, and nothing else") {
			t.Errorf("a click with the base %q: %v", base, err)
		}
	}
	out, err := dashboards.CheckedClicks(board, clicksOf(t, `[{"tile":"bars","values":["Nord"]}]`))
	if err != nil || compactJSON(out) != `[{"tile":"bars","on":"rows","values":["Nord"]}]` {
		t.Errorf("a click as the browser sends it: %s %v", compactJSON(out), err)
	}
}

// ── a Pushmail cell of documents with no model ───────────────────────────────

// countingQuerier counts what is asked of the database.
type countingQuerier struct {
	perm.Querier
	asked []string
}

func (c *countingQuerier) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.asked = append(c.asked, sql)
	return c.Querier.Query(ctx, sql, args...)
}

func (c *countingQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	c.asked = append(c.asked, sql)
	return c.Querier.QueryRow(ctx, sql, args...)
}

func TestAPushmailOfReportsAndDashboardsOnDatasourcesSaysWhatItSaidAndAsksNothingOfTheModels(t *testing.T) {
	w := newSemanticWorld(t)
	plain, datasets := map[string]int64{}, w.plainDatasets()
	for _, kind := range []string{"reports", "dashboards"} {
		id, content, version := w.object(w.editor, kind, w.folder, "Plain "+kind)
		if kind == "dashboards" {
			content["tiles"] = plainTiles()
		}
		if rec := w.save(w.editor, kind, id, content, version, datasets); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", kind, rec.Code, rec.Body)
		}
		plain[kind] = id
	}
	conn := w.mk("connections", row{"name": "mail of plain documents", "project_id": w.folder, "db_type": "smtp"})
	cfg := func(extra map[string]any) pyjson.Object {
		raw, _ := json.Marshal(map[string]any{"to": []string{"anna@acme.example"}, "connectionId": conn,
			"reports":    []any{map[string]any{"reportId": plain["reports"], "fileName": "r"}},
			"dashboards": []any{map[string]any{"dashboardId": plain["dashboards"], "fileName": "d"}}})
		v, _ := pyjson.Loads(string(raw))
		out := v.(pyjson.Object)
		for k, x := range extra {
			b, _ := json.Marshal(x)
			xv, _ := pyjson.Loads(string(b))
			out = out.Set(k, xv)
		}
		return out
	}
	errsOf := func(c pyjson.Object) string {
		t.Helper()
		errs, err := w.d.pushmailErrors(w.ctx, w.editor, c, nil)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(errs, "\n")
	}
	if got := errsOf(cfg(nil)); got != "" {
		t.Errorf("documents on datasources said: %s", got)
	}
	missing := plain["reports"] + 1000
	for _, c := range []struct {
		name string
		cfg  pyjson.Object
		want string
	}{
		{"a report that is not there", cfg(map[string]any{"reports": []any{map[string]any{"reportId": missing, "fileName": "r"}}}),
			fmt.Sprintf("pushmail «Pushmail»: report %d not found", missing)},
		{"a file with no name", cfg(map[string]any{"dashboards": []any{map[string]any{"dashboardId": plain["dashboards"], "fileName": " "}}}),
			"pushmail «Pushmail»: give the file of dashboard 1 a name"},
		{"two reports in the body", cfg(map[string]any{"reports": []any{
			map[string]any{"reportId": plain["reports"], "fileName": "a", "inBody": true}, map[string]any{"reportId": plain["reports"], "fileName": "b", "inBody": true}}}),
			"pushmail «Pushmail»: only one report can go in the email's body"},
		{"a report to choose", cfg(map[string]any{"reports": []any{map[string]any{"fileName": "r"}}}), "pushmail «Pushmail»: choose the report 1"},
	} {
		if got := errsOf(c.cfg); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
	// no query of the models: the check of the row rules never reads a model for a document that asks none
	count := &countingQuerier{Querier: w.d.DB}
	for _, kind := range []string{"reports", "dashboards"} {
		_, def, err := w.d.visibleDocument(w.ctx, perm.For(w.d.DB, w.editor), map[string]*versioned.Kind{"reports": reports.Kind, "dashboards": dashboards.Kind}[kind], plain[kind])
		if err != nil {
			t.Fatal(err)
		}
		if kind == "dashboards" {
			def = dashboards.AsReport(def)
		}
		ruled, err := reports.RuleReads(w.ctx, count, perm.For(count, w.editor), def)
		if err != nil || len(ruled) != 0 {
			t.Errorf("%s: %v %v", kind, ruled, err)
		}
	}
	if len(count.asked) != 0 {
		t.Errorf("a document with no model asked the database %d times: %v", len(count.asked), count.asked)
	}
}
