package api

// A flow as a JSON file, and back (docs/specs/flow-export-import.md): the export names every
// object the definition holds by kind, name and folder; the import matches them in this
// installation, shows the matching (the plan) and writes the flow only once it is confirmed,
// through the checks a save has.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/copynames"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/enginepolicy"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

const (
	flowFileFormat  = "tabularia.flow"
	flowFileVersion = 1
	flowFileMax     = 5 << 20 // bytes
	flowCandidates  = 500     // the most objects offered for one reference
)

func init() {
	register("flows_export", func(d *Deps) []server.Route {
		a := func(pattern string, h func(http.ResponseWriter, *http.Request, *auth.Principal)) http.Handler {
			return server.Authed(d.Auth, pattern, h)
		}
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/flows/{flow_id}/export", Handler: a("/flows/{flow_id}/export", d.exportFlow)},
			{Method: http.MethodPost, Pattern: "/projects/{project_id}/flows/import/plan",
				Handler: a("/projects/{project_id}/flows/import/plan", d.planFlowImport)},
			{Method: http.MethodPost, Pattern: "/projects/{project_id}/flows/import",
				Handler: a("/projects/{project_id}/flows/import", d.importFlow)},
		}
	})
}

// flowRefKeys are the keys of a node that name another object, and its kind: flowaccess's
// (reach.go), and the Bayesian model a node pins.
var flowRefKeys = map[string]string{
	"datasourceId": "datasource", "flowId": "flow", "connectionId": "connection",
	"mirrorConnectionId": "connection", "projectId": "folder", "environmentId": "environment",
	"registryId": "registry", "scriptId": "saved_script", "bayesModelId": "bayes_model",
}

// flowRefNames are the names kept beside an id for display, by kind: an import gives them the
// matched object's name.
var flowRefNames = map[string][]string{
	"datasource": {"dsName"}, "flow": {"flowName"}, "environment": {"environmentName"},
	"registry": {"registryName"}, "saved_script": {"scriptName"},
}

// flowKindTables say where each kind lives: its table, its folder column, its type column.
var flowKindTables = map[string][3]string{
	"datasource":   {"datasources", "project_id", "''"},
	"flow":         {"flows", "project_id", "''"},
	"connection":   {"connections", "project_id", "db_type"},
	"folder":       {"projects", "parent_id", "''"},
	"environment":  {"script_environments", "NULL::bigint", "''"},
	"registry":     {"container_registries", "NULL::bigint", "''"},
	"saved_script": {"saved_scripts", "project_id", "''"},
	"bayes_model":  {"bayes_models", "project_id", "''"},
}

// storagePrefixes are the beginnings of a storage key (objects.CollectStorageKeys).
var storagePrefixes = []string{"datasets/", "out/", "raw/", "cache/"}

// FlowFileRef is one object the flow names, as the file says it.
type FlowFileRef struct {
	Ref      string   `json:"ref"`
	Kind     string   `json:"kind"`
	ID       *int64   `json:"id,omitempty"`
	Name     *string  `json:"name,omitempty"`
	Folder   []string `json:"folder,omitempty"`
	Type     string   `json:"type,omitempty"`
	Version  *int64   `json:"version,omitempty"`
	Filename string   `json:"filename,omitempty"`
}

type flowFileFlow struct {
	Name             string  `json:"name"`
	Description      string  `json:"description"`
	Engine           string  `json:"engine"`
	ProductionEngine *string `json:"production_engine"`
	Definition       any     `json:"definition"`
}

type flowFile struct {
	Format        string            `json:"format"`
	FormatVersion int               `json:"format_version"`
	ExportedFrom  map[string]string `json:"exported_from"`
	Flow          flowFileFlow      `json:"flow"`
	References    []FlowFileRef     `json:"references" openapi:"nullable"`
}

// refSite is one place of the definition that holds an id.
type refSite struct {
	m    map[string]any
	key  string
	kind string
	id   int64
}

// uploadSite is a source of an uploaded file: its keys name another installation's objects.
type uploadSite struct {
	m        map[string]any
	filename string
}

func (s refSite) ref() string { return fmt.Sprintf("%s:%d", s.kind, s.id) }

