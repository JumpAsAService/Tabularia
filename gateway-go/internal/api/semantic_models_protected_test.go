package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dashboards"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/sqlscripts"
)

// The table a materialized model with row rules wrote is protected: read directly only by whoever has «*» in every rule.

// protectedWorld is a model with rules whose table «Wide» a run wrote, and a plain datasource beside it. The engine says
// the star is lacking for the logins in `lacking`.
type protectedWorld struct {
	*semanticWorld
	model       semanticAnswer
	wide, plain int64
	wideKey     string
	plainKey    string
	lacking     map[string]bool
	allLackStar bool
}

func newProtectedWorld(t *testing.T) *protectedWorld {
	t.Helper()
	old := starTTL
	starTTL = 0
	t.Cleanup(func() { starTTL = old })
	w := &protectedWorld{semanticWorld: newSemanticWorld(t), lacking: map[string]bool{}}
	perms, _ := w.ds("permissions", w.folder)
	rules := []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": perms, "who": "utente", "value": "cliente"}}}
	w.model = w.create(w.editor, w.folder, "Ruled", w.materialized(w.folder, map[string]any{"row_rules": rules}))
	w.publish(w.editor, w.model.ID)
	w.wide, w.wideKey = w.ds("Wide", w.folder)
	w.plain, w.plainKey = w.ds("Plain table", w.folder)
	w.mustExec(`UPDATE semantic_models SET materialized_datasource_id = $1 WHERE id = $2`, w.wide, w.model.ID)
	w.mustExec(`UPDATE datasources SET kind = 'flow' WHERE id = $1`, w.wide) // a table a run wrote
	w.eng.on(func(a semanticAsked) (int, string) {
		switch a.Path {
		case "/semantic/readers":
			readers, _ := a.Body["readers"].([]any)
			n := 0
			for _, r := range readers {
				login, _ := r.(map[string]any)["login"].(string)
				if w.lacking[login] || w.allLackStar {
					n++
				}
			}
			return 200, `{"rules": 1, "readers": 1, "lacking_count": ` + string(rune('0'+n)) + `, "lacking": []}`
		case "/tasks/preview":
			return 200, `{"rows": [], "columns": []}`
		}
		return w.eng.defaults(a)
	})
	return w
}

func (w *protectedWorld) mustExec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.db.Exec(w.ctx, sql, args...); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	protected.Invalidate() // what the raw statements changed is what the set is made of
}

const protectedSaid = "is the table of the semantic model «Ruled», whose rows depend on who looks"

