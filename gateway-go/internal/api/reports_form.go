package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd/gatewaymodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reportdef"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/versioned"
)

// problemRefusal is Problem.http: the 422 of a definition with that problem.
func problemRefusal(err error, definition any) error {
	p, ok := reportdef.AsProblem(err)
	if !ok {
		return err
	}
	return &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: reportdef.Refusal([]pyjson.Object{p.Dict(definition)}, &p.Where)}
}

// parameters is GET /reports/{report_id}/parameters (report_parameters): the parameters as the
// form shows them, the values of the query string steering the choices.
func (h *objectsAPI) parameters(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, h.param)
	if !ok {
		return
	}
	ids = inColumn(ids)
	ctx, c := r.Context(), perm.For(h.d.DB, &p.User)
	it := h.visible(w, r, c, ids[0])
	if it == nil {
		return
	}
	content, err := h.kind.ContentOf(ctx, h.d.DB, it, nil)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	def, ok := content.(pyjson.Object)
	if !ok {
		h.fail(w, r, versioned.ErrNotAnObject)
		return
	}
	out, err := h.resolver(c).ParametersOut(ctx, def, queryParams(pyd.ParseQuery(r.URL.RawQuery)),
		func(string) (pyjson.Object, error) { return def, nil }, "")
	if err != nil {
		h.writeErr(w, r, nil, err)
		return
	}
	server.JSON(w, http.StatusOK, out)
}

// parametersEdited is POST /reports/{report_id}/parameters (report_parameters_being_edited): the
// same for the editor's definition, not saved yet (EDIT on the folder).
func (h *objectsAPI) parametersEdited(w http.ResponseWriter, r *http.Request, p *auth.Principal, body pyd.Body, raw []byte) {
	var params pyd.Params
	rid := params.Path(h.param, r.PathValue(h.param), pyd.Int())
	b := params.Body(body, gatewaymodels.ParametersRequest)
	if resp := params.Response(); resp != nil {
		resp.Write(w)
		return
	}
	ctx, c := r.Context(), perm.For(h.d.DB, &p.User)
	if _, ok := h.beingEdited(w, r, c, rid, nil); !ok {
		return
	}
	definition := toPython(b.Get("definition"))
	def, err := reportdef.CheckParameters(definition)
	if err != nil {
		h.writeErr(w, r, raw, problemRefusal(err, definition))
		return
	}
	given, err := reports.GivenParams(toPython(b.Get("params")).(pyjson.Object))
	if err != nil {
		h.writeErr(w, r, raw, err)
		return
	}
	out, err := h.resolver(c).ParametersOut(ctx, def, given, func(name string) (pyjson.Object, error) {
		return reportdef.CheckDataset(definition, name)
	}, "")
	if err != nil {
		h.writeErr(w, r, raw, err)
		return
	}
	server.JSON(w, http.StatusOK, out)
}

// fieldsOut is FieldsOut, without what is None (response_model_exclude_none).
type fieldsOut struct {
	Dataset string          `json:"dataset"`
	Fields  []reports.Field `json:"fields"`
	Rows    *json64         `json:"rows,omitempty"`
	Over    *bool           `json:"over,omitempty"`
	MaxRows *json64         `json:"max_rows,omitempty"`
	// of a dataset from a model (docs/specs/semantic-model-consumers.md, «The designers»): the first rows of the answer, what
	// the model says when the answer has nothing to show the reader (`no_rows_visible`), and what stopped the question
	Preview      []any  `json:"preview,omitempty"`
	Notice       string `json:"notice,omitempty"`
	PreviewError string `json:"preview_error,omitempty"`
	// the engine the model's question is asked on (the model's own, or the installation's default): what the dialog says the cost of
	Engine string `json:"engine,omitempty"`
}

type json64 = int64