// jsonID is an id as a decoded JSON value holds it: a number or a text of digits.
func jsonID(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		n, err := strconv.ParseInt(x.String(), 10, 64)
		return n, err == nil && n >= 0
	case float64:
		return int64(x), x >= 0 && x == float64(int64(x))
	case string:
		if x == "" || strings.TrimLeft(x, "0123456789") != "" {
			return 0, false
		}
		n, err := strconv.ParseInt(x, 10, 64)
		return n, err == nil
	}
	return 0, false
}

// sitesOf walks a decoded definition for every id and every uploaded file it holds.
func sitesOf(def any) ([]refSite, []uploadSite) {
	var refs []refSite
	var uploads []uploadSite
	var walk func(any)
	walk = func(n any) {
		switch x := n.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if kind, ok := flowRefKeys[k]; ok {
					if id, ok := jsonID(x[k]); ok {
						refs = append(refs, refSite{m: x, key: k, kind: kind, id: id})
					}
				}
			}
			if pk, _ := x["parquetKey"].(string); pk != "" {
				if _, ds := jsonID(x["datasourceId"]); !ds {
					name, _ := x["filename"].(string)
					uploads = append(uploads, uploadSite{m: x, filename: name})
				}
			}
			for _, k := range keys {
				walk(x[k])
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(def)
	return refs, uploads
}

// decodeFlowJSON decodes keeping numbers as they are written (a 1.0 stays a 1.0).
func decodeFlowJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// catObj is an object of the catalog, as a reference is matched to it.
type catObj struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Folder  []string `json:"folder" openapi:"nullable"`
	project *int64
	typ     string
}

// flowCatalog answers what the import and the export ask of the catalog, for one person.
type flowCatalog struct {
	q        *request
	parents  map[int64]*int64
	names    map[int64]string
	readable map[int64]bool
	editable map[int64]bool
}

func (q *request) flowCatalog() (*flowCatalog, error) {
	c := &flowCatalog{q: q, parents: map[int64]*int64{}, names: map[int64]string{}}
	rows, err := q.d.DB.Query(q.ctx, `SELECT id, name, parent_id FROM projects`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		var parent *int64
		if err := rows.Scan(&id, &name, &parent); err != nil {
			rows.Close()
			return nil, err
		}
		c.names[id], c.parents[id] = name, parent
	}
	rows.Close()
	if c.readable, err = q.c.Readable(q.ctx); err != nil {
		return nil, err
	}
	if c.editable, err = q.c.Projects(q.ctx, perm.Edit); err != nil {
		return nil, err
	}
	return c, nil
}

// path is a folder's path from its root, as the interface says it (useFolderPaths.pathOf).
func (c *flowCatalog) path(id *int64) []string {
	var out []string
	seen := map[int64]bool{}
	for id != nil && !seen[*id] {
		seen[*id] = true
		name, ok := c.names[*id]
		if !ok {
			break
		}
		out = append([]string{name}, out...)
		id = c.parents[*id]
	}
	return out
}

// usable says whether the person may use an object of this kind in that folder: a folder to
// publish into needs EDIT, any other object of a folder VIEW; an environment or a registry has
// no folder (the save's checks judge them).
func (c *flowCatalog) usable(kind string, project *int64, id int64) bool {
	switch kind {
	case "folder":
		return c.editable[id]
	case "environment", "registry":
		return true
	}
	return project != nil && c.readable[*project]
}

