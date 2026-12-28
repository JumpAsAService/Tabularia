package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
)

// A semantic model as a file, and back (docs/specs/semantic-model-git.md, step 1): the export labels
// every datasource and folder the model names; the import matches them here, never guesses a row rule's
// permissions from a lone namesake, rewrites the four places that hold an id, and writes a draft.

type portableWorld struct {
	*semanticWorld
	customers, perms, vault  int64
	security, models, target int64
	vaultFolder              int64
	editorOnly               *auth.User
}

func newPortableWorld(t *testing.T) *portableWorld {
	t.Helper()
	t.Setenv("GIT__WRITER_ID", "install-a")
	w := &portableWorld{semanticWorld: newSemanticWorld(t)}
	w.security = w.mk("projects", row{"name": "Security", "parent_id": w.folder})
	w.models = w.mk("projects", row{"name": "Models", "parent_id": w.folder})
	w.vaultFolder = w.mk("projects", row{"name": "Vault"})
	w.target = w.mk("projects", row{"name": "Target"})
	for _, f := range []int64{w.vaultFolder, w.target} {
		for _, c := range []string{"edit", "connect", "manage"} {
			w.mk("permissions", row{"project_id": f, "user_id": w.editor.ID, "capability": c})
		}
	}
	w.customers = w.mk("datasources", row{"name": "customers", "project_id": w.folder})
	w.perms = w.mk("datasources", row{"name": "permissions", "project_id": w.security})
	w.vault = w.mk("datasources", row{"name": "vault", "project_id": w.vaultFolder})
	return w
}

// full is a model with every place that holds an id: the facts, a table in two roles (the customers as the
// customer and as the buyer), a loose table of the diagram, a row rule and the materialized folder.
func (w *portableWorld) full() map[string]any {
	return map[string]any{
		"format": 1,
		"facts":  map[string]any{"alias": "sales", "datasource_id": w.facts},
		"tables": []any{
			map[string]any{"alias": "customer", "datasource_id": w.customers, "join": map[string]any{"from": "sales", "on": []any{[]any{"customer_id", "id"}}}},
			map[string]any{"alias": "buyer", "datasource_id": w.customers, "join": map[string]any{"from": "sales", "on": []any{[]any{"buyer_id", "id"}}}},
		},
		"attributes":   []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"}},
		"hierarchies":  []any{map[string]any{"name": "Geografia", "levels": []any{"Cliente"}}},
		"measures":     []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"}},
		"mode":         "materialized",
		"materialized": map[string]any{"name": "Vendite table", "project_id": w.models},
		"row_rules": []any{map[string]any{"attribute": "Cliente",
			"permissions": map[string]any{"datasource_id": w.perms, "who": "utente", "value": "cliente"}}},
		"diagram": map[string]any{"loose": []any{map[string]any{"alias": "extra", "datasource_id": w.vault}},
			"positions": map[string]any{"sales": map[string]any{"x": 1, "y": 2}}},
	}
}

func (w *portableWorld) export(u *auth.User, id int64, query string) *httptest.ResponseRecorder {
	return w.call(u, http.MethodGet, w.path(id, "/export"+query), nil)
}

func portableMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	return out
}

// portableRefs is a file's references by ref.
func portableRefs(t *testing.T, file map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, r := range file["references"].([]any) {
		m := r.(map[string]any)
		out[m["ref"].(string)] = m
	}
	return out
}

