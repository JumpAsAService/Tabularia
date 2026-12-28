package semanticmodels

// The preparation of an ask (docs/specs/semantic-model-consumers.md, «Gateway (Go): one preparation for the route and the
// consumers»): from a model and a question to what the engine is sent, with the tables resolved by the authority the spec says,
// the wide table and the aggregates chosen, and the asker built by whoever calls. The question route calls it; the
// dashboards and the reports will call it too. It reads no formula and runs nothing: the engine does.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
)

// What a person reads when the model cannot be asked with its publisher's authority. None of it
// names a datasource: whoever asks may not be allowed to read the one that is missing.
const (
	MsgRepublish     = "The model can no longer read all its tables with the rights of whoever published it: it must be published again by someone who can read them"
	MsgPublisherGone = "The person who published the model is no longer there to read its tables: it must be published again by someone who can read them"
	MsgNoDataYet     = "The model cannot be asked yet: a table it reads has no data yet"
	MsgPublishedGone = "The published model cannot be read any more: publish it again"
)

// Refusal is an answer a question comes to: a status and what to say.
type Refusal struct {
	Status int
	Detail string
}

func (e *Refusal) Error() string { return fmt.Sprintf("%d %s", e.Status, e.Detail) }

// Invalid is the draft's problems, element by element: the draft is asked with its author's own authority and is
// refused with what is wrong with it (a published version that cannot be read any more is a Refusal instead).
type Invalid struct {
	Text     string
	Problems []Problem
}

func (e *Invalid) Error() string { return e.Text }

// Question is what is asked of a model (the shape of the route's body, without who asks or how).
type Question struct {
	Measures   []string
	Attributes []string
	Columns    []string
	Filters    []json.RawMessage
	Sort       []json.RawMessage
	Limit      *int64
}

// Env is what the preparation needs from the gateway.
type Env struct {
	// Q reads the model's versions, the datasources and the runs.
	Q perm.Querier
	// Reader is the person the rows are for: whether they may read every table the model reads is `Restricted`.
	Reader *perm.Checker
	// Publisher is whose authority a published version is read with (the checker of whoever published it, or why
	// not, said without a table).
	Publisher func(ctx context.Context, m *Model) (*perm.Checker, string, error)
	// Engine is the engine the model is asked on, chosen as the gateway chooses it.
	Engine func(ctx context.Context, def *Definition) (string, error)
}

// Ask is one question to prepare.
type Ask struct {
	// Draft asks the draft, read with Authority (the asker's own); otherwise the published version, with its publisher's.
	Draft     bool
	Authority *perm.Checker
	Question  Question
	// Slot is the preview worker's place of this question (a newer one on it stops the older); Explain asks for the chain.
	Slot    string
	Explain bool
	// Tables asks the model's own tables even when a run wrote its wide table: what is asked of the tables' schemas
	// (the engine's describe) and not of the rows needs them.
	Tables bool
	// Asker builds who asks, for the row rules, once the tables are resolved and it is known whether the reader may
	// read them all (`p.Restricted`, `p.Sources`, `p.Definition`). What it returns as an error is returned as it is.
	Asker func(p *Prepared) (map[string]any, error)
}

// Prepared is what an ask comes to. When PrepareAsk fails it holds what was known until then (the version, the
// sources, `Restricted`), for the record of a question that did not get its answer.
type Prepared struct {
	// Payload is the body of the engine's /semantic/query.
	Payload map[string]any
	// Version is the version asked, nil for the draft.
	Version *int64
	// Definition is the model as it was read; Content its JSON.
	Definition *Definition
	Content    string
	// Sources are the datasources the question reads, each once.
	Sources []Source
	// Restricted: a published version asked by someone who does not read every table it reads.
	Restricted bool
	// Permissions are the permissions datasources of the row rules, as the engine is sent them (set before the asker is built).
	Permissions []any
	// Engine is the one the question is asked on.
	Engine string
}

// Tables is the `tables` and the `permissions` of an engine request: only what the gateway resolved can be read.
func Tables(res *Resolved) (map[string]any, []any) {
	// the catalog's columns ([{name, dtype}], the engine's own) spare the engine a read of each table's schema
	source := func(s Source, schema bool) map[string]any {
		t := map[string]any{"source": map[string]any{"bucket": s.Bucket, "key": s.Key}}
		if cols, ok := SchemaOf(s); ok && schema {
			t["columns"] = cols
		}
		return t
	}
	tables := map[string]any{}
	for alias, s := range res.Tables {
		tables[alias] = source(s, true)
	}
	perms := make([]any, 0, len(res.Permissions))
	for _, s := range res.Permissions {
		perms = append(perms, source(s, false))
	}
	return tables, perms
}

