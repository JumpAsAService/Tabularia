package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dashboards"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/enginepolicy"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/sharelinks"
)

// A dashboard or a report reads a dataset of a model with the identity of whoever looks (docs/specs/semantic-model-consumers.md,
// piece 6): the preparation of the question stops at the payload, as the question route's tests do; the engine's rows are
// the Python tests'.

// defOf is a definition with these datasets (and parameters, when given), as the resolver reads it.
func defOf(t *testing.T, params []any, datasets ...map[string]any) pyjson.Object {
	t.Helper()
	ds := make([]any, 0, len(datasets))
	for _, d := range datasets {
		ds = append(ds, d)
	}
	raw, err := json.Marshal(map[string]any{"v": 1, "locale": "en", "parameters": params, "datasets": ds})
	if err != nil {
		t.Fatal(err)
	}
	v, err := pyjson.Loads(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	return v.(pyjson.Object)
}

// resolverFor is what reads for the person, the way a screen builds it.
func (w *semanticWorld) resolverFor(u *auth.User) *reports.Resolver {
	return &reports.Resolver{Q: w.d.DB, C: perm.For(w.d.DB, u), Engine: w.d.Engine, Log: w.d.Log, SQL: w.d.SQL, Models: semanticDatasets{w.d}}
}

// semanticOf is the `{"semantic": …}` a dataset was resolved to.
func semanticOf(t *testing.T, datasets pyjson.Object, name string) pyjson.Object {
	t.Helper()
	got := pyjson.Obj(datasets.Value(name))
	sem, ok := got.Value("semantic").(pyjson.Object)
	if !ok {
		t.Fatalf("the dataset «%s» resolved to %v, not {\"semantic\": …}", name, got)
	}
	return sem
}

// ruledModel is a published model whose rows depend on who asks.
func (w *semanticWorld) ruledModel(name string) semanticAnswer {
	w.t.Helper()
	hr := w.folderOf("HR "+name, w.editor)
	permsID, _ := w.ds("who_sees_what_"+name, hr)
	m := w.create(w.editor, w.folder, name, w.model(map[string]any{"row_rules": []any{map[string]any{
		"attribute": "Cliente", "permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, m.ID)
	return m
}

func TestTheResolverPreparesTheModelForTheCheckerItReadsFor(t *testing.T) {
	w := newSemanticWorld(t)
	g := w.mk("groups", row{"name": "analisti"})
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": g})
	ceo := w.mk("groups", row{"name": "ceo@azienda.it"}) // a group named like an e-mail is never sent
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": ceo})
	m := w.ruledModel("Ruled")
	d := modelDataset("d", m.ID, map[string]any{"filters": []any{map[string]any{"attribute": "Cliente", "op": "=", "value": "SECRETVALUE"}}})
	def := defOf(t, nil, d)

	askers := map[string]string{}
	for _, u := range []*auth.User{w.viewer, w.editor, w.admin} {
		datasets, err := w.resolverFor(u).ResolveDatasets(w.ctx, def, pyjson.Object{}, nil, nil)
		if err != nil {
			t.Fatalf("%s: %v", u.FullName, err)
		}
		sem := semanticOf(t, datasets, "d")
		// what the dataset reads, for the sentence of a model that changed under it
		ref := pyjson.Obj(pyjson.Obj(datasets.Value("d")).Value("model_ref"))
		if ref.Value("name") != "Ruled" || ref.Value("version") == nil {
			t.Errorf("%s: the dataset names %v, not the model and its version", u.FullName, ref)
		}
		asker := pyjson.Obj(sem.Value("asker"))
		if asker.Value("email") != u.Email || asker.Value("login") != u.Email {
			t.Errorf("%s: the asker is %v, not the reader", u.FullName, asker)
		}
		askers[u.FullName] = fmt.Sprint(asker.Value("email"), asker.Value("groups"))
		// no limit and no columns (a dataset's rows are capped by the engine), nothing of the reader in the slot
		q := pyjson.Obj(sem.Value("question"))
		if _, has := q.Get("limit"); has {
			t.Errorf("a dataset asks with a limit: %v", q)
		}
		// no slot at all: the engine refuses an empty one (found on kind, the save of a model dataset failed)
		if _, has := sem.Get("slot"); has || sem.Value("explain") != false {
			t.Errorf("slot %v explain %v", sem.Value("slot"), sem.Value("explain"))
		}
		if len(pyjson.Obj(sem).Value("tables").(pyjson.Object)) == 0 {
			t.Errorf("no tables in the question: %v", sem)
		}
	}
	if askers["viewer"] != fmt.Sprint(w.viewer.Email, []any{"analisti"}) {
		t.Errorf("the viewer's groups: %s", askers["viewer"])
	}
	if askers["editor"] == askers["viewer"] || askers["admin"] == askers["editor"] {
		t.Errorf("two readers have the same asker: %v", askers)
	}
	// the read is audited, once for each, with the reader as the actor and no value of a filter
	events := w.audited("semantic_model.query")
	if len(events) != 3 {
		t.Fatalf("%d reads audited, want 3: %v", len(events), events)
	}
	for _, e := range events {
		text := fmt.Sprint(e)
		if strings.Contains(text, "SECRETVALUE") || !strings.Contains(text, "dataset") {
			t.Errorf("the audit of a read: %v", e)
		}
	}
}

func TestOnlyADatasetFromAModelNamesTheModelItReads(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	plain, _ := w.ds("plain", w.folderOf("Plain", w.viewer))
	def := defOf(t, nil, modelDataset("d", m.ID, map[string]any{}),
		map[string]any{"name": "p", "source": map[string]any{"kind": "datasource", "datasource_id": plain}, "fields": []any{}})
	datasets, err := w.resolverFor(w.viewer).ResolveDatasets(w.ctx, def, pyjson.Object{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := pyjson.Obj(datasets.Value("d")).Get("model_ref"); !has {
		t.Errorf("the dataset of a model does not name it: %v", datasets.Value("d"))
	}
	if _, has := pyjson.Obj(datasets.Value("p")).Get("model_ref"); has {
		t.Errorf("a datasource's dataset names a model: %v", datasets.Value("p"))
	}
}

func TestTheParametersOfAModelDatasetAreValuesOfItsFilters(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	d := modelDataset("d", m.ID, map[string]any{"filters": []any{
		map[string]any{"attribute": "Cliente", "op": "=", "value": "{region}"},
		map[string]any{"attribute": "Cliente", "op": "!=", "value": "{skipped}"},
		map[string]any{"attribute": "Cliente", "op": "in", "value": "{one}"},
		map[string]any{"attribute": "Data ordine.year", "op": "between", "value": []any{2024, 2026}}}})
	def := defOf(t, []any{map[string]any{"name": "region", "type": "text", "multi": true},
		map[string]any{"name": "skipped", "type": "text"}, map[string]any{"name": "one", "type": "text"}}, d)
	filters := func(values pyjson.Object) []any {
		datasets, err := w.resolverFor(w.viewer).ResolveDatasets(w.ctx, def, values, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return pyjson.Obj(semanticOf(t, datasets, "d").Value("question")).Value("filters").([]any)
	}
	text := func(f []any) string { b, _ := json.Marshal(f); return string(b) }
	between := `{"attribute":"Data ordine.year","op":"between","value":[2024,2026]}`

	// several values turn `=` into `in`; a parameter with no value drops its filter; one value for `in` is a list
	got := text(filters(pyjson.Object{{Key: "region", Value: []any{"Nord", "Sud"}}, {Key: "skipped", Value: nil}, {Key: "one", Value: "Est"}}))
	want := `[{"attribute":"Cliente","op":"in","value":["Nord","Sud"]},{"attribute":"Cliente","op":"in","value":["Est"]},` + between + `]`
	if got != want {
		t.Errorf("the filters\n%s\nwant\n%s", got, want)
	}
	// one value keeps `=`; an empty list drops the filter; a value for `!=` keeps it
	got = text(filters(pyjson.Object{{Key: "region", Value: []any{"Nord"}}, {Key: "skipped", Value: "X"}, {Key: "one", Value: nil}}))
	want = `[{"attribute":"Cliente","op":"=","value":"Nord"},{"attribute":"Cliente","op":"!=","value":"X"},` + between + `]`
	if got != want {
		t.Errorf("the filters\n%s\nwant\n%s", got, want)
	}
	got = text(filters(pyjson.Object{{Key: "region", Value: []any{}}, {Key: "skipped", Value: nil}, {Key: "one", Value: nil}}))
	if got != "["+between+"]" {
		t.Errorf("with no values: %s", got)
	}
}

func TestADatasetTheReaderMayNotReadOrThatCannotBeAskedIsOnlyItsTilesError(t *testing.T) {
	w := newSemanticWorld(t)
	ok := w.published("Sales")
	secret := w.folderOf("Secret", w.editor)
	hidden := w.create(w.admin, secret, "Hidden payroll", w.model(nil))
	w.publish(w.admin, hidden.ID)
	draft := w.create(w.editor, w.folder, "Draft only", w.model(nil))
	gone := w.create(w.editor, w.folder, "Orphan", w.model(nil))
	w.publish(w.editor, gone.ID)
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET published_by = NULL WHERE id = $1`, gone.ID); err != nil {
		t.Fatal(err)
	}
	def := defOf(t, nil, modelDataset("ok", ok.ID, nil), modelDataset("hidden", hidden.ID, nil), modelDataset("draft", draft.ID, nil),
		modelDataset("orphan", gone.ID, nil))

	resolved, refused, err := dashboards.ResolveEach(w.ctx, w.resolverFor(w.viewer), def, pyjson.Object{})
	if err != nil {
		t.Fatal(err)
	}
	semanticOf(t, resolved, "ok") // the others work
	code := func(name string) string {
		o := pyjson.Obj(refused.Value(name))
		return fmt.Sprint(o.Value("code"), "|", o.Value("error"))
	}
	if got := code("hidden"); !strings.HasPrefix(got, "no_access|You cannot read the dataset «hidden» this tile needs") || strings.Contains(got, "payroll") {
		t.Errorf("a model the reader does not see: %s", got)
	}
	if got := code("draft"); !strings.HasPrefix(got, "model|The model is not published") {
		t.Errorf("a model not published: %s", got)
	}
	if got := code("orphan"); !strings.HasPrefix(got, "model|"+smPublisherGone[:30]) {
		t.Errorf("a model whose publisher is gone: %s", got)
	}
	// the engine was not asked anything: a read is a preparation, the rows are read by the engine of the worker
	if n := len(w.eng.calls("/semantic/query")); n != 0 {
		t.Errorf("%d questions sent by the gateway", n)
	}
	// a report that reads it stops with the same sentence, naming the dataset
	_, err = w.resolverFor(w.viewer).ResolveDatasets(w.ctx, def, pyjson.Object{}, map[string]bool{"draft": true}, nil)
	if err == nil || !strings.Contains(err.Error(), "The dataset «draft»: the model is not published") {
		t.Errorf("a report render: %v", err)
	}
}

func TestAModelWithRowRulesIsNotReadWhereTheRowsAreNotTheReadersToSee(t *testing.T) {
	w := newSemanticWorld(t)
	ruled, plain := w.ruledModel("Ruled"), w.published("Plain")
	def := defOf(t, nil, modelDataset("ruled", ruled.ID, nil), modelDataset("plain", plain.ID, nil))
	for name, h := range map[string]*objectsAPI{"a share link": {d: w.d, link: true}, "a send": nil} {
		t.Run(name, func(t *testing.T) {
			rs := w.resolverFor(w.editor)
			want := "The rows of this model depend on who looks: it cannot be shown through a link"
			if h != nil {
				rs = h.resolver(perm.For(w.d.DB, w.editor))
			} else {
				rs.NoRowRules = reports.Refuse(reports.SendWithRules)
				want = "The model «Ruled» has row rules and this send was not checked against the people it goes to"
			}
			resolved, refused, err := dashboards.ResolveEach(w.ctx, rs, def, pyjson.Object{})
			if err != nil {
				t.Fatal(err)
			}
			semanticOf(t, resolved, "plain") // a model with no rules is read as any dataset
			o := pyjson.Obj(refused.Value("ruled"))
			if o.Value("code") != "model" || o.Value("error") != want {
				t.Errorf("the tile of a model with rules: %v, want %q", o, want)
			}
			if _, has := resolved.Get("ruled"); has {
				t.Errorf("a model with row rules was prepared: %v", resolved)
			}
		})
	}
	// a screen reads it, as the reader
	if _, err := (&objectsAPI{d: w.d}).resolver(perm.For(w.d.DB, w.editor)).ResolveDatasets(w.ctx, def, pyjson.Object{}, map[string]bool{"ruled": true}, nil); err != nil {
		t.Errorf("on screen: %v", err)
	}
}

func TestASendOfWhatReadsAModelWithRowRulesIsRefusedAtTheSaveAndAtEveryRun(t *testing.T) {
	w := newSemanticWorld(t)
	ruled, plain := w.ruledModel("Ruled"), w.published("Plain")
	for _, kind := range []string{"reports", "dashboards"} {
		t.Run(kind, func(t *testing.T) {
			id := func(name string, m semanticAnswer) int64 {
				oid, content, version := w.object(w.editor, kind, w.folder, name+" "+kind)
				if rec := w.save(w.editor, kind, oid, content, version, []any{modelDataset("d", m.ID, nil)}); rec.Code != http.StatusOK {
					t.Fatalf("%d %s", rec.Code, rec.Body)
				}
				return oid
			}
			withRules, without := id("With rules", ruled), id("Without", plain)
			key, list := "reportId", "reports"
			if kind == "dashboards" {
				key, list = "dashboardId", "dashboards"
			}
			problems := func(oid int64) string {
				cfg, err := pyjson.Loads(fmt.Sprintf(`{"to": ["a@x.test"], "%s": [{"%s": %d, "fileName": "f"}]}`, list, key, oid))
				if err != nil {
					t.Fatal(err)
				}
				errs, err := w.d.pushmailErrors(w.ctx, w.editor, cfg.(pyjson.Object), nil)
				if err != nil {
					t.Fatal(err)
				}
				return strings.Join(errs, "\n")
			}
			if got := problems(withRules); !strings.Contains(got, "a@x.test is not a user of this installation, and the model «Ruled» has row rules: it cannot be sent to them") {
				t.Errorf("a send of a model with row rules to an address with no account: %s", got)
			}
			if got := problems(without); strings.Contains(got, "row rules") {
				t.Errorf("a model with no rules is refused: %s", got)
			}
			// and a model that gets rules after the dataset was saved is refused at the next check
			later := w.create(w.editor, w.folder, "Later "+kind, w.model(nil))
			w.publish(w.editor, later.ID)
			oid := id("Later", later)
			if got := problems(oid); strings.Contains(got, "row rules") {
				t.Errorf("a model with no rules is refused: %s", got)
			}
			hr := w.folderOf("HR later "+kind, w.editor)
			permsID, _ := w.ds("later_perms_"+kind, hr)
			rules := w.model(map[string]any{"row_rules": []any{map[string]any{"attribute": "Cliente",
				"permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}})
			cur := w.read(w.call(w.editor, http.MethodGet, w.path(later.ID, ""), nil).Body)
			if rec := w.call(w.editor, http.MethodPatch, w.path(later.ID, ""), map[string]any{"model": rules, "base_hash": cur.DraftHash}); rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			w.publish(w.editor, later.ID)
			if got := problems(oid); !strings.Contains(got, "has row rules") {
				t.Errorf("a model that got rules since is sent: %s", got)
			}
		})
	}
}

func TestAShareLinkOnWhatReadsAModelWithRowRulesIsRefusedAtCreation(t *testing.T) {
	w := newSemanticWorld(t)
	if _, err := w.db.Exec(w.ctx, `UPDATE share_link_settings SET enabled = true WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ruled := w.ruledModel("Ruled")
	for _, kind := range []string{"report", "dashboard"} {
		oid, content, version := w.object(w.editor, kind+"s", w.folder, "Shared "+kind)
		if rec := w.save(w.editor, kind+"s", oid, content, version, []any{modelDataset("d", ruled.ID, nil)}); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		rec := w.call(w.editor, http.MethodPost, "/share-links", map[string]any{"kind": kind, "object_id": oid, "label": "x",
			"password": "temporary-pass-123", "expires_at": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)})
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "reads the model «Ruled», whose rows depend on who looks: it cannot be shared through a link") {
			t.Errorf("%s: %d %s", kind, rec.Code, rec.Body)
		}
		if n := w.count(`SELECT count(*) FROM share_links WHERE kind = $1 AND object_id = $2`, kind, oid); n != 0 {
			t.Errorf("%s: %d links made", kind, n)
		}
	}
}

// tilesEngine makes the stand-in answer the tiles' computation with nothing, the rest as it always does.
func (w *semanticWorld) tilesEngine() {
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/reports/tiles" {
			return 200, `{"tiles": {}, "truncated": {}}`
		}
		return w.eng.defaults(a)
	})
}

// tilesAsked is the datasets and the refusals the gateway sent the engine to compute the last tiles.
func (w *semanticWorld) tilesAsked() (datasets, refused map[string]any) {
	w.t.Helper()
	body := w.eng.last(w.t, "/reports/tiles").Body
	datasets, _ = body["datasets"].(map[string]any)
	refused, _ = body["refused"].(map[string]any)
	return datasets, refused
}

func TestADashboardReadsTheModelAsWhoLooksAndNotAsItsOwner(t *testing.T) {
	w := newSemanticWorld(t)
	g := w.mk("groups", row{"name": "analisti"})
	w.mk("user_groups", row{"user_id": w.viewer.ID, "group_id": g})
	m := w.ruledModel("Ruled")
	w.tilesEngine()
	// the dashboard is the editor's, saved once
	id, content, version := w.object(w.editor, "dashboards", w.folder, "Shared board")
	if rec := w.save(w.editor, "dashboards", id, content, version, []any{modelDataset("d", m.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, u := range []*auth.User{w.viewer, w.admin, w.editor} {
		if rec := w.call(u, http.MethodPost, fmt.Sprintf("/dashboards/%d/data", id), map[string]any{}); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", u.FullName, rec.Code, rec.Body)
		}
		datasets, refused := w.tilesAsked()
		sem, _ := datasets["d"].(map[string]any)["semantic"].(map[string]any)
		asker, _ := sem["asker"].(map[string]any)
		if asker["email"] != u.Email || asker["login"] != u.Email || len(refused) != 0 {
			t.Errorf("%s looks at the dashboard of %s: asker %v, refused %v", u.FullName, w.editor.FullName, asker, refused)
		}
		if u == w.viewer && fmt.Sprint(asker["groups"]) != "[analisti]" {
			t.Errorf("the viewer's groups: %v", asker["groups"])
		}
		if _, has := sem["restricted"]; has {
			t.Errorf("restricted is not part of the question itself")
		}
	}
}

func TestARestrictedReaderIsToldSoInTheResolvedDataset(t *testing.T) {
	w := newSemanticWorld(t)
	m, _, _ := w.hiddenModel() // the viewer reads none of its tables, the editor reads them all
	def := defOf(t, nil, modelDataset("d", m.ID, nil))
	for _, c := range []struct {
		who        *auth.User
		restricted bool
	}{{w.viewer, true}, {w.editor, false}, {w.admin, false}} {
		datasets, err := w.resolverFor(c.who).ResolveDatasets(w.ctx, def, pyjson.Object{}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, has := pyjson.Obj(datasets.Value("d")).Get("restricted")
		if has != c.restricted || (has && got != true) {
			t.Errorf("%s: restricted %v (%v), want %v", c.who.FullName, got, has, c.restricted)
		}
	}
}

func TestTheFiltersOfADatasetTakeTheirValuesFromPlaceholdersAndLists(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/placeholders/preview" {
			return 200, `{"fields": {"p0": {"value": "2026-11-15"}}}`
		}
		return w.eng.defaults(a)
	})
	d := modelDataset("d", m.ID, map[string]any{"filters": []any{
		map[string]any{"attribute": "Data ordine", "op": ">=", "value": "{today-30}"},
		map[string]any{"attribute": "Cliente", "op": "in", "value": []any{"Nord", "{extra}"}},
		map[string]any{"attribute": "Cliente", "op": "not_in", "value": []any{"{extra}"}},
		map[string]any{"attribute": "Cliente", "op": "!=", "value": "{many}"},
		map[string]any{"attribute": "Cliente", "op": "between", "value": []any{"{extra}", "z"}}}})
	def := defOf(t, []any{map[string]any{"name": "extra", "type": "text"}, map[string]any{"name": "many", "type": "text", "multi": true}}, d)
	datasets, err := w.resolverFor(w.viewer).ResolveDatasets(w.ctx, def,
		pyjson.Object{{Key: "extra", Value: nil}, {Key: "many", Value: []any{"A", "B"}}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(pyjson.Obj(semanticOf(t, datasets, "d").Value("question")).Value("filters"))
	want := `[{"attribute":"Data ordine","op":"\u003e=","value":"2026-11-15"},{"attribute":"Cliente","op":"in","value":["Nord"]},` +
		`{"attribute":"Cliente","op":"not_in","value":["A","B"]}]`
	want = strings.ReplaceAll(want, `\u003e`, `\u003e`)
	got := string(b)
	got = strings.ReplaceAll(got, `\u003e`, `>`)
	want = strings.ReplaceAll(want, `\u003e`, `>`)
	if got != want {
		t.Errorf("the filters\n%s\nwant\n%s", got, want)
	}
}

func TestAnEngineTurnedOffOrAbsentIsTheModelsErrorAndNotAnotherStatus(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	def := defOf(t, nil, modelDataset("d", m.ID, nil))
	check := func(what string, wantStatus int) {
		t.Helper()
		_, refused, err := dashboards.ResolveEach(w.ctx, w.resolverFor(w.viewer), def, pyjson.Object{})
		if err != nil || pyjson.Obj(refused.Value("d")).Value("code") != "model" {
			t.Errorf("%s: a tile says %v (%v), not `model`", what, refused, err)
		}
		_, err = w.resolverFor(w.viewer).ResolveDatasets(w.ctx, def, pyjson.Object{}, nil, nil)
		var r *reports.Refusal
		if !errors.As(err, &r) || r.Status != wantStatus || !r.Model {
			t.Errorf("%s: a render stops with %v, want a model refusal of %d", what, err, wantStatus)
		}
	}
	for _, e := range enginepolicy.Known {
		if _, err := w.db.Exec(w.ctx, `INSERT INTO disabled_engines (engine_id, disabled_at) VALUES ($1, now())`, e); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = w.db.Exec(w.ctx, `DELETE FROM disabled_engines`) })
	check("every engine turned off", http.StatusUnprocessableEntity)
	if _, err := w.db.Exec(w.ctx, `DELETE FROM disabled_engines`); err != nil {
		t.Fatal(err)
	}
	engine := w.d.Engine
	w.d.Engine = nil
	defer func() { w.d.Engine = engine }()
	check("no engine", http.StatusServiceUnavailable)
}

func TestAShareLinkMadeBeforeTheModelGotRulesAnswersModelAndNoComment(t *testing.T) {
	w := newSemanticWorld(t)
	if _, err := w.db.Exec(w.ctx, `UPDATE share_link_settings SET enabled = true WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	w.tilesEngine()
	m := w.published("Plain") // no rules yet
	id, content, version := w.object(w.editor, "dashboards", w.folder, "Linked board")
	if rec := w.save(w.editor, "dashboards", id, content, version, []any{modelDataset("d", m.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM share_link_sessions WHERE link_id IN (SELECT id FROM share_links WHERE creator_id = $1)`,
			`DELETE FROM audit_logs WHERE target_type = 'share_link'`, `DELETE FROM share_links WHERE creator_id = $1`} {
			args := []any{w.editor.ID}
			if strings.Contains(q, "audit_logs") {
				args = nil
			}
			_, _ = w.db.Exec(w.ctx, q, args...)
		}
	})
	rec := w.call(w.editor, http.MethodPost, "/share-links", map[string]any{"kind": "dashboard", "object_id": id, "label": "x",
		"embeddable": true, "confirmed": true, "origins": []string{"https://intranet.example.com"},
		"expires_at": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)})
	if rec.Code != http.StatusCreated {
		t.Fatalf("a link on a model with no rules: %d %s", rec.Code, rec.Body)
	}
	var made struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &made)
	session := func() string {
		r := httptest.NewRequest(http.MethodPost, "/share/"+made.Token+"/session", nil)
		r.Header.Set("X-Tabularia-Csrf", "1")
		r.RemoteAddr = "192.0.2.10:5555"
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, r)
		var out struct {
			Session string `json:"session"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Session
	}
	data := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/share/"+made.Token+"/data", strings.NewReader("{}"))
		r.Header.Set("X-Tabularia-Csrf", "1")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(sharelinks.SessionHeader, session())
		r.RemoteAddr = "192.0.2.10:5555"
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, r)
		return rec
	}
	if rec := data(); rec.Code != http.StatusOK {
		t.Fatalf("the link before: %d %s", rec.Code, rec.Body)
	}
	if datasets, refused := w.tilesAsked(); len(refused) != 0 || datasets["d"] == nil {
		t.Fatalf("the link before the rules: %v %v", datasets, refused)
	}
	// the model gets rules after the link was made
	hr := w.folderOf("HR link", w.editor)
	permsID, _ := w.ds("link_perms", hr)
	cur := w.read(w.call(w.editor, http.MethodGet, w.path(m.ID, ""), nil).Body)
	if rec := w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"base_hash": cur.DraftHash, "model": w.model(map[string]any{
		"row_rules": []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}})}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, m.ID)
	if rec := data(); rec.Code != http.StatusOK {
		t.Fatalf("the link after: %d %s", rec.Code, rec.Body)
	}
	datasets, refused := w.tilesAsked()
	tile, _ := refused["d"].(map[string]any)
	if datasets["d"] != nil || tile["code"] != "model" || tile["error"] != "The rows of this model depend on who looks: it cannot be shown through a link" {
		t.Errorf("a link on a model that got rules: datasets %v, refused %v", datasets, refused)
	}
	// and the comment the link was last given, which holds the figures of before, is not served
	var linkID int64
	if err := w.db.QueryRow(w.ctx, `SELECT id FROM share_links WHERE creator_id = $1 AND kind = 'dashboard' AND object_id = $2`, w.editor.ID, id).Scan(&linkID); err != nil {
		t.Fatal(err)
	}
	kept := fmt.Sprintf(`{"comments": {"summary": "revenue is 10"}, "given": {}, "at": %q}`, time.Now().UTC().Format(time.RFC3339))
	if _, err := w.db.Exec(w.ctx, `UPDATE share_links SET ai_last = $2 WHERE id = $1`, linkID, kept); err != nil {
		t.Fatal(err)
	}
	s, err := findShared(w.ctx, w.d, made.Token)
	if err != nil || s == nil {
		t.Fatalf("the link: %v %v", s, err)
	}
	def, err := s.content(w.ctx)
	if err != nil {
		t.Fatal(err)
	}
	comments, _, meta := s.comments(w.ctx, perm.For(w.d.DB, s.creator), def, nil, false)
	if comments != nil || meta["available"] != false {
		t.Errorf("the comment served for a link on a model with rules: %v %v", comments, meta)
	}
	if got := w.text(`SELECT ai_last FROM share_links WHERE id = $1`, linkID); got != "" {
		t.Errorf("the kept comment was not forgotten: %s", got)
	}
	// the comment kept for the very values asked is not reused either (a click on the pages), nor served when the AI service
	// cannot be asked, nor through the route
	if _, err := w.db.Exec(w.ctx, `UPDATE share_links SET ai_last = $2 WHERE id = $1`, linkID, kept); err != nil {
		t.Fatal(err)
	}
	s, err = findShared(w.ctx, w.d, made.Token)
	if err != nil || s == nil {
		t.Fatalf("the link: %v %v", s, err)
	}
	comments, _, meta = s.comments(w.ctx, perm.For(w.d.DB, s.creator), def, nil, true)
	if comments != nil || meta["available"] != false || meta["stale"] != true {
		t.Errorf("the comment reused for a link on a model with rules: %v %v", comments, meta)
	}
	if _, err := w.db.Exec(w.ctx, `UPDATE share_links SET ai_last = $2 WHERE id = $1`, linkID, kept); err != nil {
		t.Fatal(err)
	}
	cr := httptest.NewRequest(http.MethodPost, "/share/"+made.Token+"/comment", strings.NewReader("{}"))
	cr.Header.Set("X-Tabularia-Csrf", "1")
	cr.Header.Set("Content-Type", "application/json")
	cr.Header.Set(sharelinks.SessionHeader, session())
	cr.RemoteAddr = "192.0.2.10:5555"
	crec := httptest.NewRecorder()
	w.mux.ServeHTTP(crec, cr)
	if strings.Contains(crec.Body.String(), "revenue is 10") {
		t.Errorf("the route served the kept comment: %d %s", crec.Code, crec.Body)
	}
}

func TestASendResolverRefusesAModelWithRowRulesWhateverTheCheckSaid(t *testing.T) {
	w := newSemanticWorld(t)
	ruled, plain := w.ruledModel("Ruled"), w.published("Plain")
	q := &queue{d: w.d}
	for _, kind := range []string{"reports", "dashboards"} {
		boards := kind == "dashboards"
		onModel := func(m semanticAnswer) pyjson.Object {
			oid, content, version := w.object(w.editor, kind, w.folder, fmt.Sprintf("%s of %d", kind, m.ID))
			if rec := w.save(w.editor, kind, oid, content, version, []any{modelDataset("d", m.ID, nil)}); rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			key, list := "reportId", "reports"
			if boards {
				key, list = "dashboardId", "dashboards"
			}
			cfg, err := pyjson.Loads(fmt.Sprintf(`{"to": ["a@x.test"], "%s": [{"%s": %d, "fileName": "f", "format": "pdf"}]}`, list, key, oid))
			if err != nil {
				t.Fatal(err)
			}
			return cfg.(pyjson.Object)
		}
		// the run reads the documents as the scheduler: this is the resolver cellDocuments builds, with no check before it
		docs, said, err := q.cellDocuments(w.ctx, w.editor, onModel(ruled), nil, "manual", map[int64]bool{}, boards)
		if err != nil || len(docs) != 0 || !strings.Contains(said, "a@x.test is not a user of this installation, and the model «Ruled» has row rules") {
			t.Errorf("%s: a send of a model with rules: %v %q %v", kind, docs, said, err)
		}
		if _, said, err = q.cellDocuments(w.ctx, w.editor, onModel(plain), nil, "manual", map[int64]bool{}, boards); err != nil || strings.Contains(said, "row rules") {
			t.Errorf("%s: a send of a model with no rules: %q %v", kind, said, err)
		}
	}
	// the group is refused as it is saved
	cell := func(kind, key string, id int64) string {
		return fmt.Sprintf(`{"kind": "pushmail", "id": 1, "pushmail": {"to": ["a@x.test"], "%s": [{"%s": %d, "fileName": "f"}]}}`, kind, key, id)
	}
	oid, content, version := w.object(w.editor, "reports", w.folder, "Sent report")
	if rec := w.save(w.editor, "reports", oid, content, version, []any{modelDataset("d", ruled.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var def any
	_ = json.Unmarshal([]byte(`{"steps": [[`+cell("reports", "reportId", oid)+`]]}`), &def)
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flow-groups", w.folder), map[string]any{"name": "Monday", "definition": def})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "is not a user of this installation, and the model «Ruled» has row rules") {
		t.Errorf("a group that sends it: %d %s", rec.Code, rec.Body)
	}
}

func TestANotebookAppIsRefusedAModelWithRowRulesAndAnEditSessionReadsAsWhoEdits(t *testing.T) {
	w := newSemanticWorld(t)
	ruled, plain := w.ruledModel("AppRuled"), w.published("AppPlain")
	def := defOf(t, nil, modelDataset("ruled", ruled.ID, nil), modelDataset("plain", plain.ID, nil))
	h := &objectsAPI{d: w.d}
	for _, mode := range []string{"app", "run", ""} {
		resolved, refused, err := dashboards.ResolveEach(w.ctx, h.notebookResolver(perm.For(w.d.DB, w.editor), mode), def, pyjson.Object{})
		if err != nil {
			t.Fatal(err)
		}
		semanticOf(t, resolved, "plain") // no rules: unchanged
		o := pyjson.Obj(refused.Value("ruled"))
		if o.Value("code") != "model" || o.Value("error") != "The rows of this model depend on who looks: a notebook app runs as its author and cannot read it" {
			t.Errorf("mode %q: the tile of a model with rules: %v", mode, o)
		}
		if _, has := resolved.Get("ruled"); has {
			t.Errorf("mode %q: a model with row rules was prepared", mode)
		}
	}
	resolved, refused, err := dashboards.ResolveEach(w.ctx, h.notebookResolver(perm.For(w.d.DB, w.editor), "edit"), def, pyjson.Object{})
	if err != nil {
		t.Fatal(err)
	}
	semanticOf(t, resolved, "ruled")
	semanticOf(t, resolved, "plain")
	if len(refused) != 0 {
		t.Errorf("an edit session refused: %v", refused)
	}
}
