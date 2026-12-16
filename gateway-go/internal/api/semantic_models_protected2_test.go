package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapis"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/objects"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/sqlscripts"
)

func (w *protectedWorld) problemsOf(cfg map[string]any) string {
	w.t.Helper()
	b, _ := json.Marshal(cfg)
	raw := string(b)
	v, err := pyjson.Loads(raw)
	if err != nil {
		w.t.Fatal(err)
	}
	errs, err := w.d.pushmailErrors(w.ctx, w.editor, v.(pyjson.Object), nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.Join(errs, "\n")
}

func TestTheKeysOfAProtectedTableAreItsFileItsPartsAndWhatARunWrote(t *testing.T) {
	w := newProtectedWorld(t)
	of := func(keys ...string) int {
		models, err := protected.Of(w.ctx, w.d.DB, nil, keys)
		if err != nil {
			t.Fatal(err)
		}
		return len(models)
	}
	if of(w.wideKey) != 1 || of(w.plainKey) != 0 {
		t.Errorf("its own file: %d, another's: %d", of(w.wideKey), of(w.plainKey))
	}
	// a datasource in parts or in versions: anything under datasets/<id>/, and datasets/1/ is not datasets/12/
	if of(fmt.Sprintf("datasets/%d/part-0001.parquet", w.wide)) != 1 || of(fmt.Sprintf("datasets/%d/v3/part-0.parquet", w.wide)) != 1 {
		t.Errorf("the parts of the table are not protected")
	}
	if of(fmt.Sprintf("datasets/%d0/part-0001.parquet", w.wide)) != 0 || of(fmt.Sprintf("datasets/%d1/x.parquet", w.wide)) != 0 {
		t.Errorf("the parts of another datasource whose id starts like this one are protected")
	}
	// what a run wrote before it was the datasource
	w.mk("runs", row{"kind": "semantic", "semantic_model_id": w.model.ID, "output_key": "out/run-wide.parquet", "status": "SUCCESS"})
	if of("out/run-wide.parquet") != 1 || of("out/other.parquet") != 0 {
		t.Errorf("the output of a run of the model")
	}
}

func TestAPushmailNeverSendsTheTableOfAModelWithRowRules(t *testing.T) {
	w := newProtectedWorld(t)
	attach := w.problemsOf(map[string]any{"to": []string{w.viewer.Email}, "attachments": []any{map[string]any{"datasourceId": w.wide, "fileName": "f"}}})
	if !strings.Contains(attach, "the table of the semantic model «Ruled»") || !strings.Contains(attach, "cannot be sent as a file") {
		t.Errorf("an attachment: %q", attach)
	}
	if got := w.problemsOf(map[string]any{"to": []string{w.viewer.Email}, "attachments": []any{map[string]any{"datasourceId": w.plain, "fileName": "f"}}}); strings.Contains(got, "semantic model") {
		t.Errorf("an ordinary datasource: %q", got)
	}
	// a report that reads it as a datasource or through a view, sent by whoever has the star
	for name, src := range map[string]map[string]any{
		"datasource": {"kind": "datasource", "datasource_id": w.wide},
	} {
		oid, content, version := w.object(w.editor, "reports", w.folder, "Report on "+name)
		if rec := w.save(w.editor, "reports", oid, content, version, []any{map[string]any{"name": "d", "source": src, "fields": []any{}}}); rec.Code != http.StatusOK {
			t.Fatalf("saving: %d %s", rec.Code, rec.Body)
		}
		got := w.problemsOf(map[string]any{"to": []string{w.viewer.Email}, "reports": []any{map[string]any{"reportId": oid, "fileName": "f"}}})
		if !strings.Contains(got, "the table of the semantic model «Ruled»") || !strings.Contains(got, "cannot be sent") {
			t.Errorf("a report on a %s: %q", name, got)
		}
		if n := len(w.eng.calls("/semantic/covers")); n != 0 {
			t.Errorf("the recipients were asked about: %d", n)
		}
	}
	// and the resolver of a send refuses it at the run, whatever the validation said
	rs := w.resolverFor(w.editor)
	rs.NoProtectedTables = "a send goes to people who are not asked"
	def := defOf(t, nil, map[string]any{"name": "d", "source": map[string]any{"kind": "datasource", "datasource_id": w.wide}, "fields": []any{}})
	if _, err := rs.ResolveDatasets(w.ctx, def, pyjson.Object{}, nil, nil); err == nil || !strings.Contains(reports.Text(err), "the table of the semantic model «Ruled»") {
		t.Errorf("the resolver of a send: %v", err)
	}
}

func TestASavedScriptReadsTheTableOfAModelWithRowRulesOnlyWithTheStar(t *testing.T) {
	w := newProtectedWorld(t)
	w.lacking["viewer@x.test"] = true
	content := func(ds int64) pyjson.Object {
		v, err := pyjson.Loads(fmt.Sprintf(`{"inputs": [{"alias": "t", "datasource_id": %d}]}`, ds))
		if err != nil {
			t.Fatal(err)
		}
		return v.(pyjson.Object)
	}
	if _, err := w.d.checkInputs(w.ctx, w.viewer, content(w.wide)); err == nil || !strings.Contains(err.Error(), "the table of the semantic model «Ruled»") {
		t.Errorf("without the star: %v", err)
	}
	if got, err := w.d.checkInputs(w.ctx, w.editor, content(w.wide)); err != nil || len(got) != 1 {
		t.Errorf("with the star: %v %v", got, err)
	}
	if got, err := w.d.checkInputs(w.ctx, w.viewer, content(w.plain)); err != nil || len(got) != 1 {
		t.Errorf("an ordinary datasource: %v %v", got, err)
	}
	inputs, err := scriptInputs(w.ctx, perm.For(w.d.DB, w.viewer), w.d.DB, content(w.wide))
	if err != nil || len(inputs) != 1 || inputs[0].State != "hidden" {
		t.Errorf("the editor's list for the viewer: %v %v", inputs, err)
	}
}

func TestANotebookAppSeesNoProtectedTableAndAnEditSessionSeesItWithTheStar(t *testing.T) {
	w := newProtectedWorld(t)
	names := func(mode string) string {
		r := httptest.NewRequest(http.MethodGet, "/notebook-data/datasources", nil)
		list, err := ndReadable(w.d, r, &ndCall{sessionMode: mode, user: w.editor})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range list {
			out = append(out, d.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names("app"); strings.Contains(got, "Wide") || !strings.Contains(got, "Plain table") {
		t.Errorf("an app, whose author has the star: %s", got)
	}
	if got := names("edit"); !strings.Contains(got, "Wide") {
		t.Errorf("an edit session of someone with the star: %s", got)
	}
	// the read itself, by key, is refused to an app as well
	app := ndContext(httptest.NewRequest(http.MethodPost, "/notebook-data/read", nil), &ndCall{sessionMode: "app", user: w.editor})
	if ref, err := objects.EnsureCanReadKeys(app, perm.For(w.d.DB, w.editor), w.d.DB, w.editor, map[string]bool{w.wideKey: true}); err != nil || ref == nil || ref.Status != http.StatusForbidden {
		t.Errorf("the key, in an app: %v %v", ref, err)
	}
}

func TestTheCatalogOfASQLDatasetOfALinkOrASendHidesEveryProtectedTable(t *testing.T) {
	w := newProtectedWorld(t)
	names := func(ctx context.Context) string {
		list, err := sqlscripts.ReadableDatasources(ctx, perm.For(w.d.DB, w.editor), w.d.DB)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range list {
			out = append(out, d.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(w.ctx); !strings.Contains(got, "Wide") {
		t.Errorf("the star's own: %s", got)
	}
	if got := names(protected.Nobody(w.ctx)); strings.Contains(got, "Wide") || !strings.Contains(got, "Plain table") {
		t.Errorf("where nobody can be asked: %s", got)
	}
}

func TestAFlowReadsTheTableOfAModelWithRowRulesOnlyWithTheStar(t *testing.T) {
	// the saving of a flow and its launch both ask the keys it names of objects.EnsureCanReadKeys
	w := newProtectedWorld(t)
	w.lacking["viewer@x.test"] = true
	keys := map[string]bool{w.wideKey: true}
	if ref, err := objects.EnsureCanReadKeys(w.ctx, perm.For(w.d.DB, w.viewer), w.d.DB, w.viewer, keys); err != nil || ref == nil || !strings.Contains(fmt.Sprint(ref.Detail), "the table of the semantic model «Ruled»") {
		t.Errorf("without the star: %v %v", ref, err)
	}
	if ref, err := objects.EnsureCanReadKeys(w.ctx, perm.For(w.d.DB, w.editor), w.d.DB, w.editor, keys); err != nil || ref != nil {
		t.Errorf("with the star: %v %v", ref, err)
	}
	// somebody who does not see the folder learns nothing of the table: the answer is the ordinary one
	if ref, err := objects.EnsureCanReadKeys(w.ctx, perm.For(w.d.DB, w.stranger), w.d.DB, w.stranger, keys); err != nil || ref == nil ||
		strings.Contains(fmt.Sprint(ref.Detail), "Ruled") || !strings.Contains(fmt.Sprint(ref.Detail), "You do not have access") {
		t.Errorf("a stranger: %v %v", ref, err)
	}
}

func TestADataAPIDoesNotServeTheTableOfAModelWithRowRules(t *testing.T) {
	w := newProtectedWorld(t)
	w.mustExec(`UPDATE datasources SET columns = '[{"name": "id", "dtype": "Int64"}]' WHERE id IN ($1, $2)`, w.wide, w.plain)
	def := func(ds int64) dataapis.Definition {
		return dataapis.Definition{Resources: []dataapis.Resource{{Name: "t", Source: dataapis.Source{Kind: dataapis.SourceDatasource, ID: ds},
			Columns: []string{"id"}, Filters: []dataapis.Filter{{Column: "id", Operators: []string{"eq"}}}, DefaultSort: []string{"id"}, MaxPage: 100}}}
	}
	c := perm.For(w.d.DB, w.editor) // with the star: a data API's callers are not asked
	if _, ref, err := checkDataAPIDefinition(w.ctx, w.d, c, def(w.wide), nil); err != nil || ref == nil || !strings.Contains(ref.text, "does not serve it") {
		t.Errorf("saving: %v %v", ref, err)
	}
	if _, ref, err := checkDataAPIDefinition(w.ctx, w.d, c, def(w.plain), nil); err != nil || ref != nil {
		t.Errorf("an ordinary datasource: %v %v", ref, err)
	}
}

func TestAModelInTheTrashStillProtectsItsTableFromEverybodyUntilItIsBack(t *testing.T) {
	w := newProtectedWorld(t)
	preview := func(u interface{}) int { return 0 }
	_ = preview
	code := func() (int, string) {
		rec := w.call(w.editor, http.MethodPost, "/tasks/preview", map[string]any{"bucket": "data-prep", "key": w.wideKey})
		return rec.Code, rec.Body.String()
	}
	if c, b := code(); c != http.StatusOK {
		t.Fatalf("with the star: %d %s", c, b)
	}
	if rec := w.call(w.editor, http.MethodDelete, w.path(w.model.ID, ""), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deleting the model: %d %s", rec.Code, rec.Body)
	}
	if c, b := code(); c != http.StatusForbidden || !strings.Contains(b, "in the trash") {
		t.Errorf("the model in the trash: %d %s", c, b)
	}
	if rec := w.call(w.admin, http.MethodPost, fmt.Sprintf("/trash/%d/restore", w.item("semantic_model", w.model.ID)), nil); rec.Code != http.StatusOK {
		t.Fatalf("restoring: %d %s", rec.Code, rec.Body)
	}
	if c, b := code(); c != http.StatusOK {
		t.Errorf("the model back: %d %s", c, b)
	}
}

func TestParallelQuestionsOfTheStarAskTheEngineOnceAndNeverRefuseEachOther(t *testing.T) {
	w := newProtectedWorld(t)
	starTTL = 10 * time.Second
	t.Cleanup(func() { starTTL = 0 })
	starKept.Range(func(k, _ any) bool { starKept.Delete(k); return true })
	before := len(w.eng.calls("/semantic/readers"))
	pm := protected.Model{ID: w.model.ID, Name: "Ruled", Version: 1}
	models, err := protected.Of(w.ctx, w.d.DB, []int64{w.wide}, nil)
	if err != nil || len(models) != 1 {
		t.Fatal(models, err)
	}
	pm = models[0]
	var wg sync.WaitGroup
	got := make([]bool, 12)
	errs := make([]error, 12)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = w.d.semanticStarOf(w.ctx, w.editor, pm)
		}()
	}
	wg.Wait()
	for i := range got {
		if errs[i] != nil || !got[i] {
			t.Errorf("question %d: %v %v", i, got[i], errs[i])
		}
	}
	if n := len(w.eng.calls("/semantic/readers")) - before; n != 1 {
		t.Errorf("the engine was asked %d times", n)
	}
	// each question of the engine has a slot of its own
	slots := map[string]bool{}
	starKept.Range(func(k, _ any) bool { starKept.Delete(k); return true })
	for i := 0; i < 3; i++ {
		if _, err := w.d.semanticStarAsk(w.ctx, w.editor, pm); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range w.eng.calls("/semantic/readers")[before+1:] {
		slots[fmt.Sprint(c.Body["slot"])] = true
	}
	if len(slots) != 3 {
		t.Errorf("the slots: %v", slots)
	}
}

func TestTheContractOfAProtectedTableIsNotReadWithoutTheStar(t *testing.T) {
	w := newProtectedWorld(t)
	w.lacking["viewer@x.test"] = true
	for _, path := range []string{"/contract", "/contract/history"} {
		rec := w.call(w.viewer, http.MethodGet, fmt.Sprintf("/datasources/%d%s", w.wide, path), nil)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), protectedSaid) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

// The AI service reads a document with an AI comment whole and has nobody to ask for the star: the gateway refuses, before it is
// forwarded, one that reads the table of a model with row rules (the AI service refuses it too)
func TestADocumentWithAnAICommentThatReadsAProtectedTableIsNotForwarded(t *testing.T) {
	w := newProtectedWorld(t)
	ask := func(ds int64) *httptest.ResponseRecorder {
		def := defOf(t, nil, map[string]any{"name": "d", "source": map[string]any{"kind": "datasource", "datasource_id": ds}, "fields": []any{}})
		rec := httptest.NewRecorder()
		if w.d.commentedProtected(rec, httptest.NewRequest(http.MethodPost, "/reports/preview", nil).WithContext(w.ctx), def) {
			return rec
		}
		return nil
	}
	if rec := ask(w.wide); rec == nil || rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "a document with an AI comment cannot read it") {
		t.Errorf("the table: %v", rec)
	}
	if rec := ask(w.plain); rec != nil {
		t.Errorf("an ordinary datasource: %d %s", rec.Code, rec.Body)
	}
}

// A new version that names the table otherwise leaves the old one where it was: it was written by a run of the model, and stays
// protected (the set is made of the tables of every run, not only of the model's current one)
func TestTheTableOfAnEarlierRunStaysProtected(t *testing.T) {
	w := newProtectedWorld(t)
	oldID, oldKey := w.ds("Old wide", w.folder)
	if models, err := protected.Of(w.ctx, w.d.DB, []int64{oldID}, nil); err != nil || len(models) != 0 {
		t.Fatalf("before any run wrote it: %v %v", models, err)
	}
	w.mk("runs", row{"kind": "semantic", "semantic_model_id": w.model.ID, "datasource_id": oldID, "status": "SUCCESS"})
	protected.Invalidate()
	w.lacking["viewer@x.test"] = true
	if rec := w.call(w.viewer, http.MethodPost, "/tasks/preview", map[string]any{"bucket": "data-prep", "key": oldKey}); rec.Code != http.StatusForbidden {
		t.Errorf("the old table: %d %s", rec.Code, rec.Body)
	}
	if models, err := protected.Of(w.ctx, w.d.DB, []int64{oldID}, nil); err != nil || len(models) != 1 || models[0].Name != "Ruled" {
		t.Errorf("after a run wrote it: %v %v", models, err)
	}
	// an invalidation during a read is not lost: what was read before it is not kept after it
	protected.Invalidate()
	if models, err := protected.Of(w.ctx, w.d.DB, []int64{oldID}, nil); err != nil || len(models) != 1 {
		t.Errorf("after the invalidation: %v %v", models, err)
	}
}

type countingRows struct {
	pgx.Rows
	n *int
}

func (r countingRows) Next() bool {
	ok := r.Rows.Next()
	if ok {
		*r.n++
	}
	return ok
}

type rowCountingQuerier struct {
	perm.Querier
	queries, rows int
}

func (c *rowCountingQuerier) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	c.queries++
	rows, err := c.Querier.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return countingRows{rows, &c.rows}, nil
}

// a model run every few minutes has thousands of runs: what is read to know the protected tables does not grow with them
func TestTheSetOfProtectedTablesDoesNotGrowWithTheNumberOfRuns(t *testing.T) {
	w := newProtectedWorld(t)
	count := func() (int, int) {
		c := &rowCountingQuerier{Querier: w.d.DB}
		models, err := protected.Of(w.ctx, c, []int64{w.wide}, []string{"out/not-a-table.parquet"})
		if err != nil || len(models) != 1 {
			t.Fatal(models, err)
		}
		return c.queries, c.rows
	}
	q0, r0 := count()
	for i := 0; i < 400; i++ {
		w.mk("runs", row{"kind": "semantic", "semantic_model_id": w.model.ID, "datasource_id": w.wide, "status": "SUCCESS",
			"output_key": fmt.Sprintf("out/run-%d.parquet", i)})
	}
	q1, r1 := count()
	if q1 != q0 || r1 > r0+1 {
		t.Errorf("400 runs more: %d queries and %d rows, from %d and %d", q1, r1, q0, r0)
	}
}

// the trash takes the model's id off its runs: it remembers which were its, and the tables they wrote stay protected
func TestTheTablesOfTheRunsOfAModelInTheTrashStayProtected(t *testing.T) {
	w := newProtectedWorld(t)
	v1ID, v1Key := w.ds("Wide v1", w.folder) // the first version wrote here
	w.mustExec(`UPDATE datasources SET kind = 'flow' WHERE id = $1`, v1ID)
	w.mk("runs", row{"kind": "semantic", "semantic_model_id": w.model.ID, "datasource_id": v1ID, "status": "SUCCESS", "output_key": "out/v1-run.parquet"})
	w.mk("runs", row{"kind": "semantic", "semantic_model_id": w.model.ID, "datasource_id": w.wide, "status": "SUCCESS", "output_key": "out/v2-run.parquet"})
	protected.Invalidate()
	if rec := w.call(w.editor, http.MethodDelete, w.path(w.model.ID, ""), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("deleting the model: %d %s", rec.Code, rec.Body)
	}
	of := func(ids []int64, keys ...string) int {
		models, err := protected.Of(w.ctx, w.d.DB, ids, keys)
		if err != nil {
			t.Fatal(err)
		}
		return len(models)
	}
	if of([]int64{v1ID, w.wide}) != 2 || of(nil, v1Key) != 1 || of(nil, "out/v1-run.parquet") == 0 || of(nil, "out/v2-run.parquet") == 0 {
		t.Errorf("in the trash: v1 by id %d, v1 by key %d, run outputs %d %d", of([]int64{v1ID}), of(nil, v1Key), of(nil, "out/v1-run.parquet"), of(nil, "out/v2-run.parquet"))
	}
	if rec := w.call(w.editor, http.MethodPost, "/tasks/preview", map[string]any{"bucket": "data-prep", "key": v1Key}); rec.Code != http.StatusForbidden {
		t.Errorf("the table of the first version: %d %s", rec.Code, rec.Body)
	}
}

// a question of the star that panics ends its flight: the others are let go with an error, and the next one is asked again
func TestAPanickingQuestionOfTheStarDoesNotBlockWhoWaits(t *testing.T) {
	w := newProtectedWorld(t)
	models, err := protected.Of(w.ctx, w.d.DB, []int64{w.wide}, nil)
	if err != nil || len(models) != 1 {
		t.Fatal(models, err)
	}
	starTTL = 10 * time.Second
	t.Cleanup(func() { starTTL = 0 })
	starKept.Range(func(k, _ any) bool { starKept.Delete(k); return true })
	old := starAsk
	t.Cleanup(func() { starAsk = old })
	starAsk = func(*Deps, context.Context, *auth.User, protected.Model) (bool, error) { panic("boom") }
	done := make(chan error, 1)
	go func() { _, err := w.d.semanticStarOf(w.ctx, w.editor, models[0]); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a panic answered as a yes")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the question did not end")
	}
	starAsk = old
	if got, err := w.d.semanticStarOf(w.ctx, w.editor, models[0]); err != nil || !got {
		t.Errorf("the next question: %v %v", got, err)
	}
}