func TestAnExportLabelsEveryObjectAndTwoExportsAreTheSameFile(t *testing.T) {
	w := newPortableWorld(t)
	m := w.create(w.editor, w.folder, "Vendite", w.full())
	rec := w.export(w.editor, m.ID, "")
	w.status(rec.Body, http.StatusOK, rec.Code)
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="Vendite.tabularia-semantic-model.json"`) {
		t.Fatalf("the attachment: %s", cd)
	}
	first := rec.Body.Bytes()
	file := portableMap(t, first)
	from := file["exported_from"].(map[string]any)
	if file["format"] != "tabularia.semantic-model" || file["format_version"] != float64(1) || from["installation"] != "install-a" ||
		from["model_id"] != fmt.Sprint(m.ID) {
		t.Fatalf("the envelope: %v", file)
	}
	model := file["model"].(map[string]any)
	if model["name"] != "Vendite" || model["definition"].(map[string]any)["format"] != float64(1) {
		t.Fatalf("the model: %v", model)
	}
	refs := portableRefs(t, file)
	if len(refs) != 5 {
		t.Fatalf("a reference for each object, once (the customers in two roles share one): %d %v", len(refs), refs)
	}
	sales := refs[fmt.Sprintf("datasource:%d", w.facts)]
	if sales["name"] != "sales" || !reflect.DeepEqual(sales["folder"], []any{"Folder"}) || sales["kind"] != "datasource" ||
		!reflect.DeepEqual(sales["uses"], []any{"amount", "buyer_id", "customer_id"}) {
		t.Fatalf("the facts' label: %v", sales)
	}
	customers := refs[fmt.Sprintf("datasource:%d", w.customers)]
	if !reflect.DeepEqual(customers["uses"], []any{"id", "name"}) {
		t.Fatalf("the customers' label: %v", customers)
	}
	perms := refs[fmt.Sprintf("datasource:%d", w.perms)]
	if perms["role"] != "row_rule_permissions" || !reflect.DeepEqual(perms["folder"], []any{"Folder", "Security"}) ||
		!reflect.DeepEqual(perms["uses"], []any{"cliente", "utente"}) {
		t.Fatalf("the permissions' label: %v", perms)
	}
	models := refs[fmt.Sprintf("folder:%d", w.models)]
	if models["role"] != "materialized" || models["name"] != "Models" || !reflect.DeepEqual(models["folder"], []any{"Folder", "Models"}) {
		t.Fatalf("the materialized folder's label: %v", models)
	}
	if refs[fmt.Sprintf("datasource:%d", w.vault)]["name"] != "vault" {
		t.Fatalf("the loose table's datasource: %v", refs)
	}
	// the definition keeps its ids as they are
	if file["model"].(map[string]any)["definition"].(map[string]any)["facts"].(map[string]any)["datasource_id"] != float64(w.facts) {
		t.Fatal("the ids are the model's own")
	}
	// two exports of the same model are the same bytes: keys sorted, no time
	again := w.export(w.editor, m.ID, "")
	if !bytes.Equal(first, again.Body.Bytes()) {
		t.Fatal("two exports differ")
	}
	text := string(first)
	if strings.Index(text, `"attributes"`) > strings.Index(text, `"facts"`) || strings.Index(text, `"exported_from"`) > strings.Index(text, `"model"`) {
		t.Fatalf("the keys are not in order:\n%s", text)
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'semantic_model.export' AND target_id = $1`, m.ID); n != 2 {
		t.Fatalf("%d audit rows for the export", n)
	}
}

func TestAnExportNamesNoDatasourceItsReaderCannotSee(t *testing.T) {
	w := newPortableWorld(t)
	m := w.create(w.editor, w.folder, "Vendite", w.full())
	// the viewer reads the model's folder and nothing of the vault or the security folder... the security
	// folder is under the model's folder, so it is read; the vault is not
	rec := w.export(w.viewer, m.ID, "")
	w.status(rec.Body, http.StatusOK, rec.Code)
	file := portableMap(t, rec.Body.Bytes())
	hidden := portableRefs(t, file)[fmt.Sprintf("datasource:%d", w.vault)]
	if hidden == nil || hidden["name"] != nil || hidden["folder"] != nil || hidden["uses"] != nil || hidden["id"] != float64(w.vault) {
		t.Fatalf("an unreadable datasource goes by kind and id only: %v", hidden)
	}
	if strings.Contains(rec.Body.String(), `"name": "vault"`) {
		t.Fatal("the name leaked")
	}
	// who does not see the model gets its 404
	rec = w.export(w.stranger, m.ID, "")
	w.status(rec.Body, http.StatusNotFound, rec.Code)
}

