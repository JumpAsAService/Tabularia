package api

// A semantic model as a JSON file, and back (docs/specs/semantic-model-git.md, step 1): the export
// names every datasource and folder the model holds by kind, name and folder; the import matches
// them in this installation, shows the matching (the plan) and writes the model, as a draft, only
// once it is confirmed, through the checks a save has. The matching is the flows'
// (flows_export.go), stricter for the datasource a row rule reads its permissions from.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/copynames"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/enginepolicy"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// ── the file ──────────────────────────────────────────────────────────────────

// semanticFileWith is the file of a model: `content` is its definition (the draft's, a version's,
// the published one's), and every datasource and folder it holds gets a label from the catalog
// `cat` shows. An object the catalog's person cannot see goes by kind and id only.
func (q *request) semanticFileWith(cat *flowCatalog, id int64, name, description, content string) (*semanticmodels.File, error) {
	def, err := semanticmodels.DecodeDefinition([]byte(content))
	if err != nil {
		return nil, err
	}
	uses := semanticmodels.Uses(def)
	refs := []semanticmodels.FileRef{}
	for _, r := range semanticmodels.References(semanticmodels.Sites(def)) {
		oid := r.ID
		label := semanticmodels.FileRef{Ref: r.Ref, Kind: r.Kind, ID: &oid, Role: r.Role}
		o, err := cat.one(r.Kind, r.ID)
		if err != nil {
			return nil, err
		}
		if o != nil && (cat.usable(r.Kind, o.project, o.ID) || r.Kind == semanticmodels.KindFolder && cat.readable[o.ID]) {
			n := o.Name
			label.Name, label.Folder = &n, o.Folder
			if r.Kind == semanticmodels.KindDatasource {
				label.Uses = uses[r.ID]
			}
		}
		refs = append(refs, label)
	}
	return &semanticmodels.File{Format: semanticmodels.FileFormat, FormatVersion: semanticmodels.FileVersion,
		ExportedFrom: q.semanticExportedFrom(id),
		Model:        semanticmodels.FileModel{Name: name, Description: description, Definition: def},
		References:   refs}, nil
}

// semanticExportedFrom says where a file comes from: the model's id and this installation, so that an
// import here may trust the ids, and a following installation knows a model renamed or moved.
func (q *request) semanticExportedFrom(modelID int64) map[string]string {
	out := map[string]string{"app_version": q.d.Config.AppVersion, "model_id": strconv.FormatInt(modelID, 10)}
	if id := gitWriter(q.d); id != "" {
		out["installation"] = id
	}
	return out
}

// semanticFromHere says the file was exported by this installation: its ids are this installation's.
func semanticFromHere(d *Deps, p *semanticmodels.Parsed) bool {
	inst := p.ExportedFrom["installation"]
	return inst != "" && (inst == gitWriter(d) || slices.Contains(gitWriterAlso(d), inst))
}

// exportSemanticModel is GET /semantic-models/{model_id}/export: the draft, or `?version=N`, as a file.
func exportSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok {
		return
	}
	content, version := m.Draft, int64(0)
	if raw := r.URL.Query().Get("version"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			detail(w, http.StatusUnprocessableEntity, "The version is a number")
			return
		}
		v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, n)
		if err != nil {
			fail(d, w, "semantic models: the version to export", err)
			return
		}
		if v == nil {
			detail(w, http.StatusNotFound, "Version not found")
			return
		}
		content, version = v.Content, n
	}
	q := d.req(w, r, p)
	cat, err := q.flowCatalog()
	if err != nil {
		fail(d, w, "semantic models: the catalog", err)
		return
	}
	file, err := q.semanticFileWith(cat, m.ID, m.Name, m.Description, content)
	if err != nil {
		fail(d, w, "semantic models: the file", err)
		return
	}
	body, err := file.Marshal()
	if err != nil {
		fail(d, w, "semantic models: the file", err)
		return
	}
	detailOf := pyjson.Object{{Key: "version", Value: nil}}
	if version > 0 {
		detailOf = pyjson.Object{{Key: "version", Value: version}}
	}
	audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "semantic_model.export", TargetType: scPtrStr("semantic_model"),
		TargetID: scPtrInt(m.ID), TargetLabel: scPtrStr(m.Name), Detail: detailOf})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Disposition", dbtContentDisposition(m.Name, semanticmodels.FileSuffix))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// ── the import: reading and matching ─────────────────────────────────────────────

