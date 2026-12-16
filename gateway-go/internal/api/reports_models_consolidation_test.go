package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
)

// The corrections of the consolidation of the consumers of a semantic model, on the gateway's side.

func TestAModelInTheTrashIsSaidSoAndNotAsAModelThatIsNotThere(t *testing.T) {
	trashOnAndOff(t, func(tw *trashWorld) {
		w := semanticWorldOf(tw)
		m := w.published("Sales")
		def := defOf(t, nil, modelDataset("d", m.ID, map[string]any{}))
		if rec := w.call(w.editor, http.MethodDelete, w.path(m.ID, ""), nil); rec.Code != http.StatusNoContent {
			t.Fatalf("delete: %d %s", rec.Code, rec.Body)
		}
		_, err := w.resolverFor(w.editor).ResolveDatasets(w.ctx, def, pyjson.Object{}, nil, nil)
		var refusal *reports.Refusal
		var unreadable *reports.Unreadable
		switch {
		case tw.on():
			if !errors.As(err, &refusal) || !refusal.Model || !strings.Contains(reports.Text(refusal), "the model is in the trash") {
				t.Fatalf("in the trash: %v", err)
			}
		default:
			if !errors.As(err, &unreadable) {
				t.Fatalf("gone for good: %v", err)
			}
		}
	})
}

func TestTheCheckOfAClickIsKeptForAFewSecondsByWhatWasAskedAndNoLonger(t *testing.T) {
	c := &modelRowsCache{rows: map[[32]byte]keptRows{}}
	a, b := [32]byte{1}, [32]byte{2}
	c.put(a, []map[string]any{{"Regione": "Italia"}})
	if rows, ok := c.get(a); !ok || len(rows) != 1 {
		t.Fatalf("kept: %v %v", rows, ok)
	}
	if _, ok := c.get(b); ok {
		t.Fatal("another question was answered from it")
	}
	c.rows[a] = keptRows{rows: c.rows[a].rows, at: c.rows[a].at.Add(-2 * modelRowsKeptFor)}
	if _, ok := c.get(a); ok {
		t.Fatal("an answer past its time was served")
	}
	for i := 0; i < modelRowsKeptMax+5; i++ {
		c.put([32]byte{byte(i), byte(i >> 8), 9}, nil)
	}
	if len(c.rows) > modelRowsKeptMax {
		t.Fatalf("%d answers kept", len(c.rows))
	}
}
