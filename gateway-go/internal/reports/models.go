package reports

// The datasets that read a semantic model (docs/specs/semantic-model-consumers.md, «The dataset from a model»): at every
// save the gateway checks the source for the person who saves and writes the dataset's `fields` from what the model's
// published version would answer; the client's copy of them is never trusted.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pystr"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reportdef"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reportparams"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// ModelReader is what a save needs of the semantic models: the gateway's, which holds the engine.
type ModelReader interface {
	// Describe checks the source `{model_id, attributes, measures, filters, sort}` as the person (`c`) may use it (VIEW on the
	// model's folder, the model published, every name in it) and says the columns of its answer, reading no data. A
	// *Refusal or an *Unreadable says what is wrong in words; any other error is the gateway's.
	Describe(ctx context.Context, c *perm.Checker, src pyjson.Object) ([]semanticmodels.Column, error)
}

// ModelFields are the `fields` of a dataset from a model: its columns in the answer's order, with the report's types and
// what the model says of each (its role, how a measure may be rolled up, an attribute beyond a many-to-many join, the format the model declares).
func ModelFields(cols []semanticmodels.Column) []any {
	out := make([]any, 0, len(cols))
	for _, c := range cols {
		model := pyjson.Object{{Key: "role", Value: c.Role}}
		if c.Role == "measure" {
			var reagg any
			if c.Reagg != "" {
				reagg = c.Reagg
			}
			model = append(model, pyjson.KV{Key: "reagg", Value: reagg})
		} else if c.Many {
			model = append(model, pyjson.KV{Key: "many", Value: true})
		}
		if c.ReportFormat != "" { // what the model declares for the column, when a report can write it: what a new tile or column is written in
			model = append(model, pyjson.KV{Key: "format", Value: c.ReportFormat})
		}
		out = append(out, pyjson.Object{{Key: "name", Value: c.Name}, {Key: "type", Value: semanticmodels.FieldType(c.Kind)},
			{Key: "model", Value: model}})
	}
	return out
}