// semanticImportIn is the body of the plan and of the import.
type semanticImportIn struct {
	File     json.RawMessage   `json:"file"`
	FileName string            `json:"file_name"`
	Matches  map[string]*int64 `json:"matches"`
	// Mode is `new` or `replace_draft`; ModelID and BaseHash (the hash of the draft the plan showed) say which draft.
	Mode     string  `json:"mode"`
	ModelID  *int64  `json:"model_id"`
	BaseHash *string `json:"base_hash"`
}

// semanticPlanPlace is what holds a reference: `facts`, `table`, `loose` (a table on the diagram, out of the model),
// `row_rule` or `materialized`, and the name of the table or of the rule's attribute.
type semanticPlanPlace struct {
	Place string `json:"place"`
	Name  string `json:"name,omitempty"`
}

// semanticPlanRef is one reference as the plan answers it.
type semanticPlanRef struct {
	Ref    string   `json:"ref"`
	Kind   string   `json:"kind"`
	ID     *int64   `json:"id,omitempty"`
	Name   *string  `json:"name,omitempty"`
	Folder []string `json:"folder,omitempty"`
	// Role is `row_rule_permissions` (never matched to a lone namesake; there is no leaving it out) or `materialized`
	// (the folder a materialized model writes to: it may be left out, and the draft is then live)
	Role string `json:"role,omitempty"`
	// Where says what holds it in the model, in words
	Where []string `json:"where"`
	// Places are the same, for a page that says them in its own language
	Places []semanticPlanPlace `json:"places"`
	// Uses are the columns the model reads from it, and Missing those the matched datasource lacks (when its columns are known)
	Uses         []string `json:"uses"`
	Missing      []string `json:"missing"`
	ColumnsKnown bool     `json:"columns_known"`
	Match        *catObj  `json:"match"`
	// How is `same` (this installation's own object), `path`, `name` (the only one of that name) or `chosen`
	How        string   `json:"how,omitempty"`
	Candidates []catObj `json:"candidates" openapi:"nullable"`
}

// semanticPlanExisting is the model of that name in the folder: what replacing its draft would lose.
type semanticPlanExisting struct {
	ID        int64  `json:"id"`
	Published bool   `json:"published"`
	DraftHash string `json:"draft_hash"`
	// DraftChanged: the draft differs from the published version (always, for a model never published)
	DraftChanged bool `json:"draft_changed"`
}

// semanticPlanEngine says whether the model's engine can be used here.
type semanticPlanEngine struct {
	Name      string   `json:"name"`
	Available bool     `json:"available"`
	Usable    []string `json:"usable"`
}

type semanticImportPlan struct {
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Existing    *semanticPlanExisting `json:"existing" openapi:"nullable"`
	References  []semanticPlanRef     `json:"references"`
	// Engine is null when the model names none (the installation's default is used)
	Engine *semanticPlanEngine `json:"engine" openapi:"nullable"`
	// MaterializedClash is set when the table the draft would write, in the folder it is matched to, is one another model
	// writes (a run would overwrite it): the window proposes to leave the draft live
	MaterializedClash *semanticMaterializedClash `json:"materialized_clash" openapi:"nullable"`
}

// semanticMaterializedClash says whose table the imported model would write over: `datasource` (a datasource of that
// name in that folder, written by the model `model`) or `origin` (the file comes from this installation, and the model it
// was exported from still exists).
type semanticMaterializedClash struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Model  string `json:"model"`
}

