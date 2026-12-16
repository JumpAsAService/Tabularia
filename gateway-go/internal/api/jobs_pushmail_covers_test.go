package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// The check of a scheduled send of what reads a model with row rules (docs/specs/semantic-model-consumers.md, «The check of
// a scheduled send»): the engine's /semantic/covers is a stand-in that says, for each recipient, what the test decides; what is
// tested is who is asked, what is said, and when.

// coversWorld is a report on a model with row rules, a report on a model without, and a stand-in that answers /semantic/covers
// by `verdict` (an address → the attribute it does not cover; absent: it covers).
type coversWorld struct {
	*semanticWorld
	ruled, plain    int64
	rm              semanticAnswer
	verdict         map[string]string
	kind            string
	key, list       string
	engineFailsWith string
	mu              sync.Mutex
	nCovers         int
	engineStatus    int // a status of the engine that is not a refusal (5xx)
	failCall        int // when set, only this call (1-based) of /semantic/covers answers by `verdict`; the others cover
}

func newCoversWorld(t *testing.T, kind string) *coversWorld {
	w := &coversWorld{semanticWorld: newSemanticWorld(t), verdict: map[string]string{}, kind: kind}
	w.key, w.list = "reportId", "reports"
	if kind == "dashboards" {
		w.key, w.list = "dashboardId", "dashboards"
	}
	onModel := func(m semanticAnswer) int64 {
		oid, content, version := w.object(w.editor, kind, w.folder, fmt.Sprintf("%s of %d", kind, m.ID))
		if rec := w.save(w.editor, kind, oid, content, version, []any{modelDataset("d", m.ID, nil)}); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return oid
	}
	w.rm = w.ruledModel("Ruled")
	w.ruled = onModel(w.rm)
	w.plain = onModel(w.published("Plain"))
	w.eng.on(func(a semanticAsked) (int, string) {
		if a.Path != "/semantic/covers" {
			return w.eng.defaults(a)
		}
		if w.engineStatus != 0 {
			return w.engineStatus, `{"detail": "the engine is not well"}`
		}
		if w.engineFailsWith != "" {
			return 422, fmt.Sprintf(`{"detail": %q}`, w.engineFailsWith)
		}
		type verdict struct {
			Recipient string  `json:"recipient"`
			Covers    bool    `json:"covers"`
			Rule      *string `json:"rule"`
			Missing   int     `json:"missing"`
		}
		var out []verdict
		w.mu.Lock()
		w.nCovers++
		now := w.nCovers
		w.mu.Unlock()
		for _, r := range a.Body["recipients"].([]any) {
			email, _ := r.(map[string]any)["email"].(string)
			v := verdict{Recipient: email, Covers: true}
			if attr := w.verdict[email]; attr != "" && (w.failCall == 0 || w.failCall == now) {
				v.Covers, v.Rule, v.Missing = false, &attr, 1
			}
			out = append(out, v)
		}
		b, _ := json.Marshal(map[string]any{"rules": 1, "recipients": out})
		return 200, string(b)
	})
	return w
}

func (w *coversWorld) cfg(oid int64, to ...string) pyjson.Object {
	raw, _ := json.Marshal(map[string]any{"to": to, w.list: []any{map[string]any{w.key: oid, "fileName": "f"}}})
	v, err := pyjson.Loads(string(raw))
	if err != nil {
		w.t.Fatal(err)
	}
	return v.(pyjson.Object)
}

func (w *coversWorld) cfgCC(oid int64, to, cc []string) pyjson.Object {
	raw, _ := json.Marshal(map[string]any{"to": to, "cc": cc, w.list: []any{map[string]any{w.key: oid, "fileName": "f"}}})
	v, err := pyjson.Loads(string(raw))
	if err != nil {
		w.t.Fatal(err)
	}
	return v.(pyjson.Object)
}

// cell is what the queue runs for a Pushmail cell of a group, and the queue that runs it.
func (w *coversWorld) cell(cfg pyjson.Object) (*queue, int64, *groupCell, *groupCells) {
	conn := w.mk("connections", row{"name": fmt.Sprintf("mail %s %d", w.kind, time.Now().UnixNano()), "project_id": w.folder, "db_type": "smtp"})
	cfg = cfg.Set("connectionId", conn)
	parent := w.mk("runs", row{"kind": "orchestration", "status": "STARTED", "trigger_type": "manual", "launched_by": w.editor.ID,
		"task_id": "", "input_key": "", "output_bucket": "", "output_key": "", "publish_overwrite": false, "publish_description": "", "publish_sort_keys": "[]"})
	cell := &groupCell{kind: "pushmail", id: 1, pushmail: cfg}
	return &queue{d: w.d, alive: map[int64]bool{parent: true}}, parent, cell, newGroupCells(w.d, parent, [][]*groupCell{{cell}})
}