func names(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func raws(v []json.RawMessage) []json.RawMessage {
	if v == nil {
		return []json.RawMessage{}
	}
	return v
}

// readsAll says whether the reader may read, themselves, every table of the model and the wide table when the question is
// asked over it. The model's tables count even then: the wide table holds their rows, and the row rules are what keeps some of
// them from the reader. A table of the model that another model protects is read only with that model's star; the wide table's own
// protection is not asked, as whoever reads the tables it was made from has its rows already.
func readsAll(ctx context.Context, c *perm.Checker, q perm.Querier, tables, asked []Source) (bool, error) {
	ids := make([]int64, 0, len(tables))
	for _, src := range tables {
		ids = append(ids, src.ID)
	}
	hidden, err := protected.Hidden(ctx, q, c.User(), ids)
	if err != nil {
		return false, err
	}
	for _, src := range tables {
		if hidden[src.ID] {
			return false, nil
		}
	}
	may := map[int64]bool{}
	for _, src := range slices.Concat(tables, asked) {
		ok, known := may[src.ProjectID]
		if !known {
			var err error
			if ok, err = c.Has(ctx, src.ProjectID, perm.View); err != nil {
				return false, err
			}
			may[src.ProjectID] = ok
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// PrepareAsk is the preparation (the spec calls it Prepare; that name is the save's, above): the content (the draft, or the published version read with its publisher's authority,
// checked again at every question), the tables resolved, the wide table and the aggregates of a materialized model
// when the question may use them, the asker, the engine. A materialized model's published version is asked over the
// table its run wrote (the engine's `flat`) when the datasource is, as it stands, what a run wrote from this very
// version (spec «Materializing (piece 6)»); any other case (published again since, the datasource gone or unreadable,
// the draft) is asked over the model's own tables; so is a question that uses an attribute beyond a many-to-many join,
// the wide table having one row for each fact row and none of them.
func PrepareAsk(ctx context.Context, env Env, m *Model, ask Ask) (*Prepared, error) {
	out := &Prepared{}
	content, authority := m.Draft, ask.Authority
	if !ask.Draft {
		out.Version = m.PublishedVersion
		v, err := GetVersion(ctx, env.Q, m.ID, *m.PublishedVersion)
		if err != nil || v == nil {
			return out, fmt.Errorf("the published version of model %d (%d): %v", m.ID, *m.PublishedVersion, err)
		}
		content = v.Content
		var why string
		if authority, why, err = env.Publisher(ctx, m); err != nil {
			return out, err
		} else if authority == nil {
			return out, &Refusal{http.StatusUnprocessableEntity, why}
		}
	}
	out.Content = content
	def, problems := Check([]byte(content), true)
	if len(problems) > 0 {
		if ask.Draft {
			return out, &Invalid{"The model has errors and cannot be asked", problems}
		}
		return out, &Refusal{http.StatusUnprocessableEntity, MsgPublishedGone}
	}
	out.Definition = def
	res, gaps, err := Resolve(ctx, authority, env.Q, def)
	if err != nil {
		return out, err
	}
	if len(gaps) > 0 {
		if ask.Draft {
			return out, &GapsError{gaps}
		}
		why := MsgRepublish
		for _, g := range gaps {
			if g.NoData {
				why = MsgNoDataYet
			}
		}
		return out, &Refusal{http.StatusUnprocessableEntity, why}
	}
	q := ask.Question
	modelTables := res.Sources
	var flat *Flat
	if !ask.Draft && !ask.Tables && def.Mode == ModeMaterialized && !def.NeedsTables(q.Attributes, q.Columns, q.Filters) {
		if flat, err = FlatFor(ctx, authority, env.Q, m, *m.PublishedVersion); err != nil {
			return out, err
		}
	}
	if flat != nil {
		over := &Resolved{Tables: map[string]Source{}, Permissions: res.Permissions, Sources: []Source{flat.Source}}
		seen := map[int64]bool{flat.Source.ID: true}
		for _, src := range res.Permissions {
			if src.ID != 0 && !seen[src.ID] {
				seen[src.ID] = true
				over.Sources = append(over.Sources, src)
			}
		}
		res = over
	}
	out.Sources = res.Sources
	if !ask.Draft {
		all, err := readsAll(ctx, env.Reader, env.Q, modelTables, res.Sources)
		if err != nil {
			return out, err
		}
		out.Restricted = !all
	}
	tables, perms := Tables(res)
	out.Permissions = perms
	asker, err := ask.Asker(out)
	if err != nil {
		return out, err
	}
	if out.Engine, err = env.Engine(ctx, def); err != nil {
		return out, err
	}
	question := map[string]any{"measures": names(q.Measures), "attributes": names(q.Attributes),
		"columns": names(q.Columns), "filters": raws(q.Filters), "sort": raws(q.Sort)}
	if q.Limit != nil {
		question["limit"] = *q.Limit
	}
	req := map[string]any{"model": json.RawMessage(content), "tables": tables, "permissions": perms, "question": question,
		"asker": asker, "engine": out.Engine, "explain": ask.Explain}
	if ask.Slot != "" {
		// a dataset's question has no slot of its own (nothing a newer one stops), and the engine refuses an empty one
		req["slot"] = ask.Slot
	}
	if flat != nil {
		wide := map[string]any{"bucket": flat.Source.Bucket, "key": flat.Source.Key, "columns": flat.Columns}
		if len(flat.Layout) > 0 && string(flat.Layout) != "null" {
			wide["layout"] = flat.Layout // the one the run used: the copy the engine finds is the one the run built
		}
		if flat.Rows != nil {
			wide["rows"] = *flat.Rows
		}
		req["flat"] = wide
		// the aggregates the same run wrote: the engine picks the one that costs least of those that cover the question, or none
		if len(flat.Aggregates) > 0 {
			offered := make([]map[string]any, 0, len(flat.Aggregates))
			for _, a := range flat.Aggregates {
				o := map[string]any{"name": a.Name, "bucket": flat.Source.Bucket, "key": a.Key, "parts": a.Parts}
				if a.Rows != nil {
					o["rows"] = *a.Rows
				}
				if a.Auto {
					o["grain"] = a.Grain // the version does not have it: the engine is told what it is
				}
				offered = append(offered, o)
			}
			req["aggregates"] = offered
		}
	}
	out.Payload = req
	return out, nil
}

// GapsError is what the draft reads that its asker cannot have: datasources they may not read or that have no data yet.
type GapsError struct{ Gaps []Gap }

func (e *GapsError) Error() string { return "The model reads a datasource you cannot have" }