// semanticLoaded is a file read, its references matched and the choice applied.
type semanticLoaded struct {
	in      *semanticImportIn
	parsed  *semanticmodels.Parsed
	refs    []*semanticmodels.RefOf
	plan    []semanticPlanRef
	chosen  map[string]*catObj
	byRef   map[string]*semanticPlanRef
	allCand map[string][]catObj
}

// readSemanticImport reads the body and the file in it; false once it has answered.
func readSemanticImport(d *Deps, w http.ResponseWriter, r *http.Request) (*semanticImportIn, *semanticmodels.Parsed, bool) {
	limit := int64(semanticmodels.FileMax + 64<<10)
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			detail(w, http.StatusRequestEntityTooLarge, "The file is larger than 5 MB: it is not a semantic model's file")
		} else {
			detail(w, http.StatusBadRequest, "The request could not be read")
		}
		return nil, nil, false
	}
	var in semanticImportIn
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		detail(w, http.StatusUnprocessableEntity, "The request is not valid JSON, or not of the expected shape")
		return nil, nil, false
	}
	if strings.ContainsRune(in.FileName, 0) {
		detail(w, http.StatusUnprocessableEntity, "A name cannot hold a NUL character")
		return nil, nil, false
	}
	if len(in.File) > semanticmodels.FileMax {
		detail(w, http.StatusRequestEntityTooLarge, "The file is larger than 5 MB: it is not a semantic model's file")
		return nil, nil, false
	}
	parsed, err := semanticmodels.Parse(in.File)
	if err != nil {
		var bad *semanticmodels.Unreadable
		if errors.As(err, &bad) {
			detail(w, http.StatusUnprocessableEntity, bad.Detail)
		} else {
			fail(d, w, "semantic models: reading the file", err)
		}
		return nil, nil, false
	}
	// the definition's own shape, before anything is matched: ids of another installation are only numbers here
	shaped, err := json.Marshal(parsed.Definition)
	if err != nil {
		fail(d, w, "semantic models: the file's definition", err)
		return nil, nil, false
	}
	if _, problems := semanticmodels.Check(shaped, false); len(problems) > 0 {
		semanticRefuse(w, "The file's model does not pass the checks of a model", problems)
		return nil, nil, false
	}
	return &in, parsed, true
}

// semanticMatch finds the object a reference names here, as the flows do (the same id with the same name,
// for a file this installation exported; the same name in a folder of the same path; the only one of that
// name), except that a permissions datasource is never matched to a lone namesake.
func semanticMatch(ref *semanticmodels.RefOf, label semanticmodels.FileRef, cands []catObj, here bool) (*catObj, string) {
	m, how := match(FlowFileRef{Ref: label.Ref, Kind: label.Kind, ID: label.ID, Name: label.Name, Folder: label.Folder}, cands, here)
	if m != nil && ref.Strict() && how == "name" {
		return nil, ""
	}
	// sibling folders may be called alike: two objects of one name in one path are not told apart, so none is taken
	if m != nil && ref.Strict() && how == "path" {
		n := 0
		for _, c := range cands {
			if label.Name != nil && c.Name == *label.Name && sameFolder(c.Folder, label.Folder) {
				n++
			}
		}
		if n != 1 {
			return nil, ""
		}
	}
	return m, how
}

