package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
)

// The designer's dialog for a dataset from a model (docs/specs/semantic-model-consumers.md, «The designers»): the fields route
// answers the columns the model describes, with the role and the roll-up of each, counts the rows and shows the first of them.

type fieldsAnswer struct {
	Fields []struct {
		Name  string         `json:"name"`
		Type  string         `json:"type"`
		Model map[string]any `json:"model"`
	} `json:"fields"`
	Rows         *int64           `json:"rows"`
	Over         *bool            `json:"over"`
	MaxRows      *int64           `json:"max_rows"`
	Preview      []map[string]any `json:"preview"`
	PreviewError string           `json:"preview_error"`
}

func (w *semanticWorld) fieldsOf(u *auth.User, kind string, id int64, definition map[string]any, dataset string) (*fieldsAnswer, int, string) {
	w.t.Helper()
	rec := w.call(u, http.MethodPost, fmt.Sprintf("/%s/%d/fields", kind, id), map[string]any{"dataset": dataset, "definition": definition})
	var out fieldsAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return &out, rec.Code, rec.Body.String()
}

func TestTheFieldsOfAModelDatasetAreTheModelsColumnsWithTheRowsCountedAndShown(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/reports/count" {
			return 200, `{"rows": 2, "over": false, "max_rows": 1000, "preview": [{"Cliente": "Alice", "Ricavi": 10.5}, {"Cliente": "Bob", "Ricavi": 4}]}`
		}
		return w.eng.defaults(a)
	})
	for _, kind := range []string{"reports", "dashboards"} {
		t.Run(kind, func(t *testing.T) {
			id, content, _ := w.object(w.editor, kind, w.folder, "Fields "+kind)
			content["datasets"] = []any{modelDataset("revenue", m.ID, nil)}
			got, code, body := w.fieldsOf(w.editor, kind, id, content, "revenue")
			if code != http.StatusOK {
				t.Fatalf("%d %s", code, body)
			}
			if len(got.Fields) != 2 || got.Fields[0].Name != "Cliente" || got.Fields[0].Model["role"] != "attribute" ||
				got.Fields[1].Name != "Ricavi" || got.Fields[1].Type != "float" || got.Fields[1].Model["role"] != "measure" || got.Fields[1].Model["reagg"] != "sum" {
				t.Errorf("the columns: %s", body)
			}
			if got.Rows == nil || *got.Rows != 2 || got.Over == nil || *got.Over || len(got.Preview) != 2 || got.Preview[1]["Cliente"] != "Bob" {
				t.Errorf("the rows counted and shown: %s", body)
			}
			// the question was asked as a dataset is read, and the engine was given time for it
			asked := w.eng.last(t, "/reports/count").Body
			if _, ok := asked["dataset"].(map[string]any)["semantic"]; !ok || asked["seconds"].(float64) < 60 {
				t.Errorf("the count: %v", asked)
			}
		})
	}
}

func TestAModelDatasetWhoseQuestionCannotBeAskedStillGivesItsColumnsAndSaysWhy(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path == "/reports/count" {
			return 422, `{"detail": "The model took too long: ask at a coarser grain or filter more"}`
		}
		return w.eng.defaults(a)
	})
	id, content, _ := w.object(w.editor, "reports", w.folder, "Slow")
	content["datasets"] = []any{modelDataset("revenue", m.ID, nil)}
	got, code, body := w.fieldsOf(w.editor, "reports", id, content, "revenue")
	if code != http.StatusOK || len(got.Fields) != 2 || got.Rows != nil || got.PreviewError != "The model took too long: ask at a coarser grain or filter more" {
		t.Fatalf("%d %s", code, body)
	}
}

func TestAModelDatasetAskedForItsFieldsOnlyIsNotAsked(t *testing.T) {
	w := newSemanticWorld(t)
	m := w.published("Sales")
	id, content, _ := w.object(w.editor, "dashboards", w.folder, "Dropped")
	content["datasets"] = []any{modelDataset("revenue", m.ID, nil)}
	before := len(w.eng.calls("/reports/count"))
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/dashboards/%d/fields", id), map[string]any{"dataset": "revenue", "definition": content, "count": false})
	var got fieldsAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil || len(got.Fields) != 2 || got.Fields[1].Model["reagg"] != "sum" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got.Rows != nil || got.Preview != nil || len(w.eng.calls("/reports/count")) != before {
		t.Errorf("the model was asked: %s, %d count calls", rec.Body, len(w.eng.calls("/reports/count"))-before)
	}
}

func TestAPersonWithoutViewOnTheModelHasNoFieldsOfItsDataset(t *testing.T) {
	w := newSemanticWorld(t)
	secret := w.folderOf("Secret")
	hidden := w.create(w.admin, secret, "Hidden model", w.model(nil))
	w.publish(w.admin, hidden.ID)
	id, content, _ := w.object(w.editor, "reports", w.folder, "Peeking")
	content["datasets"] = []any{modelDataset("revenue", hidden.ID, nil)}
	if _, code, body := w.fieldsOf(w.editor, "reports", id, content, "revenue"); code < 400 || code >= 500 {
		t.Fatalf("a model nobody lets this person see answered %d %s", code, body)
	}
}