func textOf(v any) string { return fmt.Sprint(v) }

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func TestTheTableOfAModelWithRowRulesIsReadDirectlyOnlyByWhoHasTheStar(t *testing.T) {
	w := newProtectedWorld(t)
	w.lacking["viewer@x.test"] = true
	w.lacking["admin@x.test"] = true

	previewOf := func(key string) map[string]any { return map[string]any{"bucket": "data-prep", "key": key} }

	t.Run("the preview of Explore", func(t *testing.T) {
		rec := w.call(w.viewer, http.MethodPost, "/tasks/preview", previewOf(w.wideKey))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), protectedSaid) {
			t.Fatalf("without the star: %d %s", rec.Code, rec.Body)
		}
		// an administrator follows the rules as everyone else
		if rec := w.call(w.admin, http.MethodPost, "/tasks/preview", previewOf(w.wideKey)); rec.Code != http.StatusForbidden {
			t.Errorf("an administrator without the star: %d %s", rec.Code, rec.Body)
		}
		if rec := w.call(w.editor, http.MethodPost, "/tasks/preview", previewOf(w.wideKey)); rec.Code != http.StatusOK {
			t.Errorf("with the star: %d %s", rec.Code, rec.Body)
		}
		if rec := w.call(w.viewer, http.MethodPost, "/tasks/preview", previewOf(w.plainKey)); rec.Code != http.StatusOK {
			t.Errorf("an ordinary datasource is read as before: %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("the dataset of a report or a dashboard", func(t *testing.T) {
		def := defOf(t, nil,
			map[string]any{"name": "wide", "source": map[string]any{"kind": "datasource", "datasource_id": w.wide}, "fields": []any{}},
			map[string]any{"name": "plain", "source": map[string]any{"kind": "datasource", "datasource_id": w.plain}, "fields": []any{}})
		_, refused, err := dashboards.ResolveEach(w.ctx, w.resolverFor(w.viewer), def, pyjson.Object{})
		if err != nil {
			t.Fatal(err)
		}
		if said := pyjson.Obj(refused.Value("wide")).Value("error"); !strings.Contains(strings.TrimSpace(textOf(said)), protectedSaid) {
			t.Errorf("the tile of the table, without the star: %v", refused)
		}
		if _, has := refused.Get("plain"); has {
			t.Errorf("an ordinary datasource refused: %v", refused)
		}
		_, refused, err = dashboards.ResolveEach(w.ctx, w.resolverFor(w.editor), def, pyjson.Object{})
		if err != nil || len(refused) != 0 {
			t.Errorf("with the star: %v %v", refused, err)
		}
		// a link and a notebook app have no person to ask, so not even the star of whoever made them lets them
		rs := w.resolverFor(w.editor)
		rs.NoProtectedTables = "its rows depend on who looks, and this cannot be shown through a link"
		_, refused, err = dashboards.ResolveEach(w.ctx, rs, def, pyjson.Object{})
		if err != nil {
			t.Fatal(err)
		}
		if said := textOf(pyjson.Obj(refused.Value("wide")).Value("error")); !strings.Contains(said, "cannot be shown through a link") {
			t.Errorf("a link on the table: %v", refused)
		}
		if _, has := refused.Get("plain"); has {
			t.Errorf("a link on an ordinary datasource refused: %v", refused)
		}
		app := (&objectsAPI{d: w.d}).notebookResolver(perm.For(w.d.DB, w.editor), "app")
		_, refused, err = dashboards.ResolveEach(w.ctx, app, def, pyjson.Object{})
		if err != nil || refused.Value("wide") == nil {
			t.Errorf("a notebook app on the table: %v %v", refused, err)
		}
	})

	t.Run("the SQL scripts, the notebooks' list, a copy", func(t *testing.T) {
		names := func(c *perm.Checker) string {
			list, err := sqlscripts.ReadableDatasources(w.ctx, c, w.d.DB)
			if err != nil {
				t.Fatal(err)
			}
			var out []string
			for _, d := range list {
				out = append(out, d.Name)
			}
			return strings.Join(out, ",")
		}
		if got := names(perm.For(w.d.DB, w.viewer)); strings.Contains(got, "Wide") || !strings.Contains(got, "Plain table") {
			t.Errorf("without the star: %s", got)
		}
		if got := names(perm.For(w.d.DB, w.editor)); !strings.Contains(got, "Wide") {
			t.Errorf("with the star: %s", got)
		}
		w.lacking["editor@x.test"] = true
		defer delete(w.lacking, "editor@x.test")
		rec := w.call(w.editor, http.MethodPost, "/datasources/"+itoa64(w.wide)+"/duplicate", nil)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), protectedSaid) {
			t.Errorf("a copy of the table without the star: %d %s", rec.Code, rec.Body)
		}
		if n := w.count(`SELECT count(*) FROM datasources WHERE name LIKE 'Wide (%'`); n != 0 {
			t.Errorf("a copy was made: %d", n)
		}
	})

	t.Run("a model with no rules protects nothing", func(t *testing.T) {
		open := w.create(w.editor, w.folder, "Open", w.materialized(w.folder, map[string]any{"materialized": map[string]any{"name": "Open wide", "project_id": w.folder}}))
		w.publish(w.editor, open.ID)
		id, key := w.ds("Open wide", w.folder)
		w.mustExec(`UPDATE semantic_models SET materialized_datasource_id = $1 WHERE id = $2`, id, open.ID)
		if rec := w.call(w.viewer, http.MethodPost, "/tasks/preview", previewOf(key)); rec.Code != http.StatusOK {
			t.Errorf("%d %s", rec.Code, rec.Body)
		}
	})

	t.Run("a run the readers refuse leaves the table unreadable to whoever lacks the star", func(t *testing.T) {
		w.eng.on(func(a semanticAsked) (int, string) {
			if a.Path == "/semantic/readers" {
				readers, _ := a.Body["readers"].([]any)
				if len(readers) > 1 { // the check of the folder's readers
					return 200, `{"rules": 1, "readers": 3, "lacking_count": 2, "lacking": [{"login": "viewer@x.test", "rules": ["Cliente"]}]}`
				}
				login, _ := readers[0].(map[string]any)["login"].(string)
				if login == "viewer@x.test" {
					return 200, `{"rules": 1, "readers": 1, "lacking_count": 1, "lacking": []}`
				}
				return 200, `{"rules": 1, "readers": 1, "lacking_count": 0, "lacking": []}`
			}
			if a.Path == "/tasks/preview" {
				return 200, `{"rows": [], "columns": []}`
			}
			return w.eng.defaults(a)
		})
		if _, code, b := w.run(w.editor, w.model.ID); code != http.StatusUnprocessableEntity {
			t.Fatalf("the run: %d %s", code, b)
		}
		if rec := w.call(w.viewer, http.MethodPost, "/tasks/preview", previewOf(w.wideKey)); rec.Code != http.StatusForbidden {
			t.Errorf("the table after a refused run: %d %s", rec.Code, rec.Body)
		}
	})

	t.Run("nobody reads it where the engine cannot say", func(t *testing.T) {
		w.eng.on(func(a semanticAsked) (int, string) {
			if a.Path == "/semantic/readers" {
				return 503, `{"detail": "down"}`
			}
			return w.eng.defaults(a)
		})
		rec := w.call(w.editor, http.MethodPost, "/tasks/preview", previewOf(w.wideKey))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "could not be checked now") {
			t.Errorf("read while the star could not be told: %d %s", rec.Code, rec.Body)
		}
	})
}