// semanticLoad matches every reference of a read file and applies what the person chose: a pick that is
// not one of the candidates is a 422; it answers and returns false.
func (q *request) semanticLoad(in *semanticImportIn, parsed *semanticmodels.Parsed) (*semanticLoaded, bool) {
	cat, err := q.flowCatalog()
	if err != nil {
		q.fail(err)
		return nil, false
	}
	sites := semanticmodels.Sites(parsed.Definition)
	refs := semanticmodels.References(sites)
	uses := semanticmodels.Uses(parsed.Definition)
	here := semanticFromHere(q.d, parsed)
	l := &semanticLoaded{in: in, parsed: parsed, refs: refs, chosen: map[string]*catObj{}, byRef: map[string]*semanticPlanRef{},
		allCand: map[string][]catObj{}}
	for _, r := range refs {
		label, ok := parsed.References[r.Ref]
		if !ok {
			id := r.ID
			label = semanticmodels.FileRef{Ref: r.Ref, Kind: r.Kind, ID: &id}
		}
		label.Kind = r.Kind
		if _, ok := l.allCand[r.Kind]; !ok {
			if l.allCand[r.Kind], err = cat.candidates(r.Kind, ""); err != nil {
				q.fail(err)
				return nil, false
			}
		}
		cands := l.allCand[r.Kind]
		pr := semanticPlanRef{Ref: r.Ref, Kind: r.Kind, ID: label.ID, Name: label.Name, Folder: label.Folder, Role: r.Role,
			Where: []string{}, Places: []semanticPlanPlace{}, Uses: uses[r.ID], Missing: []string{}, Candidates: cands}
		if r.Kind == semanticmodels.KindFolder {
			pr.Uses = []string{}
		}
		if pr.Uses == nil {
			pr.Uses = []string{}
		}
		for _, s := range r.Sites {
			pr.Where = append(pr.Where, s.Item)
			pr.Places = append(pr.Places, semanticPlanPlace{Place: s.Place, Name: s.Name})
		}
		var m *catObj
		if pick, said := in.Matches[r.Ref]; said {
			if pick != nil {
				for i := range cands {
					if cands[i].ID == *pick {
						m = &cands[i]
					}
				}
				if m == nil {
					q.refuse(http.StatusUnprocessableEntity, fmt.Sprintf("The %s chosen for «%s» is not one you may use here", r.Kind, derefOr(label.Name, r.Ref)))
					return nil, false
				}
				pr.Match, pr.How = m, "chosen"
			}
		} else if m, pr.How = semanticMatch(r, label, cands, here); m != nil {
			pr.Match = m
		}
		l.chosen[r.Ref] = m
		l.plan = append(l.plan, pr)
	}
	for i := range l.plan {
		l.byRef[l.plan[i].Ref] = &l.plan[i]
	}
	return l, true
}

// semanticColumns are the names of the columns of a datasource, and whether they are known.
func (q *request) semanticColumns(id int64) ([]string, bool, error) {
	var columns *string
	if err := q.d.DB.QueryRow(q.ctx, `SELECT columns FROM datasources WHERE id = $1`, id).Scan(&columns); err != nil {
		return nil, false, err
	}
	if columns == nil {
		return nil, false, nil
	}
	var list []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal([]byte(*columns), &list) != nil || len(list) == 0 {
		return nil, false, nil
	}
	out := make([]string, 0, len(list))
	for _, c := range list {
		out = append(out, c.Name)
	}
	return out, true, nil
}