func TestAnExportOfAVersionIsThatVersionsModel(t *testing.T) {
	w := newPortableWorld(t)
	live := w.model(nil)
	m := w.create(w.editor, w.folder, "Vendite", live)
	rec := w.call(w.editor, http.MethodPost, w.path(m.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	next := w.model(map[string]any{"measures": []any{map[string]any{"name": "Altro", "expression": "SUM([sales.amount])"}}})
	cur := w.read(rec.Body)
	rec = w.call(w.editor, http.MethodPatch, w.path(m.ID, ""), map[string]any{"model": next, "base_hash": cur.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	published := portableMap(t, w.export(w.editor, m.ID, "?version=1").Body.Bytes())["model"].(map[string]any)["definition"]
	draft := portableMap(t, w.export(w.editor, m.ID, "").Body.Bytes())["model"].(map[string]any)["definition"]
	if !strings.Contains(fmt.Sprint(published), "Ricavi") || strings.Contains(fmt.Sprint(published), "Altro") ||
		!strings.Contains(fmt.Sprint(draft), "Altro") {
		t.Fatalf("version 1: %v\ndraft: %v", published, draft)
	}
	for q, code := range map[string]int{"?version=9": http.StatusNotFound, "?version=x": http.StatusUnprocessableEntity, "?version=0": http.StatusUnprocessableEntity} {
		if rec := w.export(w.editor, m.ID, q); rec.Code != code {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}
}

// ── the matching ──────────────────────────────────────────────────────────────

// foreign is a file made by another installation: ids that say nothing here, and labels.
func (w *portableWorld) foreign(mutate func(def map[string]any, refs map[string]map[string]any)) map[string]any {
	def := map[string]any{
		"format": 1,
		"facts":  map[string]any{"alias": "sales", "datasource_id": 9001},
		"tables": []any{
			map[string]any{"alias": "customer", "datasource_id": 9002, "join": map[string]any{"from": "sales", "on": []any{[]any{"customer_id", "id"}}}},
			map[string]any{"alias": "buyer", "datasource_id": 9002, "join": map[string]any{"from": "sales", "on": []any{[]any{"buyer_id", "id"}}}},
		},
		"attributes":   []any{map[string]any{"name": "Cliente", "table": "customer", "column": "name"}},
		"measures":     []any{map[string]any{"name": "Ricavi", "expression": "SUM([sales.amount])"}},
		"mode":         "materialized",
		"materialized": map[string]any{"name": "Vendite table", "project_id": 9005},
		"row_rules": []any{map[string]any{"attribute": "Cliente",
			"permissions": map[string]any{"datasource_id": 9003, "who": "utente", "value": "cliente"}}},
		"diagram": map[string]any{"loose": []any{map[string]any{"alias": "extra", "datasource_id": 9004}}},
	}
	refs := map[string]map[string]any{
		"datasource:9001": {"ref": "datasource:9001", "kind": "datasource", "id": 9001, "name": "sales", "folder": []string{"Folder"}},
		"datasource:9002": {"ref": "datasource:9002", "kind": "datasource", "id": 9002, "name": "customers", "folder": []string{"Elsewhere"}},
		"datasource:9003": {"ref": "datasource:9003", "kind": "datasource", "id": 9003, "name": "permissions", "folder": []string{"Folder", "Security"},
			"role": "row_rule_permissions"},
		"datasource:9004": {"ref": "datasource:9004", "kind": "datasource", "id": 9004, "name": "vault", "folder": []string{"Vault"}},
		"folder:9005":     {"ref": "folder:9005", "kind": "folder", "id": 9005, "name": "Models", "folder": []string{"Folder", "Models"}, "role": "materialized"},
	}
	if mutate != nil {
		mutate(def, refs)
	}
	list := []any{}
	for _, r := range refs {
		list = append(list, r)
	}
	return map[string]any{"format": "tabularia.semantic-model", "format_version": 1,
		"exported_from": map[string]any{"installation": "install-elsewhere", "model_id": "3"},
		"model":         map[string]any{"name": "Vendite", "description": "from elsewhere", "definition": def},
		"references":    list}
}

func (w *portableWorld) plan(u *auth.User, folder int64, body map[string]any) *httptest.ResponseRecorder {
	return w.call(u, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models/import/plan", folder), body)
}

func (w *portableWorld) importTo(u *auth.User, folder int64, body map[string]any) *httptest.ResponseRecorder {
	return w.call(u, http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models/import", folder), body)
}

type portablePlan struct {
	Name     string `json:"name"`
	Existing *struct {
		ID           int64  `json:"id"`
		Published    bool   `json:"published"`
		DraftHash    string `json:"draft_hash"`
		DraftChanged bool   `json:"draft_changed"`
	} `json:"existing"`
	References []struct {
		Ref    string   `json:"ref"`
		Role   string   `json:"role"`
		Where  []string `json:"where"`
		Places []struct {
			Place string `json:"place"`
			Name  string `json:"name"`
		} `json:"places"`
		Uses         []string `json:"uses"`
		Missing      []string `json:"missing"`
		ColumnsKnown bool     `json:"columns_known"`
		Match        *struct {
			ID int64 `json:"id"`
		} `json:"match"`
		How        string `json:"how"`
		Candidates []struct {
			ID int64 `json:"id"`
		} `json:"candidates"`
	} `json:"references"`
	Engine *struct {
		Name      string   `json:"name"`
		Available bool     `json:"available"`
		Usable    []string `json:"usable"`
	} `json:"engine"`
}

func (p portablePlan) ref(ref string) (matched int64, how string) {
	for _, r := range p.References {
		if r.Ref == ref {
			if r.Match != nil {
				matched = r.Match.ID
			}
			return matched, r.How
		}
	}
	return -1, "absent"
}

func readPortablePlan(t *testing.T, rec *httptest.ResponseRecorder) portablePlan {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	var p portablePlan
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEachWayAReferenceIsMatched(t *testing.T) {
	w := newPortableWorld(t)
	p := readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)}))
	check := func(ref string, want int64, how string) {
		t.Helper()
		if got, h := p.ref(ref); got != want || h != how {
			t.Errorf("%s: matched %d by «%s», want %d by «%s»", ref, got, h, want, how)
		}
	}
	// the same name in the same folder path
	check("datasource:9001", w.facts, "path")
	// the only datasource of that name, whatever its folder
	check("datasource:9002", w.customers, "name")
	// a row rule's permissions: the same name in the same folder path
	check("datasource:9003", w.perms, "path")
	check("folder:9005", w.models, "path")
	// the loose table: its folder differs (it is called the same, and is the only one)
	check("datasource:9004", w.vault, "path")
	var reading []string
	for _, r := range p.References {
		if r.Ref == "datasource:9002" {
			reading = r.Where
			// the same places for the page to say in its own language, in the same order
			if len(r.Places) != 2 || r.Places[0].Place != "table" || r.Places[0].Name != "customer" || r.Places[1].Name != "buyer" {
				t.Errorf("the places: %+v", r.Places)
			}
		}
	}
	if !reflect.DeepEqual(reading, []string{"table «customer»", "table «buyer»"}) {
		t.Fatalf("a table in two roles shares one reference, and says where it is held: %v", reading)
	}
}

func TestAPermissionsDatasourceIsNeverMatchedToALoneNamesake(t *testing.T) {
	w := newPortableWorld(t)
	// the file's permissions table lives in a folder that does not exist here; there is exactly one
	// «permissions» datasource, in Security: for a table that would be enough, for a row rule it is not
	file := w.foreign(func(def map[string]any, refs map[string]map[string]any) {
		refs["datasource:9003"]["folder"] = []string{"Somewhere", "Else"}
		refs["datasource:9001"]["folder"] = []string{"Somewhere", "Else"} // the facts' namesake is matched by name
	})
	p := readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": file}))
	if got, how := p.ref("datasource:9003"); got != 0 || how != "" {
		t.Fatalf("the permissions were matched to %d by «%s»", got, how)
	}
	if got, how := p.ref("datasource:9001"); got != w.facts || how != "name" {
		t.Fatalf("an ordinary table of the same file is matched by name: %d %s", got, how)
	}
	// nothing is imported until the person chooses, and the answer names where
	rec := w.importTo(w.editor, w.target, map[string]any{"file": file, "mode": "new"})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	got := w.read(rec.Body)
	if len(got.Problems) != 1 || got.Problems[0].Path != "row_rules[0].permissions.datasource_id" || !strings.Contains(got.Problems[0].Message, "permissions") {
		t.Fatalf("%s", rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE project_id = $1`, w.target); n != 0 {
		t.Fatalf("%d models written by a refused import", n)
	}
	// the person chooses it: it goes through
	rec = w.importTo(w.editor, w.target, map[string]any{"file": file, "mode": "new", "matches": map[string]any{"datasource:9003": w.perms}})
	w.status(rec.Body, http.StatusCreated, rec.Code)
	// the same name twice at the same level is no match either
	w.mk("datasources", row{"name": "customers", "project_id": w.security})
	p = readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)}))
	if got, how := p.ref("datasource:9002"); got != 0 || how != "" {
		t.Fatalf("two namesakes are no match: %d %s", got, how)
	}
}

func TestOnlyAFileOfThisInstallationMatchesByID(t *testing.T) {
	w := newPortableWorld(t)
	// the ids are this installation's and the names say so: matched by id
	here := w.foreign(func(def map[string]any, refs map[string]map[string]any) {})
	rewriteIDs := func(file map[string]any, installation string) map[string]any {
		raw, _ := json.Marshal(file)
		text := string(raw)
		for from, to := range map[int64]int64{9001: w.facts, 9002: w.customers, 9003: w.perms, 9004: w.vault, 9005: w.models} {
			text = strings.ReplaceAll(text, fmt.Sprint(from), fmt.Sprint(to))
		}
		out := portableMap(t, []byte(text))
		out["exported_from"] = map[string]any{"installation": installation, "model_id": "3"}
		// the labels' folders are wrong here on purpose: only the id and the name can match
		for _, r := range out["references"].([]any) {
			r.(map[string]any)["folder"] = []string{"Wrong"}
		}
		return out
	}
	p := readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": rewriteIDs(here, "install-a")}))
	if got, how := p.ref(fmt.Sprintf("datasource:%d", w.facts)); got != w.facts || how != "same" {
		t.Fatalf("a file of this installation: %d %s", got, how)
	}
	if got, how := p.ref(fmt.Sprintf("datasource:%d", w.perms)); got != w.perms || how != "same" {
		t.Fatalf("its own permissions datasource, the same object: %d %s", got, how)
	}
	// the same file from another installation: the ids are not trusted, the names are (a lone namesake
	// for the tables, none for the permissions: its folder says Wrong)
	p = readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": rewriteIDs(here, "install-b")}))
	if got, how := p.ref(fmt.Sprintf("datasource:%d", w.facts)); got != w.facts || how != "name" {
		t.Fatalf("another installation's ids are not trusted: %d %s", got, how)
	}
	if got, how := p.ref(fmt.Sprintf("datasource:%d", w.perms)); got != 0 || how != "" {
		t.Fatalf("a row rule's permissions from another installation, found by a namesake: %d %s", got, how)
	}
}

func TestThePlanSaysWhatTheMatchedDatasourcesLackAndWhatReplacingWouldLose(t *testing.T) {
	w := newPortableWorld(t)
	if n := w.count(`UPDATE datasources SET columns = '[{"name":"amount","dtype":"Float64"},{"name":"id","dtype":"Int64"}]' WHERE id = $1 RETURNING 1`, w.facts); n != 1 {
		t.Fatal("columns")
	}
	existing := w.create(w.editor, w.target, "Vendite", w.model(nil))
	p := readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)}))
	var sales struct{ missing []string }
	for _, r := range p.References {
		if r.Ref == "datasource:9001" {
			sales.missing = r.Missing
			if !r.ColumnsKnown || !reflect.DeepEqual(r.Uses, []string{"amount", "buyer_id", "customer_id"}) {
				t.Fatalf("%+v", r)
			}
		}
		if r.Ref == "datasource:9002" && r.ColumnsKnown {
			t.Fatalf("the customers have no columns recorded: they are not known")
		}
	}
	if !reflect.DeepEqual(sales.missing, []string{"buyer_id", "customer_id"}) {
		t.Fatalf("the facts lack %v", sales.missing)
	}
	if p.Existing == nil || p.Existing.ID != existing.ID || p.Existing.Published || !p.Existing.DraftChanged || p.Existing.DraftHash != existing.DraftHash {
		t.Fatalf("the model of that name: %+v", p.Existing)
	}
	// published and not edited since: the draft is what is published
	rec := w.call(w.editor, http.MethodPost, w.path(existing.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	p = readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)}))
	if p.Existing == nil || !p.Existing.Published || p.Existing.DraftChanged {
		t.Fatalf("after the publication: %+v", p.Existing)
	}
	// a choice is applied by the plan, so that a window asks again after each one
	p = readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil), "matches": map[string]any{"datasource:9002": w.vault, "datasource:9004": nil}}))
	if got, how := p.ref("datasource:9002"); got != w.vault || how != "chosen" {
		t.Fatalf("a chosen match: %d %s", got, how)
	}
	if got, _ := p.ref("datasource:9004"); got != 0 {
		t.Fatalf("a choice of none: %d", got)
	}
	// the engine: named by the file, and said whether it can be used here
	file := w.foreign(func(def map[string]any, _ map[string]map[string]any) { def["engine"] = "duckdb" })
	p = readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": file}))
	if p.Engine == nil || p.Engine.Name != "duckdb" || p.Engine.Available != portableHas(p.Engine.Usable, "duckdb") {
		t.Fatalf("the engine: %+v", p.Engine)
	}
	if p = readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)})); p.Engine != nil {
		t.Fatalf("a model with no engine of its own has none to say: %+v", p.Engine)
	}
}

func portableHas(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// ── the import ────────────────────────────────────────────────────────────────

func portableDraft(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var a struct {
		Model json.RawMessage `json:"model"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatal(err)
	}
	return portableMap(t, a.Model)
}

func TestAnImportRewritesTheFourPlacesAndWritesADraft(t *testing.T) {
	w := newPortableWorld(t)
	rec := w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "new", "file_name": "vendite.tabularia-semantic-model.json"})
	w.status(rec.Body, http.StatusCreated, rec.Code)
	got := w.read(rec.Body)
	if got.Name != "Vendite" || got.Description != "from elsewhere" || got.ProjectID != w.target || got.State != "draft" || got.PublishedVersion != nil {
		t.Fatalf("an import is a draft, never published: %+v", got)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, got.ID); n != 0 {
		t.Fatalf("%d versions", n)
	}
	def := portableDraft(t, rec)
	tables := def["tables"].([]any)
	if def["facts"].(map[string]any)["datasource_id"] != float64(w.facts) ||
		tables[0].(map[string]any)["datasource_id"] != float64(w.customers) || tables[1].(map[string]any)["datasource_id"] != float64(w.customers) ||
		def["diagram"].(map[string]any)["loose"].([]any)[0].(map[string]any)["datasource_id"] != float64(w.vault) ||
		def["row_rules"].([]any)[0].(map[string]any)["permissions"].(map[string]any)["datasource_id"] != float64(w.perms) ||
		def["materialized"].(map[string]any)["project_id"] != float64(w.models) || def["mode"] != "materialized" {
		t.Fatalf("the four places, rewritten: %v", def)
	}
	// the name is taken the second time: «Vendite (1)», as Duplicate names it
	rec = w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "new"})
	w.status(rec.Body, http.StatusCreated, rec.Code)
	if again := w.read(rec.Body); again.Name != "Vendite (1)" {
		t.Fatalf("the second one: %q", again.Name)
	}
	var detail string
	if err := w.db.QueryRow(w.ctx, `SELECT detail::text FROM audit_logs WHERE action = 'semantic_model.import' AND target_id = $1`, got.ID).Scan(&detail); err != nil ||
		!strings.Contains(detail, "vendite.tabularia-semantic-model.json") || !strings.Contains(detail, "datasource:9003") {
		t.Fatalf("the audit row: %q %v", detail, err)
	}
}

func TestLeavingTheMaterializedFolderMakesTheDraftLiveAndSaysSo(t *testing.T) {
	w := newPortableWorld(t)
	rec := w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(func(def map[string]any, _ map[string]map[string]any) {
		def["auto_aggregates"] = true
		def["aggregates"] = []any{map[string]any{"name": "a", "grain": []any{"Cliente"}}}
	}), "mode": "new", "matches": map[string]any{"folder:9005": nil}})
	w.status(rec.Body, http.StatusCreated, rec.Code)
	def := portableDraft(t, rec)
	if def["mode"] != "live" {
		t.Fatalf("a draft left live: %v", def)
	}
	for _, k := range []string{"materialized", "aggregates", "auto_aggregates"} { // a live model has none, and could not be published with them
		if _, has := def[k]; has {
			t.Errorf("a draft left live keeps %s: %v", k, def[k])
		}
	}
	// a datasource cannot be left out: the model would not stand
	rec = w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "new", "matches": map[string]any{"datasource:9001": nil}})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	if got := w.read(rec.Body); len(got.Problems) != 1 || got.Problems[0].Path != "facts.datasource_id" {
		t.Fatalf("%s", rec.Body)
	}
}

