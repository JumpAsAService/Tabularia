package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// The preparation of an ask (docs/specs/semantic-model-consumers.md, piece 1): semanticmodels.PrepareAsk gives, for a question,
// exactly the payload the question route sends the engine, for the published version, the draft and the materialized table.

// prepare is what the preparation makes of the question of `body`, for `u`, as the route builds it.
func (w *semanticWorld) prepare(u *auth.User, id int64, draft bool, in semanticAskIn) (map[string]any, *semanticmodels.Prepared) {
	w.t.Helper()
	c := perm.For(w.d.DB, u)
	m, refusal, err := semanticmodels.GetVisible(w.ctx, c, w.d.DB, id)
	if err != nil || refusal != nil || m == nil {
		w.t.Fatalf("the model: %v %v", refusal, err)
	}
	env := semanticmodels.Env{Q: w.d.DB, Reader: c,
		Publisher: func(ctx context.Context, m *semanticmodels.Model) (*perm.Checker, string, error) {
			return semanticPublisher(ctx, w.d, m)
		},
		Engine: func(ctx context.Context, def *semanticmodels.Definition) (string, error) {
			return w.d.semanticEngineName(ctx, c, def)
		}}
	p, err := semanticmodels.PrepareAsk(w.ctx, env, m, semanticmodels.Ask{Draft: draft, Authority: c,
		Question: semanticmodels.Question{Measures: in.Measures, Attributes: in.Attributes, Columns: in.Columns,
			Filters: in.Filters, Sort: in.Sort, Limit: in.Limit},
		Slot: smAskSlot(u.ID, id, draft), Explain: in.Explain,
		Asker: func(*semanticmodels.Prepared) (map[string]any, error) { return semanticAsker(w.ctx, w.d, u) }})
	if err != nil {
		w.t.Fatalf("PrepareAsk: %v", err)
	}
	raw, err := json.Marshal(p.Payload)
	if err != nil {
		w.t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		w.t.Fatal(err)
	}
	return got, p
}

func TestPrepareAskGivesThePayloadTheRouteSendsForThePublishedTheDraftAndTheMaterializedTable(t *testing.T) {
	w := newSemanticWorld(t)
	limit := int64(25)
	question := semanticAskIn{Measures: []string{"Ricavi"}, Attributes: []string{"Cliente"},
		Filters: []json.RawMessage{json.RawMessage(`{"attribute":"Cliente","op":"in","value":["Alice","Bob"]}`)},
		Sort:    []json.RawMessage{json.RawMessage(`{"by":"Ricavi","direction":"desc"}`)}, Limit: &limit}

	live := w.create(w.editor, w.folder, "Live", w.model(nil))
	w.publish(w.editor, live.ID)
	wide := w.create(w.editor, w.folder, "Wide", w.materialized(w.folder, nil))
	w.publish(w.editor, wide.ID)
	run, code, body := w.run(w.editor, wide.ID)
	if code != http.StatusAccepted {
		t.Fatalf("%d %s", code, body)
	}
	w.finish(w.editor, run.RunID)

	cases := []struct {
		name  string
		model int64
		draft bool
		in    semanticAskIn
		flat  bool
	}{
		{"published", live.ID, false, question, false},
		{"published, a plain question", live.ID, false, semanticAskIn{Measures: []string{"Ricavi"}}, false},
		{"draft", live.ID, true, question, false},
		{"explain", live.ID, false, semanticAskIn{Measures: []string{"Ricavi"}, Explain: true}, false},
		{"materialized", wide.ID, false, semanticAskIn{Measures: []string{"Ricavi"}}, true},
		{"materialized, the draft is live", wide.ID, true, semanticAskIn{Measures: []string{"Ricavi"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asked := map[string]any{"measures": tc.in.Measures, "attributes": tc.in.Attributes, "explain": tc.in.Explain}
			if tc.in.Filters != nil {
				asked["filters"] = tc.in.Filters
				asked["sort"] = tc.in.Sort
				asked["limit"] = *tc.in.Limit
			}
			if tc.draft {
				asked["version"] = "draft"
			}
			if rec, _ := w.ask(w.editor, tc.model, asked); rec.Code != http.StatusOK {
				t.Fatalf("the route: %d %s", rec.Code, rec.Body)
			}
			sent := w.eng.last(t, "/semantic/query").Body
			got, p := w.prepare(w.editor, tc.model, tc.draft, tc.in)
			if !reflect.DeepEqual(got, sent) {
				t.Errorf("PrepareAsk gives\n%v\nthe route sent\n%v", got, sent)
			}
			if (got["flat"] != nil) != tc.flat {
				t.Errorf("the wide table in the payload: %v, want %v", got["flat"] != nil, tc.flat)
			}
			if tc.draft == (p.Version != nil) {
				t.Errorf("the version asked: %v (draft %v)", p.Version, tc.draft)
			}
			if p.Engine == "" || p.Definition == nil || len(p.Sources) == 0 || p.Restricted {
				t.Errorf("what was read: %+v", p)
			}
			if fmt.Sprint(got["engine"]) != p.Engine {
				t.Errorf("the engine: %v and %v", got["engine"], p.Engine)
			}
		})
	}
}

func TestPrepareAskStopsWithTheWordsOfTheRouteAndSaysWhatItKnew(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.create(w.editor, w.folder, "Live", w.model(nil))
	w.publish(w.editor, m.ID)
	// the published model, asked by a reader who reads none of its tables, is restricted
	hidden := w.folderOf("Hidden", w.editor)
	only, _ := w.ds("only", hidden)
	h := w.create(w.editor, w.folder, "Hidden", w.model(map[string]any{
		"facts":  map[string]any{"alias": "sales", "datasource_id": only},
		"tables": []any{}, "attributes": []any{}, "hierarchies": []any{}}))
	w.publish(w.editor, h.ID)
	_, p := w.prepare(w.viewer, h.ID, false, semanticAskIn{Measures: []string{"Ricavi"}})
	if !p.Restricted || p.Version == nil || len(p.Sources) != 1 {
		t.Errorf("a reader of the model who reads none of its tables: %+v", p)
	}

	// the draft with a problem is the model's problems, not a refusal
	c := perm.For(w.d.DB, w.editor)
	if _, err := w.db.Exec(w.ctx, `UPDATE semantic_models SET draft = '{}' WHERE id = $1`, m.ID); err != nil {
		t.Fatal(err)
	}
	mm, _, err := semanticmodels.GetVisible(w.ctx, c, w.d.DB, m.ID)
	if err != nil || mm == nil {
		t.Fatal(err)
	}
	_, err = semanticmodels.PrepareAsk(w.ctx, semanticmodels.Env{Q: w.d.DB, Reader: c}, mm, semanticmodels.Ask{Draft: true, Authority: c,
		Asker: func(*semanticmodels.Prepared) (map[string]any, error) { return nil, nil }})
	if invalid, ok := err.(*semanticmodels.Invalid); !ok || len(invalid.Problems) == 0 {
		t.Errorf("a draft with problems: %T %v", err, err)
	}
}