// planOut is the plan: the references with their candidates (cut to what a window can show: a choice is
// checked against all of them), the columns the matched datasources lack, the model of that name already
// there, and the engine.
func (q *request) semanticPlanOf(l *semanticLoaded, project int64) (*semanticImportPlan, error) {
	for i := range l.plan {
		pr := &l.plan[i]
		if pr.Kind == semanticmodels.KindDatasource && pr.Match != nil {
			cols, known, err := q.semanticColumns(pr.Match.ID)
			if err != nil {
				return nil, err
			}
			pr.ColumnsKnown = known
			if known {
				for _, u := range pr.Uses {
					if !slices.Contains(cols, u) {
						pr.Missing = append(pr.Missing, u)
					}
				}
			}
		}
		if len(pr.Candidates) > flowCandidates {
			pr.Candidates = pr.Candidates[:flowCandidates]
		}
	}
	plan := &semanticImportPlan{Name: l.parsed.Name, Description: l.parsed.Description, References: l.plan}
	if plan.References == nil {
		plan.References = []semanticPlanRef{}
	}
	var id int64
	err := q.d.DB.QueryRow(q.ctx, `SELECT id FROM semantic_models WHERE project_id = $1 AND name = $2`, project, l.parsed.Name).Scan(&id)
	if err == nil {
		m, err := semanticmodels.Get(q.ctx, q.d.DB, id)
		if err != nil {
			return nil, err
		}
		if m != nil {
			changed, err := semanticmodels.DraftChanged(q.ctx, q.d.DB, m)
			if err != nil {
				return nil, err
			}
			plan.Existing = &semanticPlanExisting{ID: m.ID, Published: m.PublishedVersion != nil, DraftHash: semanticmodels.DraftHash(m.Draft),
				DraftChanged: changed}
		}
	} else if !scNoRows(err) {
		return nil, err
	}
	if plan.MaterializedClash, err = q.semanticClash(l); err != nil {
		return nil, err
	}
	if engine, _ := l.parsed.Definition["engine"].(string); engine != "" && q.d.Engine != nil {
		rs := &reports.Resolver{Q: q.d.DB, C: q.c, Engine: q.d.Engine, Log: q.d.Log, SQL: q.d.SQL}
		pe := &semanticPlanEngine{Name: engine, Usable: []string{}}

		servers, err := enginepolicy.Servers(q.ctx, q.d.DB)
		if err != nil {
			return nil, err
		}
		for _, e := range append(slices.Clone(semanticmodels.Engines), servers...) {
			if _, err := rs.PickEngine(q.ctx, e); err == nil {
				pe.Usable = append(pe.Usable, e)
				if e == engine {
					pe.Available = true
				}
			}
		}
		plan.Engine = pe
	}
	return plan, nil
}

// planSemanticImport is POST /projects/{project_id}/semantic-models/import/plan: what the file would be matched to
// here, and what would be lost. Writes nothing. The `matches` the person has chosen so far are applied, so that the
// window asks again after each choice.
func planSemanticImport(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	q := d.req(w, r, p)
	if !q.importFolder(ids[0]) {
		return
	}
	in, parsed, ok := readSemanticImport(d, w, r)
	if !ok {
		return
	}
	l, ok := q.semanticLoad(in, parsed)
	if !ok {
		return
	}
	plan, err := q.semanticPlanOf(l, ids[0])
	if err != nil {
		q.fail(err)
		return
	}
	server.JSON(w, http.StatusOK, plan)
}

// ── the import: writing ─────────────────────────────────────────────────────────

// semanticRewritten gives the definition this installation's ids: every matched object takes its id; a
// materialized folder left out makes the draft live (said in the window, never silent). A datasource
// with no match is a 422 naming each one, with the path in the model: nothing is written.
func semanticRewritten(l *semanticLoaded) ([]byte, []semanticmodels.Problem, error) {
	var problems []semanticmodels.Problem
	leaveLive := false
	for _, r := range l.refs {
		o := l.chosen[r.Ref]
		if o == nil {
			if r.Role == semanticmodels.RoleMaterialized {
				leaveLive = true
				continue
			}
			label := l.byRef[r.Ref]
			what := r.Kind
			if label.Name != nil {
				what = "«" + *label.Name + "»"
			}
			for _, s := range r.Sites {
				problems = append(problems, semanticmodels.Problem{Path: s.Path, Item: s.Item,
					Message: fmt.Sprintf("There is no %s %s here to match: choose one", r.Kind, what)})
			}
			continue
		}
		for _, s := range r.Sites {
			s.Set(o.ID)
		}
	}
	if len(problems) > 0 {
		sort.SliceStable(problems, func(i, j int) bool { return problems[i].Path < problems[j].Path })
		return nil, problems, nil
	}
	if leaveLive {
		for _, k := range semanticmodels.OnlyMaterialized {
			delete(l.parsed.Definition, k)
		}
		l.parsed.Definition["mode"] = semanticmodels.ModeLive
	}
	raw, err := json.Marshal(l.parsed.Definition)
	return raw, nil, err
}