func (c *flowCatalog) scan(kind string, where string, args ...any) ([]catObj, error) {
	t := flowKindTables[kind]
	project := t[1]
	if project == "parent_id" {
		project = "parent_id::bigint"
	}
	rows, err := c.q.d.DB.Query(c.q.ctx, fmt.Sprintf(`SELECT id, name, %s, %s FROM %s %s ORDER BY name, id`,
		project, t[2], pgx.Identifier{t[0]}.Sanitize(), where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catObj
	for rows.Next() {
		var o catObj
		if err := rows.Scan(&o.ID, &o.Name, &o.project, &o.typ); err != nil {
			return nil, err
		}
		if kind == "folder" {
			o.Folder = c.path(&o.ID)
		} else {
			o.Folder = c.path(o.project)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// one is the object of a kind with that id, nil when there is none.
func (c *flowCatalog) one(kind string, id int64) (*catObj, error) {
	found, err := c.scan(kind, "WHERE id = $1", id)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// candidates are the objects of a kind the person may use (of that type, for a connection).
func (c *flowCatalog) candidates(kind, typ string) ([]catObj, error) {
	all, err := c.scan(kind, "")
	if err != nil {
		return nil, err
	}
	out := []catObj{}
	for _, o := range all {
		if (typ == "" || o.typ == typ) && c.usable(kind, o.project, o.ID) {
			out = append(out, o)
		}
	}
	return out, nil
}

// bayesVersion says whether a Bayesian model has that version.
func (c *flowCatalog) bayesVersion(model, version int64) (bool, error) {
	var one int
	err := c.q.d.DB.QueryRow(c.q.ctx, `SELECT 1 FROM bayes_model_versions WHERE model_id = $1 AND version = $2`, model, version).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func sameFolder(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// match finds the object a reference names here: the same id with the same name (a file this
// installation exported: here only), else the same name in a folder of the same path, else the
// only one of that name. "" when none. The ids of two installations say nothing of each other.
func match(ref FlowFileRef, cands []catObj, here bool) (*catObj, string) {
	if ref.Name == nil {
		if ref.ID != nil && here {
			for i := range cands {
				if cands[i].ID == *ref.ID {
					return &cands[i], "id" // no name given: the exporter could not see it
				}
			}
		}
		return nil, ""
	}
	if ref.ID != nil && here {
		for i := range cands {
			if cands[i].ID == *ref.ID && cands[i].Name == *ref.Name {
				return &cands[i], "same"
			}
		}
	}
	var named []int
	for i := range cands {
		if cands[i].Name == *ref.Name {
			if sameFolder(cands[i].Folder, ref.Folder) {
				return &cands[i], "path"
			}
			named = append(named, i)
		}
	}
	if len(named) == 1 {
		return &cands[named[0]], "name"
	}
	return nil, ""
}

// ── export ────────────────────────────────────────────────────────────────────────────────

func (d *Deps) exportFlow(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "flow_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	f := q.flow(ids[0])
	if f == nil || !q.ensure(f.ProjectID, perm.View) {
		return
	}
	if q.refused(q.acc.EnsureCanOpen(q.ctx, f.Definition)) {
		return
	}
	file, err := q.flowFileOf(f)
	if err != nil {
		q.fail(err)
		return
	}
	body, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		q.fail(err)
		return
	}
	q.audit(audit.Event{Action: "flow.export", TargetType: strp("flow"), TargetID: &f.ID, TargetLabel: &f.Name})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", dbtContentDisposition(f.Name, ".tabularia-flow.json"))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(body, '\n'))
}

// flowFileOf is the file of a flow: its definition as it is, and a label for every object it
// names (an object the person cannot see goes by kind and id only).
func (q *request) flowFileOf(f *flowRow) (*flowFile, error) {
	cat, err := q.flowCatalog()
	if err != nil {
		return nil, err
	}
	return q.flowFileWith(f, cat)
}

// flowFileWith is flowFileOf with the catalog given (Git's names every object, whoever writes).
func (q *request) flowFileWith(f *flowRow, cat *flowCatalog) (*flowFile, error) {
	def, err := decodeFlowJSON([]byte(orEmptyObject(f.Definition)))
	if err != nil {
		return nil, err
	}
	refs, uploads := sitesOf(def)
	listed := map[string]bool{}
	out := []FlowFileRef{}
	for _, s := range refs {
		key := s.ref()
		if listed[key] {
			continue
		}
		listed[key] = true
		id := s.id
		label := FlowFileRef{Ref: key, Kind: s.kind, ID: &id}
		o, err := cat.one(s.kind, s.id)
		if err != nil {
			return nil, err
		}
		if o != nil && (cat.usable(s.kind, o.project, o.ID) || cat.readable[o.ID] && s.kind == "folder") {
			name := o.Name
			label.Name, label.Folder, label.Type = &name, o.Folder, o.typ
		}
		if s.kind == "bayes_model" {
			if v, ok := jsonID(s.m["bayesModelVersion"]); ok {
				label.Version = &v
			}
		}
		out = append(out, label)
	}
	for i, u := range uploads {
		out = append(out, FlowFileRef{Ref: fmt.Sprintf("upload:%d", i+1), Kind: "upload", Filename: u.filename})
	}
	return &flowFile{Format: flowFileFormat, FormatVersion: flowFileVersion,
		// the flow's id here, and this installation: an installation following the branch knows it
		// renamed or moved (docs/specs/flow-git-follow.md); an import here may trust its ids
		ExportedFrom: exportedFrom(q.d, f.ID),
		Flow: flowFileFlow{Name: f.Name, Description: f.Description, Engine: f.Engine, ProductionEngine: f.ProductionEngine,
			Definition: def},
		References: out}, nil
}

func exportedFrom(d *Deps, flowID int64) map[string]string {
	out := map[string]string{"app_version": d.Config.AppVersion, "flow_id": strconv.FormatInt(flowID, 10)}
	if id := gitWriter(d); id != "" {
		out["installation"] = id
	}
	return out
}

// fromHere says the file was exported by this installation: its ids are this installation's.
func (q *request) fromHere(file map[string]any) bool {
	from, _ := file["exported_from"].(map[string]any)
	inst, _ := from["installation"].(string)
	if inst == "" {
		return false
	}
	return inst == gitWriter(q.d) || slices.Contains(gitWriterAlso(q.d), inst)
}

func orEmptyObject(s string) string {
	if strings.TrimSpace(s) == "" {
		return "{}"
	}
	return s
}

// ── import ────────────────────────────────────────────────────────────────────────────────

// importRequest is the body of the plan and of the import.
type importRequest struct {
	File     json.RawMessage   `json:"file"`
	FileName string            `json:"file_name"`
	Matches  map[string]*int64 `json:"matches"`
	Mode     string            `json:"mode"`
	FlowID   *int64            `json:"flow_id"`
}

// readImport reads the body and the file in it, refusing what is not a flow's file.
func (q *request) readImport(w http.ResponseWriter, r *http.Request) (*importRequest, map[string]any, *auth.Refusal) {
	var req importRequest
	raw := http.MaxBytesReader(w, r.Body, flowFileMax+64<<10)
	if err := json.NewDecoder(raw).Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return nil, nil, &auth.Refusal{Status: http.StatusRequestEntityTooLarge, Detail: "The file is larger than 5 MB: it is not a flow's file"}
		}
		return nil, nil, &auth.Refusal{Status: 422, Detail: "The request is not JSON"}
	}
	file, ref := checkFlowFile(req.File)
	if ref != nil {
		return nil, nil, ref
	}
	return &req, file, nil
}

// checkFlowFile decodes a flow's file, refusing what is not one or is of a later format.
func checkFlowFile(raw []byte) (map[string]any, *auth.Refusal) {
	decoded, err := decodeFlowJSON(raw)
	file, ok := decoded.(map[string]any)
	if err != nil || !ok || file["format"] != flowFileFormat {
		return nil, &auth.Refusal{Status: 422, Detail: "This is not a Tabularia flow's file"}
	}
	version, _ := jsonID(file["format_version"])
	if version < 1 || version > flowFileVersion {
		return nil, &auth.Refusal{Status: 422, Detail: fmt.Sprintf(
			"This flow's file is of a later format (%v) than this Tabularia reads (%d): upgrade Tabularia to import it",
			file["format_version"], flowFileVersion)}
	}
	flow, _ := file["flow"].(map[string]any)
	if flow == nil {
		return nil, &auth.Refusal{Status: 422, Detail: "The file holds no flow"}
	}
	if _, ok := flow["definition"].(map[string]any); !ok {
		return nil, &auth.Refusal{Status: 422, Detail: "The file's flow has no definition"}
	}
	return file, nil
}

// fileLabels are the file's references by ref.
func fileLabels(file map[string]any) map[string]FlowFileRef {
	out := map[string]FlowFileRef{}
	raw, err := json.Marshal(file["references"])
	if err != nil {
		return out
	}
	var refs []FlowFileRef
	if json.Unmarshal(raw, &refs) == nil {
		for _, r := range refs {
			out[r.Ref] = r
		}
	}
	return out
}

// planRef is one reference as the plan answers it.
type planRef struct {
	FlowFileRef
	Match      *catObj  `json:"match"`
	How        string   `json:"how,omitempty"`
	Note       string   `json:"note,omitempty"`
	Candidates []catObj `json:"candidates" openapi:"nullable"`
}

type importPlan struct {
	Name           string `json:"name"`
	ExistingFlowID *int64 `json:"existing_flow_id"`
	// that flow comes from Git: a new version of it is refused (docs/specs/flow-git-follow.md)
	ExistingFlowGitManaged bool      `json:"existing_flow_git_managed"`
	References             []planRef `json:"references"`
	Uploads                []string  `json:"uploads"`
	// a new flow only: a new version keeps the flow's own engines
	Engines []EngineReplaced `json:"engines"`
}

// EngineReplaced is an engine a flow's file names that is not offered here, and the one used in its place.
type EngineReplaced struct {
	Asked      string `json:"asked"`
	Used       string `json:"used"` // the production's: "" when it runs on the development engine
	Production bool   `json:"production"`
}

// fileEngines are the engines a flow's file asks for, where they are offered here. In place of a ClickHouse server that
// is not, the default ClickHouse (the same dialect); else the installation's default for the development engine, none
// for the production's. What was replaced is said.
func (q *request) fileEngines(flow map[string]any) (engine string, prod *string, replaced []EngineReplaced, ref *auth.Refusal, err error) {
	offered := func(raw *string) (*string, bool, error) { // the engine to use, nil when there is none; whether it is the one asked
		if raw == nil || pyStrip(*raw) == "" {
			return nil, true, nil
		}
		e, ref, err := q.validateEngine(raw)
		if err != nil || ref == nil {
			return &e, true, err
		}
		asked := strings.ToLower(pyStrip(*raw))
		if family := enginepolicy.Family(asked); family != asked {
			if e, ref, err = q.validateEngine(&family); err != nil || ref == nil {
				return &e, false, err
			}
		}
		return nil, false, nil
	}
	asked := anyStr(flow["engine"])
	e, same, err := offered(asked)
	if err != nil {
		return "", nil, nil, nil, err
	}
	if e != nil {
		engine = *e
	} else if engine, ref, err = q.validateEngine(nil); ref != nil || err != nil {
		return "", nil, nil, ref, err
	}
	if !same {
		replaced = append(replaced, EngineReplaced{Asked: runes(*asked, 40), Used: engine})
	}
	asked = anyStr(flow["production_engine"])
	if prod, same, err = offered(asked); err != nil {
		return "", nil, nil, nil, err
	}
	if !same {
		replaced = append(replaced, EngineReplaced{Asked: runes(*asked, 40), Used: derefOr(prod, ""), Production: true})
	}
	return engine, prod, replaced, nil, nil
}

// replacedDetail is the engines replaced, for the audit.
func replacedDetail(replaced []EngineReplaced) []any {
	out := []any{}
	for _, r := range replaced {
		out = append(out, pyjson.Object{{Key: "asked", Value: r.Asked}, {Key: "used", Value: r.Used}, {Key: "production", Value: r.Production}})
	}
	return out
}

// plan matches every reference of the definition in this installation.
func (q *request) plan(file map[string]any, def any) (*importPlan, map[string]planRef, error) {
	cat, err := q.flowCatalog()
	if err != nil {
		return nil, nil, err
	}
	return q.planWith(cat, file, def, nil)
}

// planWith is plan in a given catalog; first, when given, says the object a reference stands
// for before the usual matching (the followed branch's map: flow-git-follow.md), with how.
func (q *request) planWith(cat *flowCatalog, file map[string]any, def any,
	first func(label FlowFileRef, cands []catObj) (*catObj, string)) (*importPlan, map[string]planRef, error) {
	var err error
	labels := fileLabels(file)
	here := first == nil && q.fromHere(file) // a followed branch's files are never this installation's
	refs, uploads := sitesOf(def)
	byRef := map[string]planRef{}
	order := []string{}
	cands := map[string][]catObj{}
	for _, s := range refs {
		key := s.ref()
		if _, done := byRef[key]; done {
			continue
		}
		label, ok := labels[key]
		if !ok {
			id := s.id
			label = FlowFileRef{Ref: key, Kind: s.kind, ID: &id}
		}
		label.Kind = s.kind
		ck := s.kind + "\x00" + label.Type
		if _, ok := cands[ck]; !ok {
			if cands[ck], err = cat.candidates(s.kind, label.Type); err != nil {
				return nil, nil, err
			}
		}
		pr := planRef{FlowFileRef: label, Candidates: cands[ck]}
		m, how := (*catObj)(nil), ""
		if first != nil {
			m, how = first(label, cands[ck])
		}
		if m == nil {
			m, how = match(label, cands[ck], here)
		}
		if m != nil {
			pr.Match, pr.How = m, how
			if s.kind == "bayes_model" && label.Version != nil {
				has, err := cat.bayesVersion(m.ID, *label.Version)
				if err != nil {
					return nil, nil, err
				}
				if !has {
					pr.Match, pr.How, pr.Note = nil, "", fmt.Sprintf("version %d of «%s» is not here", *label.Version, m.Name)
				}
			}
		}
		byRef[key] = pr // every candidate: a choice is checked against them all
		order = append(order, key)
	}
	plan := &importPlan{References: []planRef{}, Uploads: []string{}, Engines: []EngineReplaced{}}
	for _, k := range order {
		pr := byRef[k]
		if len(pr.Candidates) > flowCandidates { // the list offered is cut, not what may be chosen
			pr.Candidates = pr.Candidates[:flowCandidates]
		}
		plan.References = append(plan.References, pr)
	}
	for _, u := range uploads {
		plan.Uploads = append(plan.Uploads, u.filename)
	}
	return plan, byRef, nil
}

func (d *Deps) planFlowImport(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	if !q.importFolder(ids[0]) {
		return
	}
	req, file, ref := q.readImport(w, r)
	if q.refused(ref, nil) {
		return
	}
	_ = req
	flow := file["flow"].(map[string]any)
	plan, _, err := q.plan(file, flow["definition"])
	if err != nil {
		q.fail(err)
		return
	}
	_, _, replaced, ref, err := q.fileEngines(flow)
	if q.refused(ref, err) {
		return
	}
	plan.Engines = append(plan.Engines, replaced...)
	plan.Name, _ = flow["name"].(string)
	if plan.ExistingFlowID, err = q.sameNameFlow(ids[0], plan.Name); err != nil {
		q.fail(err)
		return
	}
	if plan.ExistingFlowID != nil {
		if err := d.DB.QueryRow(q.ctx, `SELECT git_managed FROM flows WHERE id = $1`, *plan.ExistingFlowID).
			Scan(&plan.ExistingFlowGitManaged); err != nil {
			q.fail(err)
			return
		}
	}
	server.JSON(w, http.StatusOK, plan)
}

// importFolder is the folder an import writes into: it exists, and the person may edit it.
func (q *request) importFolder(id int64) bool {
	if exists, err := q.projectExists(id); err != nil {
		q.fail(err)
		return false
	} else if !exists {
		q.refuse(http.StatusNotFound, "Folder not found")
		return false
	}
	return q.ensure(id, perm.Edit)
}

func (q *request) sameNameFlow(project int64, name string) (*int64, error) {
	var id int64
	err := q.d.DB.QueryRow(q.ctx, `SELECT id FROM flows WHERE project_id = $1 AND name = $2 ORDER BY id LIMIT 1`, project, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// rewrite gives the definition this installation's ids (docs/specs/flow-export-import.md,
// «How the definition is rewritten»): a matched reference takes the object's id and name, a
// source of a matched datasource its snapshot as it is now; a reference left to fix and an
// uploaded file are emptied and say what is missing; no other storage key stays.
func (q *request) rewrite(def any, chosen map[string]*catObj, labels map[string]planRef) error {
	refs, uploads := sitesOf(def)
	var strip func(any) any
	strip = func(n any) any {
		switch x := n.(type) {
		case map[string]any:
			for k, v := range x {
				x[k] = strip(v)
			}
		case []any:
			for i, v := range x {
				x[i] = strip(v)
			}
		case string:
			for _, p := range storagePrefixes {
				if strings.HasPrefix(x, p) {
					return nil
				}
			}
		}
		return n
	}
	strip(def)
	for _, u := range uploads {
		delete(u.m, "datasetId")
		u.m["parquetKey"], u.m["bucket"] = nil, nil
		u.m["importMissing"] = map[string]any{"kind": "upload", "filename": u.filename}
	}
	for _, s := range refs {
		key := s.ref()
		o := chosen[key]
		if o == nil {
			label := labels[key]
			missing := map[string]any{"kind": s.kind}
			if label.Name != nil {
				missing["name"] = *label.Name
			}
			if len(label.Folder) > 0 {
				missing["folder"] = label.Folder
			}
			if label.Note != "" {
				missing["note"] = label.Note
			}
			s.m[s.key] = nil
			s.m["importMissing"] = missing
			continue
		}
		s.m[s.key] = json.Number(strconv.FormatInt(o.ID, 10))
		for _, name := range flowRefNames[s.kind] {
			if _, has := s.m[name]; has {
				s.m[name] = o.Name
			}
		}
		_, source := s.m["parquetKey"]
		if s.kind == "datasource" && s.key == "datasourceId" && source {
			var bucket, key, columns string
			var rows *int64
			err := q.d.DB.QueryRow(q.ctx, `SELECT bucket, key, rows, columns FROM datasources WHERE id = $1`, o.ID).
				Scan(&bucket, &key, &rows, &columns)
			if err != nil {
				return err
			}
			s.m["bucket"], s.m["parquetKey"] = bucket, key
			if rows != nil {
				s.m["rows"] = *rows
			}
			if cols, err := decodeFlowJSON([]byte(orEmptyList(columns))); err == nil {
				s.m["columns"] = cols
			}
		}
	}
	return nil
}

func (d *Deps) importFlow(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	project := ids[0]
	q := d.req(w, r, p)
	if !q.importFolder(project) {
		return
	}
	req, file, ref := q.readImport(w, r)
	if q.refused(ref, nil) {
		return
	}
	if req.Mode != "new" && req.Mode != "version" {
		q.refuse(422, "The import's mode is «new» or «version»")
		return
	}
	flow := file["flow"].(map[string]any)
	def := flow["definition"]
	_, byRef, err := q.plan(file, def)
	if err != nil {
		q.fail(err)
		return
	}
	// what the person chose for each reference; a reference they said nothing of keeps the plan's
	chosen := map[string]*catObj{}
	for key, pr := range byRef {
		pick, said := req.Matches[key]
		switch {
		case !said:
			chosen[key] = pr.Match
		case pick == nil:
			chosen[key] = nil // left to fix
		default:
			var found *catObj
			for i := range pr.Candidates {
				if pr.Candidates[i].ID == *pick {
					found = &pr.Candidates[i]
				}
			}
			if found == nil {
				q.refuse(422, fmt.Sprintf("The %s chosen for «%s» is not one you may use here", strings.ReplaceAll(pr.Kind, "_", " "),
					derefOr(pr.Name, pr.Ref)))
				return
			}
			if pr.Kind == "bayes_model" && pr.Version != nil {
				has, err := (&flowCatalog{q: q}).bayesVersion(found.ID, *pr.Version)
				if err != nil {
					q.fail(err)
					return
				}
				if !has {
					q.refuse(422, fmt.Sprintf("The Bayesian model «%s» has no version %d: choose another, or leave it to fix",
						found.Name, *pr.Version))
					return
				}
			}
			chosen[key] = found
		}
	}
	if err := q.rewrite(def, chosen, byRef); err != nil {
		q.fail(err)
		return
	}
	raw, err := json.Marshal(def)
	if err != nil {
		q.fail(err)
		return
	}
	definition := string(raw)
	note := "imported from file"
	if name := strings.TrimSpace(req.FileName); name != "" {
		note = "imported from " + runes(name, 120)
	}
	left := 0
	for _, o := range chosen {
		if o == nil {
			left++
		}
	}
	detail := pyjson.Object{{Key: "project_id", Value: project}, {Key: "mode", Value: req.Mode},
		{Key: "file_name", Value: req.FileName}, {Key: "references", Value: int64(len(chosen))}, {Key: "to_fix", Value: int64(left)}}

	if req.Mode == "version" {
		if req.FlowID == nil {
			q.refuse(422, "Which flow takes the new version: flow_id is missing")
			return
		}
		f := q.flow(*req.FlowID)
		if f == nil || !q.ensure(f.ProjectID, perm.Edit) || q.gitManagedRefused(f) {
			return
		}
		if f.ProjectID != project {
			q.refuse(422, "The flow that takes the new version is not in this folder")
			return
		}
		if q.refused(q.authorizeDefinitionKeys(definition)) || q.refused(q.acc.EnsureCanOpen(q.ctx, f.Definition)) ||
			q.refused(q.checkSave(f.Definition, definition)) {
			return
		}
		before := f.Definition
		// the draft only: a schedule is judged when the flow is published; its columns are not
		// written back (changed meanwhile, they keep what they are)
		ref, err := q.writePinned(before, definition, func(tx pgx.Tx) error {
			tag, err := tx.Exec(q.ctx, `UPDATE flows SET definition = $2, updated_at = $3 WHERE id = $1 AND NOT git_managed`,
				f.ID, definition, time.Now().UTC())
			if err == nil && tag.RowsAffected() == 0 {
				return errSavedFromGit
			}
			return err
		})
		if errors.Is(err, errSavedFromGit) {
			q.refuse(http.StatusConflict, "This flow now comes from Git: it is changed in the repository, not here")
			return
		}
		if q.refused(ref, err) {
			return
		}
		if f, err = q.snapshotVersion(f.ID, note); err != nil {
			q.fail(err)
			return
		}
		q.audit(audit.Event{Action: "flow.import", TargetType: strp("flow"), TargetID: &f.ID, TargetLabel: &f.Name, Detail: detail})
		if f, err = q.reread(f.ID); err != nil {
			q.fail(err)
			return
		}
		server.JSON(w, http.StatusOK, f.detail())
		return
	}

	name, _ := flow["name"].(string)
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Imported flow"
	}
	if q.refused(checkFlowName(name), nil) || q.refused(q.authorizeDefinitionKeys(definition)) || q.refused(q.checkSave("", definition)) {
		return
	}
	if taken, err := q.sameNameFlow(project, name); err != nil {
		q.fail(err)
		return
	} else if taken != nil {
		if name, err = copynames.Free(q.ctx, q.d.DB, "flows", project, name); err != nil {
			q.fail(err)
			return
		}
	}
	// the file's engines where this installation offers them, its defaults otherwise
	engine, prod, replaced, ref, err := q.fileEngines(flow)
	if q.refused(ref, err) {
		return
	}
	if len(replaced) > 0 {
		detail = append(detail, pyjson.KV{Key: "engines_replaced", Value: replacedDetail(replaced)})
	}
	description, _ := flow["description"].(string)
	f, ref, err := q.insertFlow(&flowRow{Name: name, Description: description, Definition: definition, ProjectID: project,
		OwnerID: &q.p.User.ID, Engine: engine, ProductionEngine: prod})
	if q.refused(ref, err) {
		return
	}
	if _, err = q.snapshotVersion(f.ID, note); err != nil {
		q.fail(err)
		return
	}
	q.audit(audit.Event{Action: "flow.import", TargetType: strp("flow"), TargetID: &f.ID, TargetLabel: &f.Name, Detail: detail})
	if f, err = q.reread(f.ID); err != nil {
		q.fail(err)
		return
	}
	server.JSON(w, http.StatusCreated, f.detail())
}

func derefOr(s *string, or string) string {
	if s != nil {
		return *s
	}
	return or
}