func (w *coversWorld) problems(oid int64, to ...string) string {
	w.t.Helper()
	errs, err := w.d.pushmailErrors(w.ctx, w.editor, w.cfg(oid, to...), nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.Join(errs, "\n")
}

func TestTheRecipientsOfASendOfAModelWithRowRulesAreCheckedAgainstTheSchedulersRows(t *testing.T) {
	for _, kind := range []string{"reports", "dashboards"} {
		t.Run(kind, func(t *testing.T) {
			w := newCoversWorld(t, kind)
			covers := func() int { return len(w.eng.calls("/semantic/covers")) }

			// a recipient who covers the rows (a superset, or `*`, or the same rows by a group) passes: the model is the only judge
			if got := w.problems(w.ruled, w.viewer.Email, w.admin.Email); strings.Contains(got, "row rules") {
				t.Errorf("recipients that cover: %s", got)
			}
			if covers() != 1 {
				t.Errorf("%d calls for one model and two recipients, want one", covers())
			}
			asked := w.eng.last(t, "/semantic/covers").Body
			if owner := asked["owner"].(map[string]any); owner["email"] != w.editor.Email || owner["login"] != w.editor.Email {
				t.Errorf("the owner of the check is not whoever schedules: %v", owner)
			}
			if len(asked["recipients"].([]any)) != 2 || asked["permissions"] == nil || asked["model"] == nil {
				t.Errorf("what the engine was sent: %v", asked)
			}

			// a narrower recipient: refused, naming the address and the attribute, and no value
			w.verdict[w.viewer.Email] = "Cliente"
			got := w.problems(w.ruled, w.viewer.Email, w.admin.Email)
			want := "pushmail «Pushmail»: " + w.viewer.Email + " would not see all the rows this send holds for «Cliente» (the model «Ruled» has row rules)"
			if !strings.Contains(got, want) || strings.Contains(got, w.admin.Email) {
				t.Errorf("a narrower recipient: %q, want %q", got, want)
			}

			// the check repeats at every run and notices a change of permissions
			delete(w.verdict, w.viewer.Email)
			before := covers()
			if got := w.problems(w.ruled, w.viewer.Email); strings.Contains(got, "row rules") {
				t.Errorf("after the recipient was given the rows: %s", got)
			}
			if covers() != before+1 {
				t.Errorf("the second check did not ask the engine again")
			}

			// a model without rules is untouched: nobody is asked
			before = covers()
			if got := w.problems(w.plain, "ann@client.example"); strings.Contains(got, "row rules") || strings.Contains(got, "not a user") || covers() != before {
				t.Errorf("a model with no rules: %q (%d calls)", got, covers()-before)
			}
		})
	}
}

func TestARecipientWithNoAccountIsRefusedWhateverTheRules(t *testing.T) {
	w := newCoversWorld(t, "reports")
	w.mk("users", row{"email": "gone@x.test", "full_name": "gone", "is_active": false})
	w.mk("users", row{"email": "robot@x.test", "full_name": "robot", "is_active": true, "is_service": true})
	covers := func() int { return len(w.eng.calls("/semantic/covers")) }

	got := w.problems(w.ruled, "ann@client.example", "gone@x.test", "robot@x.test", strings.ToUpper(w.viewer.Email))
	for _, a := range []string{"ann@client.example", "gone@x.test", "robot@x.test"} {
		if !strings.Contains(got, a) {
			t.Errorf("%s is not named: %s", a, got)
		}
	}
	if !strings.Contains(got, "are not users of this installation, and the model «Ruled» has row rules: it cannot be sent to them") {
		t.Errorf("the sentence: %s", got)
	}
	// an address is compared without case: the viewer is a user, asked about, and covers
	if strings.Contains(got, strings.ToUpper(w.viewer.Email)) || covers() != 1 {
		t.Errorf("the viewer is no stranger: %s (%d calls)", got, covers())
	}
	if recipients := w.eng.last(t, "/semantic/covers").Body["recipients"].([]any); len(recipients) != 1 {
		t.Errorf("only the user is asked about: %v", recipients)
	}
	// one address of a user is not a person's group: the check names no address twice
	if got := w.problems(w.ruled, "ann@client.example", "ANN@client.example"); strings.Count(got, "ann@client.example") != 1 {
		t.Errorf("an address twice: %s", got)
	}
}

func TestTheCheckOfASendIsPerModelAndHasALimitAndTellsWhyItCouldNotBeMade(t *testing.T) {
	w := newCoversWorld(t, "reports")
	// a report with two model datasets: the check is for each, and only the one that fails is said
	other := w.ruledModel("Other")
	oid, content, version := w.object(w.editor, "reports", w.folder, "Two models")
	ruled := w.ruledModel("First")
	if rec := w.save(w.editor, "reports", oid, content, version, []any{modelDataset("a", ruled.ID, nil), modelDataset("b", other.ID, nil),
		modelDataset("c", ruled.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := w.problems(oid, w.viewer.Email); strings.Contains(got, "row rules") || len(w.eng.calls("/semantic/covers")) != 2 {
		t.Errorf("two models, one call each: %q (%d calls)", got, len(w.eng.calls("/semantic/covers")))
	}
	w.verdict[w.viewer.Email] = "Cliente"
	if got := w.problems(oid, w.viewer.Email); strings.Count(got, "would not see all the rows") != 2 {
		t.Errorf("two models both failing are both said: %q", got)
	}

	// no more than 200 recipients are checked for a model with rules
	var many []string
	for i := 0; i <= pushmailMaxCovered; i++ {
		many = append(many, fmt.Sprintf("p%d@x.test", i))
	}
	before := len(w.eng.calls("/semantic/covers"))
	if got := w.problems(w.ruled, many...); !strings.Contains(got, "has row rules and this send has 201 recipients: at most 200 are checked") || len(w.eng.calls("/semantic/covers")) != before {
		t.Errorf("too many recipients: %q", got)
	}

	// what stops the engine from answering is said, as an error of the group
	w.engineFailsWith = "The permissions give you more than 10000 values for «cliente»"
	if got := w.problems(w.ruled, w.viewer.Email); !strings.Contains(got, "could not be checked: The permissions give you more than 10000 values") {
		t.Errorf("the engine's refusal: %q", got)
	}
}

func TestASendRunChecksTheRecipientsAgainAndReadsTheModelOnlyWhenTheyCover(t *testing.T) {
	for _, kind := range []string{"reports", "dashboards"} {
		t.Run(kind, func(t *testing.T) {
			w := newCoversWorld(t, kind)
			q := &queue{d: w.d}
			run := func(to ...string) (int, string) {
				docs, said, err := q.cellDocuments(w.ctx, w.editor, w.cfg(w.ruled, to...), nil, "manual", map[int64]bool{}, kind == "dashboards")
				if err != nil {
					t.Fatal(err)
				}
				return len(docs), said
			}
			if _, said := run(w.viewer.Email); strings.Contains(said, "row rules") {
				t.Errorf("a recipient who covers: %q", said)
			}
			w.verdict[w.viewer.Email] = "Cliente"
			if n, said := run(w.viewer.Email); n != 0 || !strings.Contains(said, w.viewer.Email+" would not see all the rows this send holds for «Cliente»") {
				t.Errorf("the permissions changed, the next run: %d %q", n, said)
			}
			if _, said := run("ann@client.example"); !strings.Contains(said, "ann@client.example is not a user of this installation") {
				t.Errorf("an outsider at a run: %q", said)
			}
		})
	}
}

func TestACcRecipientIsCheckedAsTheOthersAre(t *testing.T) {
	w := newCoversWorld(t, "reports")
	w.verdict[w.admin.Email] = "Cliente"
	cfg := w.cfgCC(w.ruled, []string{w.viewer.Email}, []string{w.admin.Email})
	errs, err := w.d.pushmailErrors(w.ctx, w.editor, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(errs, "\n"); !strings.Contains(got, w.admin.Email+" would not see all the rows") || strings.Contains(got, w.viewer.Email) {
		t.Errorf("a narrow recipient in cc: %q", got)
	}
}

func TestAnAddressOfMoreThanOneUserIsRefused(t *testing.T) {
	w := newCoversWorld(t, "reports")
	// the unique index on lower(email) now makes twins impossible; the check stays for a database that was not migrated whole
	if _, err := w.db.Exec(w.ctx, `DROP INDEX uq_users_email_lower`); err != nil {
		t.Fatal(err)
	}
	w.mk("users", row{"email": "Twin@x.test", "full_name": "Twin one", "is_active": true})
	w.mk("users", row{"email": "twin@x.test", "full_name": "Twin two", "is_active": true})
	got := w.problems(w.ruled, "twin@x.test", w.viewer.Email)
	if !strings.Contains(got, "twin@x.test matches more than one user of this installation, and the model «Ruled» has row rules: it cannot be sent to them") {
		t.Errorf("an address of two users: %q", got)
	}
	if recipients := w.eng.last(t, "/semantic/covers").Body["recipients"].([]any); len(recipients) != 1 {
		t.Errorf("the twins are not asked about: %v", recipients)
	}
}

func TestWhateverStopsTheEngineStopsTheCellAndNothingIsSent(t *testing.T) {
	for _, status := range []int{500, 502, 503, 504} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			w := newCoversWorld(t, "reports")
			w.engineStatus = status
			if got := w.problems(w.ruled, w.viewer.Email); !strings.Contains(got, "could not be checked") {
				t.Errorf("the save: %q", got)
			}
			q := &queue{d: w.d}
			docs, said, err := q.cellDocuments(w.ctx, w.editor, w.cfg(w.ruled, w.viewer.Email), nil, "manual", map[int64]bool{}, false)
			if err != nil && !strings.Contains(err.Error(), "engine") {
				t.Fatal(err)
			}
			if len(docs) != 0 || (err == nil && !strings.Contains(said, "could not be checked")) {
				t.Errorf("the run: %d documents, %q, %v", len(docs), said, err)
			}
		})
	}
}

func TestAPushmailCellThatFailsTheCheckSendsNothingAndOneThatPassesAsksOnce(t *testing.T) {
	for _, kind := range []string{"reports", "dashboards"} {
		t.Run(kind, func(t *testing.T) {
			w := newCoversWorld(t, kind)
			w.verdict[w.viewer.Email] = "Cliente"
			q, parent, cell, cells := w.cell(w.cfg(w.ruled, w.viewer.Email))
			why, err := q.pushmailCell(w.ctx, parent, w.editor.ID, "manual", cell, cells, 0, 0)
			if err != nil || !strings.Contains(why, w.viewer.Email+" would not see all the rows this send holds for «Cliente»") {
				t.Fatalf("the cell: %q %v", why, err)
			}
			if n := w.count(`SELECT count(*) FROM runs WHERE kind = 'pushmail'`); n != 0 {
				t.Errorf("%d runs of an email made for a send that was refused", n)
			}
			if n := len(w.eng.calls("/db/pushmail")); n != 0 {
				t.Errorf("the engine was asked to send %d emails", n)
			}
			if n := len(w.eng.calls("/semantic/covers")); n != 1 {
				t.Errorf("%d checks for one model in one run", n)
			}
			// a recipient who covers: the check of the run and the documents' own are one call for the model
			delete(w.verdict, w.viewer.Email)
			before := len(w.eng.calls("/semantic/covers"))
			q, parent, cell, cells = w.cell(w.cfg(w.ruled, w.viewer.Email))
			ctx, cancel := context.WithTimeout(w.ctx, 20*time.Second)
			defer cancel()
			_, _ = q.pushmailCell(ctx, parent, w.editor.ID, "manual", cell, cells, 0, 0)
			if n := len(w.eng.calls("/semantic/covers")) - before; n != 1 {
				t.Errorf("%d checks of a model in one run, want one", n)
			}
		})
	}
}

func TestWhatWasCheckedIsWhatIsReadAndAChangeOfTheModelIsCheckedAgain(t *testing.T) {
	w := newCoversWorld(t, "reports")
	calls := func() int { return len(w.eng.calls("/semantic/covers")) }
	ctx := withCoversMemo(w.ctx) // one run
	if errs, err := w.d.pushmailErrors(ctx, w.editor, w.cfg(w.ruled, w.viewer.Email), nil); err != nil || strings.Contains(strings.Join(errs, ""), "row rules") {
		t.Fatalf("the save: %v %v", errs, err)
	}
	q := &queue{d: w.d}
	read := func() string {
		_, said, err := q.cellDocuments(ctx, w.editor, w.cfg(w.ruled, w.viewer.Email), nil, "manual", map[int64]bool{}, false)
		if err != nil {
			t.Fatal(err)
		}
		return said
	}
	if said := read(); strings.Contains(said, "row rules") || calls() != 1 {
		t.Fatalf("what was checked is read without asking again: %q (%d calls)", said, calls())
	}
	// between the check and the read the model is published again with the rows of another permissions table
	hr := w.folderOf("HR changed", w.editor)
	permsID, _ := w.ds("changed_perms", hr)
	cur := w.read(w.call(w.editor, http.MethodGet, w.path(w.rm.ID, ""), nil).Body)
	if rec := w.call(w.editor, http.MethodPatch, w.path(w.rm.ID, ""), map[string]any{"base_hash": cur.DraftHash, "model": w.model(map[string]any{
		"row_rules": []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}})}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.publish(w.editor, w.rm.ID)
	w.verdict[w.viewer.Email] = "Cliente"
	if said := read(); !strings.Contains(said, w.viewer.Email+" would not see all the rows") || calls() != 2 {
		t.Errorf("a read of what was not checked: %q (%d calls)", said, calls())
	}
}

func TestOfTwoModelsOnlyTheOneThatFailsIsSaid(t *testing.T) {
	w := newCoversWorld(t, "reports")
	first, other := w.ruledModel("First"), w.ruledModel("Other")
	oid, content, version := w.object(w.editor, "reports", w.folder, "Two models")
	if rec := w.save(w.editor, "reports", oid, content, version, []any{modelDataset("a", first.ID, nil), modelDataset("b", other.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	w.verdict[w.viewer.Email] = "Cliente"
	w.failCall = 2 // the second model, in the order of the datasets
	got := w.problems(oid, w.viewer.Email)
	if strings.Count(got, "would not see all the rows") != 1 || !strings.Contains(got, "the model «Other» has row rules") || strings.Contains(got, "«First»") {
		t.Errorf("one of two models fails: %q", got)
	}
}

func TestAModelThatGotRowRulesBetweenTheSaveAndTheRunStopsTheRun(t *testing.T) {
	for _, kind := range []string{"reports", "dashboards"} {
		t.Run(kind, func(t *testing.T) {
			w := newCoversWorld(t, kind)
			later := w.create(w.editor, w.folder, "Gets rules "+kind, w.model(nil))
			w.publish(w.editor, later.ID)
			oid, content, version := w.object(w.editor, kind, w.folder, "On a model that gets rules "+kind)
			if rec := w.save(w.editor, kind, oid, content, version, []any{modelDataset("d", later.ID, nil)}); rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			q := &queue{d: w.d}
			run := func() string {
				_, said, err := q.cellDocuments(w.ctx, w.editor, w.cfg(oid, "ann@client.example"), nil, "manual", map[int64]bool{}, kind == "dashboards")
				if err != nil {
					t.Fatal(err)
				}
				return said
			}
			if said := run(); strings.Contains(said, "row rules") {
				t.Fatalf("before the rules: %q", said)
			}
			hr := w.folderOf("HR gets "+kind, w.editor)
			permsID, _ := w.ds("gets_perms_"+kind, hr)
			cur := w.read(w.call(w.editor, http.MethodGet, w.path(later.ID, ""), nil).Body)
			if rec := w.call(w.editor, http.MethodPatch, w.path(later.ID, ""), map[string]any{"base_hash": cur.DraftHash, "model": w.model(map[string]any{
				"row_rules": []any{map[string]any{"attribute": "Cliente", "permissions": map[string]any{"datasource_id": permsID, "who": "utente", "value": "cliente"}}}})}); rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			w.publish(w.editor, later.ID)
			if said := run(); !strings.Contains(said, "ann@client.example is not a user of this installation") {
				t.Errorf("after the rules, at the run: %q", said)
			}
		})
	}
}

func TestAnEmbeddableLinkOnAModelWithRowRulesIsRefusedAtCreationToo(t *testing.T) {
	w := newSemanticWorld(t)
	if _, err := w.db.Exec(w.ctx, `UPDATE share_link_settings SET enabled = true WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	ruled := w.ruledModel("Ruled")
	oid, content, version := w.object(w.editor, "reports", w.folder, "Embedded")
	if rec := w.save(w.editor, "reports", oid, content, version, []any{modelDataset("d", ruled.ID, nil)}); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec := w.call(w.editor, http.MethodPost, "/share-links", map[string]any{"kind": "report", "object_id": oid, "label": "x", "embeddable": true,
		"confirmed": true, "origins": []string{"https://host.example"}, "expires_at": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "whose rows depend on who looks: it cannot be shared through a link") {
		t.Errorf("an embeddable link: %d %s", rec.Code, rec.Body)
	}
}