// importSemanticModel is POST /projects/{project_id}/semantic-models/import: the file as a draft, new or in
// place of the draft of the model the plan named. Never published by an import.
func importSemanticModel(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "project_id")
	if !ok {
		return
	}
	project := ids[0]
	ctx := r.Context()
	q := d.req(w, r, p)
	if !q.importFolder(project) {
		return
	}
	in, parsed, ok := readSemanticImport(d, w, r)
	if !ok {
		return
	}
	if in.Mode != "new" && in.Mode != "replace_draft" {
		detail(w, http.StatusUnprocessableEntity, "The import's mode is «new» or «replace_draft»")
		return
	}
	var target *semanticmodels.Model
	if in.Mode == "replace_draft" {
		if in.ModelID == nil || in.BaseHash == nil {
			detail(w, http.StatusUnprocessableEntity, "Which draft is replaced: model_id and the base_hash the plan showed are needed")
			return
		}
		if target, ok = semanticVisible(d, w, r, q.c, *in.ModelID); !ok || !scEnsure(d, w, ctx, q.c, target.ProjectID, perm.Edit) {
			return
		}
		if target.ProjectID != project {
			detail(w, http.StatusUnprocessableEntity, "The model whose draft is replaced is not in this folder")
			return
		}
		// the draft the person looked at: someone else saved another since (the same 409 as a save's)
		if current := semanticmodels.DraftHash(target.Draft); *in.BaseHash != current {
			stale := &semanticmodels.Stale{Current: current}
			server.JSON(w, http.StatusConflict, semanticModelStaleOut{Detail: stale.Error(), DraftHash: current})
			return
		}
	}
	l, ok := q.semanticLoad(in, parsed)
	if !ok {
		return
	}
	raw, problems, err := semanticRewritten(l)
	if err != nil {
		q.fail(err)
		return
	}
	if len(problems) > 0 {
		semanticRefuse(w, "The model cannot be imported until each datasource is matched", problems)
		return
	}
	// the checks of a save: the shape, then what the importer may read and write
	draft, _, err := semanticmodels.Prepare(ctx, q.c, d.DB, raw, false)
	if err != nil {
		semanticFailure(d, w, "semantic models: checking the imported model", err, smNameClash)
		return
	}
	matching := pyjson.Object{}
	keys := make([]string, 0, len(l.chosen))
	for k := range l.chosen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	left := int64(0)
	for _, k := range keys {
		if o := l.chosen[k]; o != nil {
			matching = append(matching, pyjson.KV{Key: k, Value: o.ID})
		} else {
			matching = append(matching, pyjson.KV{Key: k, Value: nil})
			left++
		}
	}
	event := audit.Event{Actor: &p.User, Action: "semantic_model.import", TargetType: scPtrStr("semantic_model")}
	detailOf := pyjson.Object{{Key: "project_id", Value: project}, {Key: "mode", Value: in.Mode}, {Key: "file_name", Value: runes(in.FileName, 120)},
		{Key: "matching", Value: matching}, {Key: "left_out", Value: left}}
	if in.Mode == "replace_draft" {
		if _, err := d.semanticStore().Update(ctx, target.ID, semanticmodels.Changes{Folder: target.ProjectID, Draft: draft, BaseHash: *in.BaseHash}); err != nil {
			semanticFailure(d, w, "semantic models: replacing the draft", err, smNameClash)
			return
		}
		event.TargetID, event.TargetLabel, event.Detail = scPtrInt(target.ID), scPtrStr(target.Name), detailOf
		audit.Record(ctx, d.DB, d.Log, event)
		semanticSendDetail(d, w, r, p, target.ID, http.StatusOK)
		return
	}
	name := pyd.Strip(parsed.Name)
	if name == "" {
		name = "Imported model"
	}
	if taken, err := semanticNameTaken(q, project, name); err != nil {
		q.fail(err)
		return
	} else if taken {
		if name, err = copynames.Free(ctx, d.DB, "semantic_models", project, name); err != nil {
			q.fail(err)
			return
		}
	}
	// the same checks as a creation's (a name, free in the folder)
	name, refusal, err := scObjectName(ctx, d.DB, "semantic_models", "semantic model", "semantic model", project, name, 0)
	if scAnswer(d, w, "semantic models: the imported model's name", refusal, err) {
		return
	}
	m, err := d.semanticStore().Create(ctx, semanticmodels.NewModel{ProjectID: project, Name: name, Description: pyd.Strip(parsed.Description),
		Draft: draft}, p.User.ID)
	if err != nil {
		semanticFailure(d, w, "semantic models: creating the imported model", err, smNameClash)
		return
	}
	event.TargetID, event.TargetLabel, event.Detail = scPtrInt(m.ID), scPtrStr(m.Name), detailOf
	audit.Record(ctx, d.DB, d.Log, event)
	semanticSendDetail(d, w, r, p, m.ID, http.StatusCreated)
}

