package reports

// The datasets that read a semantic model (docs/specs/semantic-model-consumers.md, «The dataset from a model»): at every
// save the gateway checks the source for the person who saves and writes the dataset's `fields` from what the model's
// published version would answer; the client's copy of them is never trusted.

import (
	"context"
	"strconv"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pystr"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reportdef"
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
// what the model says of each (its role, how a measure may be rolled up, an attribute beyond a many-to-many join).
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
			err = &Refusal{Status: 422, Detail: "this installation cannot read a semantic model here"}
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

func itoa(i int) string { return strconv.Itoa(i) }

// ReadableModel is the model a dataset names, as the person reads it: VIEW on its folder, and published (a dataset reads
// the published version, never the draft). What is not there for them is said as a datasource that cannot be read is.
func ReadableModel(ctx context.Context, q perm.Querier, c *perm.Checker, id int64) (*semanticmodels.Model, error) {
	m, refused, err := semanticmodels.GetVisible(ctx, c, q, id)
	if err != nil {
		return nil, err
	}
	if refused != nil || m == nil {
		return nil, &Unreadable{Message: "a semantic model (" + strconv.FormatInt(id, 10) + ") that does not exist or that you cannot read"}
	}
	if m.PublishedVersion == nil {
		return nil, &Refusal{Status: 422, Detail: "the model is not published yet"}
	}
	return m, nil
}
