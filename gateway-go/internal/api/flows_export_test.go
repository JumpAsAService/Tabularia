package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A flow as a JSON file, and back (docs/specs/flow-export-import.md), through the routes on a
// database of the test alone. What is defended: the file names every object by kind, name and
// folder, with no secret, its numbers as they were written; the plan matches each reference in
// the installation (the same id, the same name in the same folder, the only one of that name),
// and says what it cannot match; the import rewrites the definition with this installation's
// ids and snapshots, leaves what is missing to fix, never keeps another installation's storage
// key, makes a new flow or a new version, and refuses a file of another format or an object the
// person may not use.

type exportWorld struct {
	*trashWorld
	ds, other, conn, flow int64
	dsKey                 string
}

func newExportWorld(t *testing.T) *exportWorld {
	w := &exportWorld{trashWorld: newTrashWorld(t)}
	w.dsKey = "datasets/1/orders.parquet"
	w.ds = w.mk("datasources", row{"name": "orders", "project_id": w.folder, "bucket": "data-prep", "key": w.dsKey, "rows": 42,
		"columns": `[{"name": "id", "dtype": "Int64"}]`, "kind": "database"})
	hidden := w.mk("projects", row{"name": "Hidden"})
	w.other = w.mk("datasources", row{"name": "secret", "project_id": hidden, "bucket": "data-prep", "key": "datasets/2/s.parquet",
		"columns": `[]`, "kind": "database"})
	w.conn = w.mk("connections", row{"name": "Warehouse", "project_id": w.folder, "db_type": "postgresql", "host": "db.x.test"})
	def := fmt.Sprintf(`{"nodes": [
		{"id": "s", "type": "source", "data": {"datasourceId": %d, "bucket": "data-prep", "parquetKey": %q, "rows": 41, "dsName": "orders"}},
		{"id": "u", "type": "source", "data": {"datasourceId": null, "bucket": "data-prep", "parquetKey": "datasets/up/prices.parquet", "filename": "prices.xlsx", "datasetId": 7}},
		{"id": "f", "type": "operation", "data": {"opType": "filter", "params": {"column": "amount", "operator": "gt", "value": 1.0}}},
		{"id": "o", "type": "output", "data": {"destType": "database", "connectionId": %d, "table": "margins", "mode": "append"}}],
		"edges": [{"id": "e1", "source": "s", "target": "f"}, {"id": "e2", "source": "f", "target": "o"}]}`, w.ds, w.dsKey, w.conn)
	w.flow = w.mk("flows", row{"name": "Margins", "project_id": w.folder, "definition": def, "engine": "duckdb"})
	return w
}

func (w *exportWorld) export() (map[string]any, string) {
	w.t.Helper()
	rec := w.call(w.editor, http.MethodGet, fmt.Sprintf("/flows/%d/export", w.flow), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "Margins.tabularia-flow.json") {
		w.t.Fatalf("export: %d %s %s", rec.Code, rec.Header(), rec.Body)
	}
	var file map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &file); err != nil {
		w.t.Fatal(err)
	}
	return file, rec.Body.String()
}

func refsOf(file map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range file["references"].([]any) {
		ref := r.(map[string]any)
		out[ref["ref"].(string)] = ref
	}
	return out
}