func semanticNameTaken(q *request, project int64, name string) (bool, error) {
	var id int64
	err := q.d.DB.QueryRow(q.ctx, `SELECT id FROM semantic_models WHERE project_id = $1 AND name = $2`, project, name).Scan(&id)
	if err == nil {
		return true, nil
	}
	if scNoRows(err) {
		return false, nil
	}
	return false, err
}

// semanticClash looks for a model that writes the table this draft would write: a run of a model with the same output
// name and folder writes over the datasource of the one that ran first. Only a folder that is chosen (or matched) is
// looked at. `model_id` (the draft being replaced) is the one model that may keep its table.
func (q *request) semanticClash(l *semanticLoaded) (*semanticMaterializedClash, error) {
	mat, _ := l.parsed.Definition["materialized"].(map[string]any)
	name, _ := mat["name"].(string)
	if name == "" {
		return nil, nil
	}
	var folder *catObj
	for _, r := range l.refs {
		if r.Role == semanticmodels.RoleMaterialized {
			folder = l.chosen[r.Ref]
		}
	}
	if folder == nil {
		return nil, nil
	}
	var own int64
	if l.in.ModelID != nil {
		own = *l.in.ModelID
	}
	var writer string
	var writerID int64
	// the model's name is told only to whoever sees it
	told := func() string {
		if _, refusal, err := semanticmodels.GetVisible(q.ctx, q.c, q.d.DB, writerID); err != nil || refusal != nil {
			return ""
		}
		return writer
	}
	err := q.d.DB.QueryRow(q.ctx, `SELECT m.id, m.name FROM semantic_models m JOIN datasources d ON d.id = m.materialized_datasource_id
		WHERE d.project_id = $1 AND d.name = $2 AND m.id <> $3 ORDER BY m.id LIMIT 1`, folder.ID, name, own).Scan(&writerID, &writer)
	if err == nil {
		return &semanticMaterializedClash{Name: name, Reason: "datasource", Model: told()}, nil
	}
	if !scNoRows(err) {
		return nil, err
	}
	if semanticFromHere(q.d, l.parsed) {
		if origin, err := strconv.ParseInt(l.parsed.ExportedFrom["model_id"], 10, 64); err == nil && origin != own {
			writerID = origin
			err := q.d.DB.QueryRow(q.ctx, `SELECT name FROM semantic_models WHERE id = $1`, origin).Scan(&writer)
			if err == nil {
				return &semanticMaterializedClash{Name: name, Reason: "origin", Model: told()}, nil
			}
			if !scNoRows(err) {
				return nil, err
			}
		}
	}
	return nil, nil
}