func TestAnImportWritesOnlyWhatThePersonMayUse(t *testing.T) {
	w := newPortableWorld(t)
	secret := w.mk("projects", row{"name": "Secret"})
	hidden := w.mk("datasources", row{"name": "hidden", "project_id": secret})
	// a datasource the importer cannot read is not among the candidates, so it cannot be chosen
	rec := w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "new", "matches": map[string]any{"datasource:9002": hidden}})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	if !strings.Contains(w.read(rec.Body).Detail, "not one you may use") {
		t.Fatalf("%s", rec.Body)
	}
	// nor a folder they may not write in as the materialized one (the viewer-only folder is not offered)
	rec = w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "new", "matches": map[string]any{"folder:9005": secret}})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	// no EDIT on the target folder: a refusal before anything is read
	rec = w.importTo(w.viewer, w.folder, map[string]any{"file": w.foreign(nil), "mode": "new"})
	w.status(rec.Body, http.StatusForbidden, rec.Code)
	rec = w.plan(w.viewer, w.folder, map[string]any{"file": w.foreign(nil)})
	w.status(rec.Body, http.StatusForbidden, rec.Code)
	rec = w.importTo(w.editor, 999999, map[string]any{"file": w.foreign(nil), "mode": "new"})
	w.status(rec.Body, http.StatusNotFound, rec.Code)
	if n := w.count(`SELECT count(*) FROM semantic_models WHERE project_id = $1`, w.target); n != 0 {
		t.Fatalf("%d models after the refusals", n)
	}
}