// fields is POST /reports/{report_id}/fields (report_fields): a dataset's columns, of the saved
// definition (VIEW) or of the editor's (EDIT), and its rows counted at the same time.
func (h *objectsAPI) fields(w http.ResponseWriter, r *http.Request, p *auth.Principal, body pyd.Body, raw []byte) {
	var params pyd.Params
	rid := params.Path(h.param, r.PathValue(h.param), pyd.Int())
	b := params.Body(body, gatewaymodels.ReportsFieldsRequest)
	if resp := params.Response(); resp != nil {
		resp.Write(w)
		return
	}
	ctx, c := r.Context(), perm.For(h.d.DB, &p.User)
	it := h.visible(w, r, c, idOf(rid))
	if it == nil {
		return
	}
	dataset := b.Get("dataset").(string)
	var def pyjson.Object
	if dv := b.Get("definition"); dv != nil {
		if !h.ensure(w, r, c, it.ProjectID, perm.Edit) {
			return
		}
		definition := toPython(dv)
		checked, err := reportdef.CheckDataset(definition, dataset)
		if err != nil {
			h.writeErr(w, r, raw, problemRefusal(err, definition))
			return
		}
		def = checked
	} else {
		content, err := h.kind.ContentOf(ctx, h.d.DB, it, nil)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if def, _ = content.(pyjson.Object); def == nil {
			h.fail(w, r, versioned.ErrNotAnObject)
			return
		}
	}
	h.fieldsOf(w, r, c, raw, def, dataset, fmt.Sprintf("u%d:%s:%d", p.User.ID, h.kind.Label, it.ID))
}

// fieldsOf reads the columns and, at the same time, counts the rows (never an error of its own).
func (h *objectsAPI) fieldsOf(w http.ResponseWriter, r *http.Request, c *perm.Checker, raw []byte, def pyjson.Object, dataset, slot string) {
	ctx := r.Context()
	rs := h.resolver(c)
	if src := datasetSource(def, dataset); src != nil {
		if kind, _ := src.Get("kind"); kind == "semantic_model" {
			h.modelFieldsOf(w, r, c, rs, raw, def, src, dataset, slot, !asksNoCount(raw))
			return
		}
	}
	toCount, err := rs.ToCount(ctx, def, dataset)
	if err != nil {
		h.writeErr(w, r, raw, err)
		return
	}
	var counted pyjson.Object
	var wg sync.WaitGroup
	if toCount != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			counted = rs.CountRows(ctx, toCount, slot+":count")
		}()
	}
	found, err := rs.Fields(ctx, def, dataset, slot+":fields")
	wg.Wait()
	if err != nil {
		if h.inOurWords != nil {
			err = h.inOurWords(err)
		}
		h.writeErr(w, r, raw, err)
		return
	}
	out := fieldsOut{Dataset: dataset, Fields: found}
	if counted != nil {
		rows, _ := counted.Get("rows")
		over, _ := counted.Get("over")
		maxRows, _ := counted.Get("max_rows")
		rv, ov, mv := rows.(int64), over.(bool), maxRows.(int64)
		out.Rows, out.Over, out.MaxRows = &rv, &ov, &mv
	}
	server.JSON(w, http.StatusOK, out)
}

// datasetSource is the `source` of the dataset of that name, nil when the definition has none.
func datasetSource(def pyjson.Object, dataset string) pyjson.Object {
	datasets, _ := def.Get("datasets")
	list, _ := datasets.([]any)
	for _, d := range list {
		o, _ := d.(pyjson.Object)
		if name, _ := o.Get("name"); name == dataset {
			v, _ := o.Get("source")
			s, _ := v.(pyjson.Object)
			return s
		}
	}
	return nil
}