func TestAFlowIsExportedWithEveryObjectItNamesAndNoSecret(t *testing.T) {
	w := newExportWorld(t)
	file, raw := w.export()
	if file["format"] != "tabularia.flow" || file["format_version"] != 1.0 {
		t.Fatalf("%s", raw)
	}
	refs := refsOf(file)
	ds, conn := refs[fmt.Sprintf("datasource:%d", w.ds)], refs[fmt.Sprintf("connection:%d", w.conn)]
	if ds["name"] != "orders" || fmt.Sprint(ds["folder"]) != "[Folder]" || conn["name"] != "Warehouse" || conn["type"] != "postgresql" {
		t.Fatalf("labels: %v %v", ds, conn)
	}
	if refs["upload:1"]["filename"] != "prices.xlsx" || len(refs) != 3 {
		t.Fatalf("references: %v", refs)
	}
	// numbers as they were written, keys sorted and indented, no secret of the connection
	if !strings.Contains(raw, `"value": 1.0`) || strings.Contains(raw, "password") || !strings.Contains(raw, "\n  \"flow\": {") {
		t.Fatalf("%s", raw)
	}
	if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'flow.export' AND target_id = $1`, w.flow); n != 1 {
		t.Fatal("the export is not in the audit")
	}
}

func (w *exportWorld) plan(file map[string]any) map[string]any {
	w.t.Helper()
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flows/import/plan", w.folder), map[string]any{"file": file})
	if rec.Code != http.StatusOK {
		w.t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		w.t.Fatal(err)
	}
	return out
}

func planRefs(plan map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, r := range plan["references"].([]any) {
		ref := r.(map[string]any)
		out[ref["ref"].(string)] = ref
	}
	return out
}

func (w *exportWorld) importing(file map[string]any, more map[string]any) (int, map[string]any) {
	w.t.Helper()
	body := map[string]any{"file": file, "file_name": "margins.tabularia-flow.json", "mode": "new"}
	for k, v := range more {
		body[k] = v
	}
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flows/import", w.folder), body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func exportedNode(t *testing.T, flow map[string]any, id string) map[string]any {
	t.Helper()
	var def map[string]any
	if err := json.Unmarshal([]byte(flow["definition"].(string)), &def); err != nil {
		t.Fatal(err)
	}
	for _, n := range def["nodes"].([]any) {
		node := n.(map[string]any)
		if node["id"] == id {
			return node["data"].(map[string]any)
		}
	}
	t.Fatalf("no node %s", id)
	return nil
}

func TestOnTheSameInstallationEveryObjectIsFoundAndTheFlowComesBackAsANewOne(t *testing.T) {
	t.Setenv("GIT__WRITER_ID", "test-writer") // the test world has no key to print: its files name it so
	w := newExportWorld(t)
	file, _ := w.export()
	plan := w.plan(file)
	if plan["name"] != "Margins" || plan["existing_flow_id"] != float64(w.flow) {
		t.Fatalf("plan: %v", plan)
	}
	refs := planRefs(plan)
	for _, key := range []string{fmt.Sprintf("datasource:%d", w.ds), fmt.Sprintf("connection:%d", w.conn)} {
		if refs[key]["how"] != "same" {
			t.Errorf("%s: %v", key, refs[key])
		}
	}
	if fmt.Sprint(plan["uploads"]) != "[prices.xlsx]" {
		t.Errorf("uploads: %v", plan["uploads"])
	}
	// the hidden folder's datasource is never offered
	for _, c := range refs[fmt.Sprintf("datasource:%d", w.ds)]["candidates"].([]any) {
		if c.(map[string]any)["name"] == "secret" {
			t.Fatal("a datasource of a folder the person cannot read is offered")
		}
	}

	code, flow := w.importing(file, nil)
	if code != http.StatusCreated || flow["name"] == "Margins" || !strings.HasPrefix(flow["name"].(string), "Margins (") {
		t.Fatalf("%d %v", code, flow)
	}
	src := exportedNode(t, flow, "s")
	if src["datasourceId"] != float64(w.ds) || src["parquetKey"] != w.dsKey || src["rows"] != 42.0 {
		t.Fatalf("the source takes the datasource as it is now: %v", src)
	}
	up := exportedNode(t, flow, "u")
	if up["parquetKey"] != nil || up["bucket"] != nil || up["datasetId"] != nil || up["filename"] != "prices.xlsx" ||
		up["importMissing"].(map[string]any)["kind"] != "upload" {
		t.Fatalf("an uploaded file asks to be uploaded again: %v", up)
	}
	if out := exportedNode(t, flow, "o"); out["connectionId"] != float64(w.conn) {
		t.Fatalf("output: %v", out)
	}
	if n := w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1 AND note = 'imported from margins.tabularia-flow.json'`,
		int64(flow["id"].(float64))); n != 1 {
		t.Fatal("the version does not say it was imported")
	}
}