func TestAnImportRefusesWhatIsNotAModelsFileWithASentence(t *testing.T) {
	w := newPortableWorld(t)
	file := func(f func(m map[string]any)) map[string]any {
		x := w.foreign(nil)
		f(x)
		return x
	}
	cases := map[string]struct {
		file map[string]any
		want string
	}{
		"a flow's file":      {file(func(m map[string]any) { m["format"] = "tabularia.flow" }), "not a Tabularia semantic model's file"},
		"a later format":     {file(func(m map[string]any) { m["format_version"] = 2 }), "later format (2)"},
		"no model":           {file(func(m map[string]any) { delete(m, "model") }), "no model"},
		"no definition":      {file(func(m map[string]any) { m["model"] = map[string]any{"name": "x"} }), "no definition"},
		"a field it doesn't": {file(func(m map[string]any) { m["model"].(map[string]any)["definition"].(map[string]any)["colour"] = "red" }), "model does not pass the checks"},
	}
	for name, c := range cases {
		for _, call := range []func() *httptest.ResponseRecorder{
			func() *httptest.ResponseRecorder { return w.plan(w.editor, w.target, map[string]any{"file": c.file}) },
			func() *httptest.ResponseRecorder {
				return w.importTo(w.editor, w.target, map[string]any{"file": c.file, "mode": "new"})
			},
		} {
			rec := call()
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
			}
		}
	}
	// the shape's problems are one per element
	bad := file(func(m map[string]any) { m["model"].(map[string]any)["definition"].(map[string]any)["colour"] = "red" })
	if got := w.read(w.plan(w.editor, w.target, map[string]any{"file": bad}).Body); len(got.Problems) != 1 || got.Problems[0].Path != "colour" {
		t.Fatalf("%+v", got)
	}
	// a mode that does not exist, and a body that is not JSON
	rec := w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "version"})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	r := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/semantic-models/import/plan", w.target), strings.NewReader("{"))
	r.Header.Set("Authorization", "Bearer "+w.tokens[w.editor.ID])
	rr := httptest.NewRecorder()
	w.mux.ServeHTTP(rr, r)
	w.status(rr.Body, http.StatusUnprocessableEntity, rr.Code)
	// larger than 5 MB
	huge := file(func(m map[string]any) { m["model"].(map[string]any)["description"] = strings.Repeat("x", 6<<20) })
	rec = w.plan(w.editor, w.target, map[string]any{"file": huge})
	w.status(rec.Body, http.StatusRequestEntityTooLarge, rec.Code)
}