// Asking as someone else is for whoever reads every table of the MODEL, also when the question is asked over the wide table:
// reading the folder that table is in is not enough, nor is reading the folder of a table another model protects.
func TestAskingAsSomeoneOverTheWideTableIsForWhoReadsTheTablesItWasMadeFrom(t *testing.T) {
	w := newSemanticWorld(t)
	secret := w.folderOf("Secret", w.editor)
	facts, _ := w.ds("payroll_secret", secret)
	perms, _ := w.ds("who_sees_what", w.folder)
	m := w.create(w.editor, w.folder, "Pay", w.materialized(w.folder, map[string]any{
		"facts": map[string]any{"alias": "sales", "datasource_id": facts},
		"row_rules": []any{map[string]any{"attribute": "Cliente",
			"permissions": map[string]any{"datasource_id": perms, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, m.ID)
	run, code, body := w.run(w.editor, m.ID)
	if code != http.StatusAccepted {
		t.Fatalf("the run: %d %s", code, body)
	}
	w.finish(w.editor, run.RunID)
	// may edit the model and reads the folder of its wide table, not the facts
	editor2 := w.user("editor2", false)
	w.mk("permissions", row{"project_id": w.folder, "user_id": editor2.ID, "capability": "edit"})
	q := map[string]any{"measures": []string{"Ricavi"}, "version": "published"}
	if rec, _ := w.ask(editor2, m.ID, q); rec.Code != http.StatusOK || w.eng.last(t, "/semantic/query").Body["flat"] == nil {
		t.Fatalf("their own question, over the wide table: %d %s", rec.Code, rec.Body)
	}
	before := len(w.eng.calls("/semantic/query"))
	as := map[string]any{"measures": []string{"Ricavi"}, "version": "published", "as": map[string]any{"user_id": w.editor.ID}}
	if rec, a := w.ask(editor2, m.ID, as); rec.Code != http.StatusForbidden || a.Detail != smAsReads {
		t.Errorf("asking as someone: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := w.ask(editor2, m.ID, map[string]any{"measures": []string{"Ricavi"}, "version": "published", "explain": true}); rec.Code != http.StatusForbidden {
		t.Errorf("the chain: %d %s", rec.Code, rec.Body)
	}
	if n := len(w.eng.calls("/semantic/query")); n != before {
		t.Errorf("the engine was asked %d questions that were refused", n-before)
	}
	// whoever reads the tables may
	if rec, _ := w.ask(w.editor, m.ID, as); rec.Code != http.StatusOK {
		t.Errorf("who reads every table: %d %s", rec.Code, rec.Body)
	}
}

func TestAskingAsSomeoneOverATableAnotherModelProtectsNeedsItsStar(t *testing.T) {
	w := newProtectedWorld(t)
	perms, _ := w.ds("who_sees_what", w.folder)
	m := w.create(w.editor, w.folder, "Over the wide table", w.semanticWorld.model(map[string]any{
		"facts": map[string]any{"alias": "sales", "datasource_id": w.wide},
		"row_rules": []any{map[string]any{"attribute": "Cliente",
			"permissions": map[string]any{"datasource_id": perms, "who": "utente", "value": "cliente"}}}}))
	w.publish(w.editor, m.ID)
	editor2 := w.user("editor2", false)
	w.mk("permissions", row{"project_id": w.folder, "user_id": editor2.ID, "capability": "edit"})
	as := map[string]any{"measures": []string{"Ricavi"}, "version": "published", "as": map[string]any{"user_id": w.editor.ID}}
	if rec, _ := w.ask(editor2, m.ID, as); rec.Code != http.StatusOK {
		t.Fatalf("with the star: %d %s", rec.Code, rec.Body)
	}
	w.lacking[editor2.Email] = true
	if rec, a := w.ask(editor2, m.ID, as); rec.Code != http.StatusForbidden || a.Detail != smAsReads {
		t.Errorf("without the star: %d %s", rec.Code, rec.Body)
	}
}