func TestOnAnotherInstallationObjectsAreFoundByNameAndWhatIsMissingIsLeftToFix(t *testing.T) {
	w := newExportWorld(t)
	file, _ := w.export()
	// as another installation's file: other ids, and a datasource of a name this one has not
	raw, _ := json.Marshal(file)
	text := strings.ReplaceAll(string(raw), fmt.Sprintf(`"datasourceId":%d`, w.ds), `"datasourceId":9001`)
	text = strings.ReplaceAll(text, fmt.Sprintf(`"ref":"datasource:%d"`, w.ds), `"ref":"datasource:9001"`)
	text = strings.ReplaceAll(text, fmt.Sprintf(`"id":%d,"kind":"datasource"`, w.ds), `"id":9001,"kind":"datasource"`)
	text = strings.ReplaceAll(text, fmt.Sprintf(`"connectionId":%d`, w.conn), `"connectionId":9002`)
	text = strings.ReplaceAll(text, fmt.Sprintf(`"connection:%d"`, w.conn), `"connection:9002"`)
	text = strings.ReplaceAll(text, fmt.Sprintf(`"id":%d,"kind":"connection"`, w.conn), `"id":9002,"kind":"connection"`)
	text = strings.ReplaceAll(text, `"name":"orders"`, `"name":"orders of elsewhere"`)
	var other map[string]any
	if err := json.Unmarshal([]byte(text), &other); err != nil {
		t.Fatal(err)
	}
	refs := planRefs(w.plan(other))
	if refs["connection:9002"]["how"] != "path" || refs["connection:9002"]["match"].(map[string]any)["id"] != float64(w.conn) {
		t.Fatalf("the connection by its name in the same folder: %v", refs["connection:9002"])
	}
	if refs["datasource:9001"]["match"] != nil {
		t.Fatalf("a datasource of another name is matched: %v", refs["datasource:9001"])
	}
	// left to fix: the node says what it misses
	code, flow := w.importing(other, map[string]any{"matches": map[string]any{"datasource:9001": nil}})
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, flow)
	}
	src := exportedNode(t, flow, "s")
	missing, _ := src["importMissing"].(map[string]any)
	if src["datasourceId"] != nil || src["parquetKey"] != nil || missing["name"] != "orders of elsewhere" || missing["kind"] != "datasource" {
		t.Fatalf("to fix: %v", src)
	}
	// or matched by hand to one the person may use; never to one they may not
	if code, flow = w.importing(other, map[string]any{"matches": map[string]any{"datasource:9001": w.ds}}); code != http.StatusCreated ||
		exportedNode(t, flow, "s")["datasourceId"] != float64(w.ds) {
		t.Fatalf("%d %v", code, flow)
	}
	if code, out := w.importing(other, map[string]any{"matches": map[string]any{"datasource:9001": w.other}}); code != 422 ||
		!strings.Contains(fmt.Sprint(out["detail"]), "not one you may use") {
		t.Fatalf("%d %v", code, out)
	}
}

func TestAnImportCanBeANewVersionOfTheFlowOfThatName(t *testing.T) {
	w := newExportWorld(t)
	file, _ := w.export()
	file["flow"].(map[string]any)["description"] = "ignored by a new version"
	code, flow := w.importing(file, map[string]any{"mode": "version", "flow_id": w.flow})
	if code != http.StatusOK || flow["id"] != float64(w.flow) || flow["name"] != "Margins" {
		t.Fatalf("%d %v", code, flow)
	}
	if n := w.count(`SELECT count(*) FROM flows WHERE project_id = $1`, w.folder); n != 1 {
		t.Fatal("a new version made another flow")
	}
	if n := w.count(`SELECT count(*) FROM flow_versions WHERE flow_id = $1 AND note LIKE 'imported from %'`, w.flow); n != 1 {
		t.Fatal("the new version does not say it was imported")
	}
}

func TestWhatIsNotAFlowsFileIsRefused(t *testing.T) {
	w := newExportWorld(t)
	file, _ := w.export()
	later := map[string]any{}
	for k, v := range file {
		later[k] = v
	}
	later["format_version"] = 2
	for _, c := range []struct {
		file any
		said string
	}{
		{map[string]any{"format": "something"}, "not a Tabularia flow's file"},
		{later, "later format"},
		{map[string]any{"format": "tabularia.flow", "format_version": 1, "flow": map[string]any{"name": "x"}}, "no definition"},
	} {
		rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flows/import/plan", w.folder), map[string]any{"file": c.file})
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), c.said) {
			t.Errorf("%s: %d %s", c.said, rec.Code, rec.Body)
		}
	}
	// no import into a folder the person cannot edit
	hidden := w.count(`SELECT id FROM projects WHERE name = 'Hidden'`)
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/flows/import/plan", hidden), map[string]any{"file": file}); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("a folder the person cannot edit: %d %s", rec.Code, rec.Body)
	}
}