func TestReplacingTheDraftNeedsTheDraftThePlanShowed(t *testing.T) {
	w := newPortableWorld(t)
	existing := w.create(w.editor, w.target, "Vendite", w.model(nil))
	rec := w.call(w.editor, http.MethodPost, w.path(existing.ID, "/publish"), nil)
	w.status(rec.Body, http.StatusOK, rec.Code)
	published := w.read(rec.Body)
	// edited since: the draft has changes the replacement would lose
	edited := w.model(map[string]any{"measures": []any{map[string]any{"name": "Altro", "expression": "SUM([sales.amount])"}}})
	rec = w.call(w.editor, http.MethodPatch, w.path(existing.ID, ""), map[string]any{"model": edited, "base_hash": published.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	saved := w.read(rec.Body)
	p := readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)}))
	if p.Existing == nil || !p.Existing.DraftChanged || p.Existing.DraftHash != saved.DraftHash {
		t.Fatalf("%+v", p.Existing)
	}
	// without the model or the hash: asked for
	rec = w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "replace_draft"})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	// a hash that is not the draft's: someone saved another since
	rec = w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "replace_draft", "model_id": existing.ID, "base_hash": published.DraftHash})
	w.status(rec.Body, http.StatusConflict, rec.Code)
	var stale struct {
		DraftHash string `json:"draft_hash"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stale); err != nil || stale.DraftHash != saved.DraftHash {
		t.Fatalf("the 409 carries the draft's hash: %s", rec.Body)
	}
	// a model of another folder is not this folder's to replace
	other := w.create(w.editor, w.folder, "Other", w.model(nil))
	rec = w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "replace_draft", "model_id": other.ID, "base_hash": other.DraftHash})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
	// the right hash: the draft is replaced, the name and the published version stay
	rec = w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "replace_draft", "model_id": existing.ID, "base_hash": saved.DraftHash})
	w.status(rec.Body, http.StatusOK, rec.Code)
	got := w.read(rec.Body)
	if got.ID != existing.ID || got.Name != "Vendite" || got.State != "modified" || *got.PublishedVersion != 1 ||
		portableDraft(t, rec)["materialized"].(map[string]any)["project_id"] != float64(w.models) {
		t.Fatalf("%s", rec.Body)
	}
	if n := w.count(`SELECT count(*) FROM semantic_model_versions WHERE model_id = $1`, existing.ID); n != 1 {
		t.Fatalf("%d versions: an import never publishes", n)
	}
	// someone with no EDIT on the model's folder cannot
	rec = w.importTo(w.viewer, w.target, map[string]any{"file": w.foreign(nil), "mode": "replace_draft", "model_id": existing.ID, "base_hash": got.DraftHash})
	w.status(rec.Body, http.StatusForbidden, rec.Code)
}

func TestExportThenImportOnTheSameInstallationGivesTheSameDraft(t *testing.T) {
	w := newPortableWorld(t)
	original := w.create(w.editor, w.folder, "Vendite", w.full())
	rec := w.export(w.editor, original.ID, "")
	w.status(rec.Body, http.StatusOK, rec.Code)
	file := portableMap(t, rec.Body.Bytes())
	// into the same folder: a copy of the same name; into another: the same name
	for folder, name := range map[int64]string{w.folder: "Vendite (1)", w.target: "Vendite"} {
		rec = w.importTo(w.editor, folder, map[string]any{"file": file, "mode": "new"})
		w.status(rec.Body, http.StatusCreated, rec.Code)
		if got := w.read(rec.Body); got.Name != name {
			t.Fatalf("%q, want %q", got.Name, name)
		}
		var want map[string]any
		if err := json.Unmarshal(original.Model, &want); err != nil {
			t.Fatal(err)
		}
		if have := portableDraft(t, rec); !reflect.DeepEqual(have, want) {
			t.Fatalf("the round trip changed the model:\n got %v\nwant %v", have, want)
		}
	}
	// and the exported file of the copy is the original's, but for its own name and id
	var copyID int64
	if err := w.db.QueryRow(w.ctx, `SELECT id FROM semantic_models WHERE project_id = $1`, w.target).Scan(&copyID); err != nil {
		t.Fatal(err)
	}
	a := portableMap(t, w.export(w.editor, copyID, "").Body.Bytes())
	if !reflect.DeepEqual(a["model"].(map[string]any)["definition"], file["model"].(map[string]any)["definition"]) ||
		!reflect.DeepEqual(a["references"], file["references"]) {
		t.Fatal("the copy's file differs in its definition or its references")
	}
}

func TestANameOrADescriptionWithANULIsRefusedWithASentence(t *testing.T) {
	w := newPortableWorld(t)
	for _, field := range []string{"name", "description"} {
		f := w.foreign(nil)
		f["model"].(map[string]any)[field] = "Ven\x00dite"
		for _, rec := range []*httptest.ResponseRecorder{
			w.plan(w.editor, w.target, map[string]any{"file": f}),
			w.importTo(w.editor, w.target, map[string]any{"file": f, "mode": "new"}),
		} {
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "NUL") {
				t.Fatalf("%s: %d %s", field, rec.Code, rec.Body)
			}
		}
	}
	rec := w.importTo(w.editor, w.target, map[string]any{"file": w.foreign(nil), "mode": "new", "file_name": "a\x00b.json"})
	w.status(rec.Body, http.StatusUnprocessableEntity, rec.Code)
}

func TestSiblingFoldersOfOneNameLeaveAPermissionsDatasourceUnmatched(t *testing.T) {
	w := newPortableWorld(t)
	// a second «Security» under another parent is a different path; two under the same parent are the same path
	twin := w.mk("projects", row{"name": "Security", "parent_id": w.folder})
	w.mk("datasources", row{"name": "permissions", "project_id": twin})
	p := readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)}))
	if got, how := p.ref("datasource:9003"); got != 0 || how != "" {
		t.Fatalf("two permissions datasources of one name in one path: matched to %d by «%s»", got, how)
	}
	// the person may choose one
	p = readPortablePlan(t, w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil), "matches": map[string]any{"datasource:9003": w.perms}}))
	if got, how := p.ref("datasource:9003"); got != w.perms || how != "chosen" {
		t.Fatalf("the person chooses: %d %s", got, how)
	}
}

func TestAnImportThatWouldWriteAnotherModelsTableSaysSo(t *testing.T) {
	w := newPortableWorld(t)
	type clash struct {
		Clash *struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
			Model  string `json:"model"`
		} `json:"materialized_clash"`
	}
	read := func(rec *httptest.ResponseRecorder) *struct {
		Name   string `json:"name"`
		Reason string `json:"reason"`
		Model  string `json:"model"`
	} {
		t.Helper()
		w.status(rec.Body, http.StatusOK, rec.Code)
		var c clash
		if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		return c.Clash
	}
	if read(w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)})) != nil {
		t.Fatal("nothing writes that table yet")
	}
	// another model wrote «Vendite table» in the folder the file's folder is matched to
	writer := w.create(w.editor, w.folder, "Writer", w.model(nil))
	table := w.mk("datasources", row{"name": "Vendite table", "project_id": w.models})
	if n := w.count(`UPDATE semantic_models SET materialized_datasource_id = $1 WHERE id = $2 RETURNING 1`, table, writer.ID); n != 1 {
		t.Fatal("set")
	}
	c := read(w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil)}))
	if c == nil || c.Reason != "datasource" || c.Name != "Vendite table" || c.Model != "Writer" {
		t.Fatalf("%+v", c)
	}
	// replacing that model's own draft is no clash
	if read(w.plan(w.editor, w.folder, map[string]any{"file": w.foreign(nil), "model_id": writer.ID})) != nil {
		t.Fatal("a model may keep its own table")
	}
	// the folder left out: nothing would be written
	if read(w.plan(w.editor, w.target, map[string]any{"file": w.foreign(nil), "matches": map[string]any{"folder:9005": nil}})) != nil {
		t.Fatal("a draft left live writes nothing")
	}
	if n := w.count(`UPDATE semantic_models SET materialized_datasource_id = NULL WHERE id = $1 RETURNING 1`, writer.ID); n != 1 {
		t.Fatal("unset")
	}
	// a file of this installation whose model still exists: the copy would write the original's table
	origin := w.create(w.editor, w.folder, "Origin", w.full())
	file := portableMap(t, w.export(w.editor, origin.ID, "").Body.Bytes())
	c = read(w.plan(w.editor, w.target, map[string]any{"file": file}))
	if c == nil || c.Reason != "origin" || c.Model != "Origin" {
		t.Fatalf("%+v", c)
	}
}