// modelFieldsOf is fields of a dataset that asks a semantic model (docs/specs/semantic-model-consumers.md, «The designers»):
// the columns are what the model's describe says, with the role and the roll-up of each, nothing read; the question is then
// asked, as a dataset reads it with the parameters' defaults, so that the rows are counted and the first of them shown. A
// question that cannot be asked is said in the answer (`preview_error`), not as a refusal of the columns.
func (h *objectsAPI) modelFieldsOf(w http.ResponseWriter, r *http.Request, c *perm.Checker, rs *reports.Resolver, raw []byte,
	def, src pyjson.Object, dataset, slot string, count bool) {
	ctx := r.Context()
	if !h.d.semanticPreviewOn() {
		h.writeErr(w, r, raw, &reports.Refusal{Status: http.StatusUnprocessableEntity, Model: true, Detail: semanticPreviewOffText})
		return
	}
	cols, engineName, err := semanticDatasets{h.d}.DescribeOn(ctx, c, src)
	if err != nil {
		h.writeErr(w, r, raw, err)
		return
	}
	out := fieldsOut{Dataset: dataset, Fields: []reports.Field{}, Engine: engineName}
	for _, f := range reports.ModelFields(cols) {
		o, _ := f.(pyjson.Object)
		name, _ := o.Get("name")
		typ, _ := o.Get("type")
		model, _ := o.Get("model")
		n, _ := name.(string)
		t, _ := typ.(string)
		out.Fields = append(out.Fields, reports.Field{Name: n, Type: t, Model: model})
	}
	if !count {
		server.JSON(w, http.StatusOK, out)
		return
	}
	// the count of one dataset, of one dialog or one page: a newer one of the same knocks the older down, never another's
	slot = slot + ":" + dataset + ":" + askedSlot(raw)
	toCount, err := rs.ToCount(ctx, def, dataset)
	if err != nil {
		if h.inOurWords != nil {
			err = h.inOurWords(err)
		}
		out.PreviewError = previewRefusalText(err)
		server.JSON(w, http.StatusOK, out)
		return
	}
	if toCount == nil {
		out.PreviewError = "The question could not be asked here: a parameter its filters read has no value, or the model cannot be read as it is now. Give the parameter a default."
	}
	if toCount != nil {
		counted, said := rs.CountModel(ctx, toCount, slot+":count", h.kind.Label)
		out.PreviewError = said
		if counted != nil {
			rows, _ := counted.Get("rows")
			over, _ := counted.Get("over")
			maxRows, _ := counted.Get("max_rows")
			rv, ov, mv := rows.(int64), over.(bool), maxRows.(int64)
			out.Rows, out.Over, out.MaxRows = &rv, &ov, &mv
			if p, ok := counted.Get("preview"); ok {
				out.Preview, _ = p.([]any)
			}
			if n, ok := counted.Get("notice"); ok {
				out.Notice, _ = n.(string)
			}
		}
	}
	server.JSON(w, http.StatusOK, out)
}

// asksNoCount is a request that says `"count": false`: the columns of a dataset from a model and nothing read (what the
// designer wants when a field is dropped on a tile, to know its class without asking the model a question).
func asksNoCount(raw []byte) bool {
	var asked struct {
		Count *bool `json:"count"`
	}
	return json.Unmarshal(raw, &asked) == nil && asked.Count != nil && !*asked.Count
}

// askedSlot is the name a request gives its count (`"slot": "dialog"`), letters and digits only, so that two places that ask for the
// same dataset do not knock each other's down.
func askedSlot(raw []byte) string {
	var asked struct {
		Slot string `json:"slot"`
	}
	if json.Unmarshal(raw, &asked) != nil {
		return ""
	}
	out := make([]rune, 0, 16)
	for _, r := range asked.Slot {
		if len(out) < 16 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			out = append(out, r)
		}
	}
	return string(out)
}

// fieldsRequest is the body of the fields routes, as the reference says it: what the Python model has, and what only the Go one reads.
type fieldsRequest struct {
	Dataset    string `json:"dataset"`
	Definition any    `json:"definition,omitempty"`
	// Count false asks for the columns of a dataset from a model and nothing read
	Count *bool `json:"count,omitempty"`
	// Slot names who asks (a dialog, a page), so that their counts of one dataset do not stop each other
	Slot string `json:"slot,omitempty"`
}

// dashboardFieldsRequest is the same body for the dashboards' route, which the reference names apart.
type dashboardFieldsRequest fieldsRequest

// previewRefusalText is what a refusal says, in its words; any other error is said in general ones.
func previewRefusalText(err error) string {
	var ref *reports.Refusal
	if errors.As(err, &ref) {
		if d, ok := ref.Detail.(string); ok {
			return d
		}
	}
	return "The model could not be asked now: try again in a moment"
}