// ModelQuestion is what the model has to know of a dataset's source: the names it asks and filters and sorts by.
func ModelQuestion(src pyjson.Object) semanticmodels.DatasetQuestion {
	texts := func(v any) []string {
		var out []string
		for _, x := range list(or(v, []any{})) {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	q := semanticmodels.DatasetQuestion{Attributes: texts(get(src, "attributes")), Measures: texts(get(src, "measures"))}
	for _, f := range list(or(get(src, "filters"), []any{})) {
		if s, ok := get(obj(f), "attribute").(string); ok {
			q.Filters = append(q.Filters, s)
		}
	}
	for _, s := range list(or(get(src, "sort"), []any{})) {
		if by, ok := get(obj(s), "by").(string); ok {
			q.Sort = append(q.Sort, by)
		}
	}
	return q
}

// withoutEmptyFilters drops the filters of a model dataset that have no value to filter by (an operator that needs one,
// and a value that is absent, null, empty or an empty list): what was left blank in the designer filters nothing. The
// source as it is when there is none.
func withoutEmptyFilters(src pyjson.Object) pyjson.Object {
	filters, ok := get(src, "filters").([]any)
	if !ok {
		return src
	}
	kept := make([]any, 0, len(filters))
	for _, f := range filters {
		fo := obj(f)
		if op := get(fo, "op"); op == "is_null" || op == "not_null" || !reportdef.ModelEmpty(get(fo, "value")) {
			kept = append(kept, f)
		}
	}
	if len(kept) == len(filters) {
		return src
	}
	if len(kept) == 0 {
		out := make(pyjson.Object, 0, len(src))
		for _, kv := range src {
			if kv.Key != "filters" {
				out = append(out, kv)
			}
		}
		return out
	}
	return append(pyjson.Object{}, src...).Set("filters", kept)
}

// CheckModels is the save's check of the datasets that read a semantic model, and the writing of their `fields`. The
// checks (the person's VIEW on the model, the model published, the names) are judged for a source that changed from the
// version being replaced, as a datasource's are: an old definition is not judged again at every save; its `fields` are
// written again from the model all the same, and are kept as they were when the model cannot say them now.
func CheckModels(ctx context.Context, models ModelReader, c *perm.Checker, def pyjson.Object, current any) error {
	datasets, _ := get(def, "datasets").([]any)
	var before map[string]pyjson.Object
	for i, d := range datasets {
		ds := obj(d)
		src := obj(get(ds, "source"))
		if get(src, "kind") != "semantic_model" {
			continue
		}
		if before == nil {
			before = map[string]pyjson.Object{}
			if cur, ok := current.(pyjson.Object); ok {
				for _, p := range list(or(get(cur, "datasets"), []any{})) {
					if o, ok := p.(pyjson.Object); ok {
						before[pystr.Str(get(o, "name"))] = o
					}
				}
			}
		}
		name := pystr.Str(get(ds, "name"))
		where := "datasets[" + itoa(i) + "].source"
		src = withoutEmptyFilters(src)
		ds = ds.Set("source", src)
		prev, had := before[name]
		changed := !had || !pystr.Eq(get(prev, "source"), src)
		var cols []semanticmodels.Column
		var err error
		if models == nil {
			err = &Refusal{Status: 422, Detail: "Semantic models are a work in progress, switched off on this installation"}
		} else {
			cols, err = models.Describe(ctx, c, src)
		}
		switch {
		case err == nil:
			ds = ds.Set("fields", ModelFields(cols))
		case changed:
			return problemOf(name, where, err)
		case had:
			if fields, ok := prev.Get("fields"); ok {
				ds = ds.Set("fields", fields)
			}
		}
		datasets[i] = ds
	}
	return nil
}

// ReadsAModel says whether a dataset of the definition asks a semantic model.
func ReadsAModel(def pyjson.Object) bool {
	datasets, _ := get(def, "datasets").([]any)
	for _, d := range datasets {
		if get(obj(get(obj(d), "source")), "kind") == "semantic_model" {
			return true
		}
	}
	return false
}

func itoa(i int) string { return strconv.Itoa(i) }

// ReadableModel is the model a dataset names, as the person reads it: VIEW on its folder, and published (a dataset reads
// the published version, never the draft). What is not there for them is said as a datasource that cannot be read is.
func ReadableModel(ctx context.Context, q perm.Querier, c *perm.Checker, id int64) (*semanticmodels.Model, error) {
	m, refused, err := semanticmodels.GetVisible(ctx, c, q, id)
	if err != nil {
		return nil, err
	}
	if refused != nil || m == nil {
		// in the trash, for a person who could see it: said in words (a tile says `model`), and not as a model that is not there
		if trashed, err := modelInTrash(ctx, q, c, id); err != nil {
			return nil, err
		} else if trashed {
			return nil, &Refusal{Status: 422, Model: true, Detail: ModelInTrash}
		}
		return nil, &Unreadable{Message: "a semantic model (" + strconv.FormatInt(id, 10) + ") that does not exist or that you cannot read"}
	}
	if m.PublishedVersion == nil {
		return nil, &Refusal{Status: 422, Detail: "the model is not published yet"}
	}
	return m, nil
}

// ModelInTrash is what a tile or a check says of a model whose deletion is waiting in the trash.
const ModelInTrash = "The model is in the trash: ask whoever edits it to restore it"

// modelInTrash says whether the model is in the trash and the person could see it in its folder: one they could not see is as
// if it was not there, in the trash or out of it.
func modelInTrash(ctx context.Context, q perm.Querier, c *perm.Checker, id int64) (bool, error) {
	var folder *int64
	err := q.QueryRow(ctx, `SELECT project_id FROM trash_items WHERE kind = 'semantic_model' AND object_id = $1`, id).Scan(&folder)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if admin, err := c.IsAdmin(ctx); err != nil || admin {
		return admin, err
	}
	if folder == nil {
		return false, nil
	}
	return c.Has(ctx, *folder, perm.View)
}

// ModelPreparer is what reading a dataset that asks a model needs of the gateway's models: the preparation of the ask for
// the person whose rights `c` holds (docs/specs/semantic-model-consumers.md, «Reading a model dataset»).
type ModelPreparer interface {
	// PrepareDataset prepares the published version of `m` for the person of `c`, who is the asker of its row rules: it
	// checks the model is still readable with its publisher's authority and chooses the engine, and answers what the engine
	// reads (`{"semantic": …}`, the body of its question). `noRules`, when not nil, says why a model with row rules is not
	// to be read here. A *Refusal with Model says what is wrong with the model in words; any other error is the gateway's.
	ModelRows
	PrepareDataset(ctx context.Context, c *perm.Checker, m *semanticmodels.Model, dataset, of string, q semanticmodels.Question,
		noRules RowRulesGate) (*ModelRead, error)
}

// RowRulesGate is asked, for a model with row rules, with the preparation the read will be made with (its version, its
// content, the permissions it reads): the sentence that says why it may not be read here, "" when it may. An error is the
// gateway's own. What it decides is therefore about exactly what is read, never about a copy prepared earlier.
type RowRulesGate func(ctx context.Context, m *semanticmodels.Model, p *semanticmodels.Prepared) (string, error)

// Refuse is the gate of a place that never reads such a model: the sentence, for the model's name.
func Refuse(said func(model string) string) RowRulesGate {
	return func(_ context.Context, m *semanticmodels.Model, _ *semanticmodels.Prepared) (string, error) {
		return said(m.Name), nil
	}
}

// ModelRows is what a prepared question answers, for the checks the plan of a dashboard makes of the values a click chose
// (`payload`: what PrepareDataset made, its question changed). An error is the model not answering: nothing is concluded.
type ModelRows interface {
	Rows(ctx context.Context, payload pyjson.Object, restricted bool) ([]map[string]any, error)
}

// ModelRead is a prepared dataset: what the engine reads, whether the reader may not read every table the model reads
// (the engine then says nothing of its own errors), and the datasources the question reads.
type ModelRead struct {
	Payload    pyjson.Object
	Restricted bool
	Sources    []int64
	// Name and Version are the model and the version the dataset reads, for the sentence of a model that changed under it
	Name    string
	Version *int64
}

// modelValues are the texts a filter's value holds, to find the placeholders in: the value itself or the items of a list.
func modelValues(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// modelFilterValue is a filter's value with the parameters and the placeholders in place. A parameter with no value (or an
// empty list) says `drop`: the filter is not made; a parameter with several values gives a list.
func modelFilterValue(v any, between bool, params map[string]bool, values pyjson.Object, placeholders map[string]string) (out any, drop bool) {
	one := func(s string) (any, bool) {
		if m := paramRef.FindStringSubmatch(pystr.Strip(s)); m != nil && params[m[1]] {
			given := get(values, m[1])
			if l, isList := given.([]any); given == nil || (isList && len(l) == 0) {
				return nil, true
			}
			return reportparams.ToJSON(given), false
		}
		if b, ok := reportparams.PlaceholderOf(s); ok {
			return placeholders[b], false
		}
		return s, false
	}
	switch x := v.(type) {
	case string:
		return one(x)
	case []any:
		items := make([]any, 0, len(x))
		for _, e := range x {
			s, isText := e.(string)
			if !isText {
				items = append(items, e)
				continue
			}
			got, gone := one(s)
			if gone {
				if between {
					return nil, true // a bound with no value: nothing to be between
				}
				continue // the item of a list with no value is left out; the filter goes only when none is left
			}
			if l, isList := got.([]any); isList {
				items = append(items, l...)
			} else {
				items = append(items, got)
			}
		}
		if len(items) == 0 {
			return nil, true
		}
		return items, false
	}
	return v, false
}

// modelFilters are the filters of a model dataset as the question takes them: the ones whose parameter has no value gone,
// `=` and `!=` over several values turned into `in` and `not_in`, `in` and `not_in` over one value made a list.
func modelFilters(src pyjson.Object, params map[string]bool, values pyjson.Object, placeholders map[string]string) ([]json.RawMessage, error) {
	var out []json.RawMessage
	for _, fv := range list(or(get(src, "filters"), []any{})) {
		f := obj(fv)
		op := pystr.Str(get(f, "op"))
		filter := pyjson.Object{{Key: "attribute", Value: get(f, "attribute")}, {Key: "op", Value: op}}
		if op != "is_null" && op != "not_null" {
			value, drop := modelFilterValue(get(f, "value"), op == "between", params, values, placeholders)
			if drop || reportdef.ModelEmpty(value) {
				continue
			}
			l, isList := value.([]any)
			switch {
			case isList && len(l) > 1 && op == "=":
				op = "in"
			case isList && len(l) > 1 && op == "!=":
				op = "not_in"
			case isList && len(l) == 1 && (op == "=" || op == "!="):
				value = l[0]
			case !isList && (op == "in" || op == "not_in"):
				value = []any{value}
			}
			filter = pyjson.Object{{Key: "attribute", Value: get(f, "attribute")}, {Key: "op", Value: op}, {Key: "value", Value: value}}
		}
		text, err := pyjson.Dumps(filter, pyjson.Options{Compact: true})
		if err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(text))
	}
	return out, nil
}

// finishModel is a dataset that asks a model, as the engine reads it: `{"semantic": the ask}`, prepared for the person
// this resolver reads for, with the parameters' values in the filters. Nothing of who asks goes anywhere else.
func (rs *Resolver) finishModel(ctx context.Context, p *Plan, values pyjson.Object, placeholders map[string]string,
	paramNames map[string]bool) (pyjson.Object, error) {
	filters, err := modelFilters(p.Source, paramNames, values, placeholders)
	if err != nil {
		return nil, err
	}
	// what clicks on other tiles chose (`click`, made by the dashboard's plan): values the reader gave, never read as a
	// parameter or a placeholder, so they are written here and not in the source's filters
	for _, f := range list(or(get(p.Source, "click"), []any{})) {
		text, err := pyjson.Dumps(f, pyjson.Options{Compact: true})
		if err != nil {
			return nil, err
		}
		filters = append(filters, json.RawMessage(text))
	}
	q := semanticmodels.Question{Measures: texts2(get(p.Source, "measures")), Attributes: texts2(get(p.Source, "attributes")), Filters: filters}
	for _, s := range list(or(get(p.Source, "sort"), []any{})) {
		text, err := pyjson.Dumps(s, pyjson.Options{Compact: true})
		if err != nil {
			return nil, err
		}
		q.Sort = append(q.Sort, json.RawMessage(text))
	}
	of := "" // the dataset a click made this one of; none for a dataset of the definition
	if v := get(p.Source, "click_of"); v != nil {
		of = pystr.Str(v)
	}
	read, err := rs.Models.PrepareDataset(ctx, rs.C, p.Model, p.Name, of, q, rs.NoRowRules)
	if err != nil {
		return nil, err
	}
	if rs.Read != nil {
		for _, id := range read.Sources {
			rs.Read[id] = true
		}
	}
	out := pyjson.Object{{Key: "semantic", Value: read.Payload}}
	if read.Name != "" {
		ref := pyjson.Object{{Key: "name", Value: read.Name}}
		if read.Version != nil {
			ref = append(ref, pyjson.KV{Key: "version", Value: *read.Version})
		}
		out = append(out, pyjson.KV{Key: "model_ref", Value: ref})
	}
	if read.Restricted {
		// the reader does not read every table of the model: the engine's own errors are not told to them
		out = append(out, pyjson.KV{Key: "restricted", Value: true})
	}
	return out, nil
}

func texts2(v any) []string {
	var out []string
	for _, x := range list(or(v, []any{})) {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// RuleRead is a dataset that reads a model with row rules.
type RuleRead struct {
	Dataset, Model string
	ModelID        int64
}

// RuleReads are the datasets of a definition that read a model whose published version has row rules, as the person
// (`c`) sees the models: what a send or a link cannot carry, because the rows depend on who looks. A model the person
// does not see, or that is not published, is not here (its dataset says so when it is read).
func RuleReads(ctx context.Context, q perm.Querier, c *perm.Checker, def pyjson.Object) ([]RuleRead, error) {
	var out []RuleRead
	for _, d := range list(or(get(def, "datasets"), []any{})) {
		ds := obj(d)
		src := obj(get(ds, "source"))
		if get(src, "kind") != "semantic_model" {
			continue
		}
		m, err := ReadableModel(ctx, q, c, asID(get(src, "model_id")))
		if err != nil {
			var u *Unreadable
			var r *Refusal
			if errors.As(err, &u) || errors.As(err, &r) {
				continue
			}
			return nil, err
		}
		v, err := semanticmodels.GetVersion(ctx, q, m.ID, *m.PublishedVersion)
		if err != nil {
			return nil, err
		}
		if v == nil {
			continue
		}
		if parsed, problems := semanticmodels.Check([]byte(v.Content), true); len(problems) == 0 && len(parsed.RowRules) > 0 {
			out = append(out, RuleRead{Dataset: pystr.Str(get(ds, "name")), Model: m.Name, ModelID: m.ID})
		}
	}
	return out, nil
}

// ProtectedRead is a dataset that reads the table of a model with row rules directly.
type ProtectedRead struct{ Dataset, Datasource, Model string }

// ProtectedReads is the first dataset of a document that reads, as a datasource or through a view of it, the table of a model with
// row rules (nil: none): for the places that never send or show it. A dataset that reads it through SQL is refused when it is
// read, where the catalog hides it.
func ProtectedReads(ctx context.Context, q perm.Querier, def pyjson.Object) (*ProtectedRead, error) {
	for _, d := range list(or(get(def, "datasets"), []any{})) {
		ds, ok := d.(pyjson.Object)
		if !ok {
			continue
		}
		src := obj(or(get(ds, "source"), pyjson.Object{}))
		var id int64
		switch get(src, "kind") {
		case "datasource":
			id = asID(get(src, "datasource_id"))
		case "view":
			var dsID int64
			if err := q.QueryRow(ctx, `SELECT datasource_id FROM saved_views WHERE id = $1`, asID(get(src, "view_id"))).Scan(&dsID); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				return nil, err
			}
			id = dsID
		default:
			continue
		}
		held, err := protected.Ids(ctx, q, []int64{id})
		if err != nil {
			return nil, err
		}
		if m, ok := held[id]; ok {
			return &ProtectedRead{Dataset: pystr.Str(get(ds, "name")), Datasource: m.DSName, Model: m.Name}, nil
		}
	}
	return nil, nil
}

// SendWithRules and LinkWithRules say why a model with row rules is not read in a send or through a link.
func SendWithRules(model string) string {
	return fmt.Sprintf("The model «%s» has row rules and this send was not checked against the people it goes to", model)
}

// AppWithRules is said where a notebook app, which runs as its author for whoever opens it, reads such a model.
func AppWithRules(string) string {
	return "The rows of this model depend on who looks: a notebook app runs as its author and cannot read it"
}

func LinkWithRules(string) string {
	return "The rows of this model depend on who looks: it cannot be shown through a link"
}
