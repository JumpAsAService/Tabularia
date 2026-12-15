package api

// Who reads a semantic model (docs/specs/semantic-model-consumers.md, «Lineage and who uses a model», piece 11): the
// dashboards and reports with a dataset on it and the flow groups that send them («Used by»), and what publishing the
// draft would change for them (the publish dialog's list). Both are built on `Reading` / `GroupsReading`, which see a model
// dataset like any other source since `semantic_model` is in `reports.PointsTo`. An object is named only to whoever may see
// its folder; the others are counted, as the 409 of a datasource does.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// semanticConsumer is a dashboard, a report or a flow group the caller may see by name.
type semanticConsumer struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ProjectID int64  `json:"project_id"`
}

// semanticUsedByOut is «Used by»: what the caller sees by name, and how many more there are that they do not see.
type semanticUsedByOut struct {
	Dashboards []semanticConsumer `json:"dashboards"`
	Reports    []semanticConsumer `json:"reports"`
	// Groups are the flow groups with a Pushmail cell that sends one of the dashboards or reports.
	Groups          []semanticConsumer `json:"groups"`
	OtherDashboards int                `json:"other_dashboards"`
	OtherReports    int                `json:"other_reports"`
	OtherGroups     int                `json:"other_groups"`
}

// byName sorts what is shown by name, then id, so that an answer does not change with the database's order.
func byName(l []semanticConsumer) {
	sort.Slice(l, func(i, j int) bool {
		if l[i].Name != l[j].Name {
			return l[i].Name < l[j].Name
		}
		return l[i].ID < l[j].ID
	})
}

// semanticUsedBy is GET /semantic-models/{model_id}/used-by.
func semanticUsedBy(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok {
		return
	}
	out := semanticUsedByOut{Dashboards: []semanticConsumer{}, Reports: []semanticConsumer{}, Groups: []semanticConsumer{}}
	visible := map[int64]bool{} // folders the person sees, asked once each
	shown := func(project int64) (bool, error) {
		if v, ok := visible[project]; ok {
			return v, nil
		}
		v, err := reports.CanSee(ctx, c, project)
		visible[project] = v
		return v, err
	}
	boards, err := reports.ReadingWithDefinition(ctx, d.DB, "dashboards", "dashboard_versions", "dashboard_id", "semantic_model", m.ID)
	if err != nil {
		fail(d, w, "semantic models: the dashboards that read it", err)
		return
	}
	docs, err := reports.ReadingWithDefinition(ctx, d.DB, "reports", "report_versions", "report_id", "semantic_model", m.ID)
	if err != nil {
		fail(d, w, "semantic models: the reports that read it", err)
		return
	}
	seen := [2]map[int64]bool{{}, {}} // the dashboards and the reports whose names the person may see
	readIDs := [2]map[int64]bool{{}, {}}
	for i, one := range []struct {
		found  []reports.Read
		into   *[]semanticConsumer
		others *int
	}{{boards, &out.Dashboards, &out.OtherDashboards}, {docs, &out.Reports, &out.OtherReports}} {
		for _, o := range one.found {
			readIDs[i][o.ID] = true
			ok, err := shown(o.ProjectID)
			if err != nil {
				fail(d, w, "semantic models: who sees what reads it", err)
				return
			}
			if ok {
				seen[i][o.ID] = true
				*one.into = append(*one.into, semanticConsumer{ID: o.ID, Name: o.Name, ProjectID: o.ProjectID})
			} else {
				*one.others++
			}
		}
	}
	// the groups that send them, each once (a group may send several of them): named only when the person sees the group
	// and one of what it sends that reads the model; else counted
	type sender struct {
		group     semanticConsumer
		sendsSeen bool
	}
	senders := map[int64]*sender{}
	for i, dashboardsKind := range []bool{true, false} {
		groups, sent, err := reports.GroupsSending(ctx, d.DB, readIDs[i], dashboardsKind)
		if err != nil {
			fail(d, w, "semantic models: the groups that send them", err)
			return
		}
		for _, g := range groups {
			sd := senders[g.ID]
			if sd == nil {
				sd = &sender{group: semanticConsumer{ID: g.ID, Name: g.Name, ProjectID: g.ProjectID}}
				senders[g.ID] = sd
			}
			for _, id := range sent[g.ID] {
				sd.sendsSeen = sd.sendsSeen || seen[i][id]
			}
		}
	}
	for _, sd := range senders {
		ok, err := shown(sd.group.ProjectID)
		if err != nil {
			fail(d, w, "semantic models: who sees the groups", err)
			return
		}
		if ok && sd.sendsSeen {
			out.Groups = append(out.Groups, sd.group)
		} else {
			out.OtherGroups++
		}
	}
	byName(out.Dashboards)
	byName(out.Reports)
	byName(out.Groups)
	server.JSON(w, http.StatusOK, out)
}

// ── what publishing would change ──────────────────────────────────────────────

// semanticImpactChange is one name of a dataset that the draft no longer serves as the dataset asks it.
type semanticImpactChange struct {
	Name string `json:"name"`
	Role string `json:"role"` // attribute or measure
	// Change is `removed` (the draft has no such name: removed or renamed) or `not_additive` (the measure was rolled up by
	// the consumer and the draft's version no longer adds up).
	Change string `json:"change"`
	// RenamedTo is the name the draft gives the same column or formula, when it is certain; Closest the nearest name that
	// exists, when there is one near enough to be what was meant.
	RenamedTo string `json:"renamed_to,omitempty"`
	Closest   string `json:"closest,omitempty"`
}

type semanticImpactDataset struct {
	Name    string                 `json:"name"`
	Changes []semanticImpactChange `json:"changes"`
}

// semanticImpactConsumer is a dashboard or a report the publication would change something for, by name.
type semanticImpactConsumer struct {
	Kind      string                  `json:"kind"` // dashboard or report
	ID        int64                   `json:"id"`
	Name      string                  `json:"name"`
	ProjectID int64                   `json:"project_id"`
	Datasets  []semanticImpactDataset `json:"datasets"`
}

// semanticPublishImpactOut is the publish dialog's list: the consumers the caller may see by name and how many more there
// are. It is a preview; publishing does not wait for it and is never refused because of it.
type semanticPublishImpactOut struct {
	PublishedVersion *int64                   `json:"published_version"`
	Consumers        []semanticImpactConsumer `json:"consumers"`
	OtherDashboards  int                      `json:"other_dashboards"`
	OtherReports     int                      `json:"other_reports"`
	// AdditivityChecked is false when the engine could not say whether the draft's measures still add up (it did not
	// answer, or the draft has errors): the removed names are listed all the same.
	AdditivityChecked bool `json:"additivity_checked"`
}

// shapeOf is the names a model offers to ask, and what each is made of (to tell a rename from a removal).
type shapeOf struct {
	attributes map[string]attributeShape
	measures   map[string]string // name → its expression
	// measureJSON is each measure as written: one that is equal in two versions, and whose neighbours are, adds up as it did
	measureJSON map[string]string
}

type attributeShape struct {
	dates bool
	made  string // table, column and expression: what it is, apart from its name
}

func shapeFrom(content string) (*shapeOf, bool) {
	var o struct {
		Attributes []struct {
			Name       string `json:"name"`
			Table      string `json:"table"`
			Column     string `json:"column"`
			Expression string `json:"expression"`
			Dates      bool   `json:"dates"`
		} `json:"attributes"`
		Measures []json.RawMessage `json:"measures"`
	}
	if json.Unmarshal([]byte(content), &o) != nil {
		return nil, false
	}
	s := &shapeOf{attributes: map[string]attributeShape{}, measures: map[string]string{}, measureJSON: map[string]string{}}
	for _, a := range o.Attributes {
		s.attributes[a.Name] = attributeShape{dates: a.Dates, made: a.Table + "\x00" + a.Column + "\x00" + a.Expression}
	}
	for _, raw := range o.Measures {
		var m struct {
			Name       string `json:"name"`
			Expression string `json:"expression"`
		}
		if json.Unmarshal(raw, &m) != nil {
			return nil, false
		}
		s.measures[m.Name] = m.Expression
		s.measureJSON[m.Name] = string(raw)
	}
	return s, true
}

// measuresChanged says whether a measure the published version has is not as it was in the draft (gone or written
// otherwise): only then can what adds up have changed. Measures only added change nothing for what already reads.
func measuresChanged(before, after *shapeOf) bool {
	for n, was := range before.measureJSON {
		if now, ok := after.measureJSON[n]; !ok || now != was {
			return true
		}
	}
	return false
}

// hasAttribute: a name of an attribute, or a date level of one with dates.
func (s *shapeOf) hasAttribute(name string) bool {
	if _, ok := s.attributes[name]; ok {
		return true
	}
	if base, level, cut := strings.Cut(name, "."); cut {
		if a, ok := s.attributes[base]; ok && a.dates {
			for _, l := range semanticmodels.DateLevels {
				if l == level {
					return true
				}
			}
		}
	}
	return false
}

// attributeNames are the names a question may use for an attribute, date levels included (as CheckDataset's).
func (s *shapeOf) attributeNames() []string {
	out := make([]string, 0, len(s.attributes))
	for n, a := range s.attributes {
		out = append(out, n)
		if a.dates {
			for _, l := range semanticmodels.DateLevels {
				out = append(out, n+"."+l)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (s *shapeOf) measureNames() []string {
	out := make([]string, 0, len(s.measures))
	for n := range s.measures {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// renamedTo is the name `after` gives what `before` called `name`, when the two are the same thing under another name (a
// column or a formula that the published version has under `name`, and the draft has only under one other name).
func renamedTo(before, after *shapeOf, name, role string) string {
	found := ""
	if role == "measure" {
		expr := before.measures[name]
		for n, e := range after.measures {
			if _, existed := before.measures[n]; !existed && e == expr {
				if found != "" {
					return "" // two candidates: not certain
				}
				found = n
			}
		}
		return found
	}
	base, level, cut := strings.Cut(name, ".")
	made := before.attributes[base].made
	for n, a := range after.attributes {
		if _, existed := before.attributes[n]; !existed && a.made == made {
			if found != "" {
				return ""
			}
			found = n
		}
	}
	if found != "" && cut {
		// a level is only the new name's if the new attribute has dates
		if !after.attributes[found].dates {
			return ""
		}
		found += "." + level
	}
	return found
}

// aggregateCall matches the start of a call of a function that rolls rows up or compares a row with the rest (the
// reports' AGGREGATES, with PERCENT and RUNNING).
var aggregateCall = regexp.MustCompile(`(?i)\b(sum|avg|min|max|count|countdistinct|first|last|sumif|countif|percent|running)\s*\(`)

// closeOf is the index of the parenthesis that closes the one at `open`, ignoring what is in a [name] (a doubled ] is a
// ] of the name) or in quotes; -1 when it is not closed.
func closeOf(x string, open int) int {
	depth := 0
	for i := open; i < len(x); i++ {
		switch x[i] {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		case '[':
			for i++; i < len(x); i++ {
				if x[i] == ']' {
					if i+1 < len(x) && x[i+1] == ']' {
						i++
						continue
					}
					break
				}
			}
		case '"', '\'':
			q := x[i]
			for i++; i < len(x) && x[i] != q; i++ {
			}
		}
	}
	return -1
}

// rollsUpText says whether one of the references is inside the argument of an aggregate call, at any of its occurrences.
func rollsUpText(x string, needles []string) bool {
	calls := aggregateCall.FindAllStringIndex(x, -1)
	if len(calls) == 0 {
		return false
	}
	type span struct{ from, to int }
	var spans []span
	for _, loc := range calls {
		open := loc[1] - 1
		if end := closeOf(x, open); end > 0 {
			spans = append(spans, span{open, end})
		} else {
			spans = append(spans, span{open, len(x)})
		}
	}
	for _, needle := range needles {
		for from := 0; ; {
			i := strings.Index(x[from:], needle)
			if i < 0 {
				break
			}
			at := from + i
			for _, sp := range spans {
				if at > sp.from && at < sp.to {
					return true
				}
			}
			from = at + len(needle)
		}
	}
	return false
}

// ref is how an expression names a column.
func ref(name string) string { return "[" + strings.ReplaceAll(name, "]", "]]") + "]" }

// rollsUp says whether an expression of the consumer, outside its datasets, rolls the column (or a calculated field made of
// it) up: an aggregate call around a reference to it, at any occurrence. It reads text, as the person wrote it; an
// element that names another dataset is not read for this one. A consumer it names without rolling the column up is a false
// alarm for the publisher, never a missed one in the ways a report writes an aggregate.
func rollsUp(def any, dataset string, names []string) bool {
	needles := make([]string, len(names))
	for i, n := range names {
		needles[i] = ref(n)
	}
	var walk func(v any, top bool, of string) bool
	walk = func(v any, top bool, of string) bool {
		switch x := v.(type) {
		case string:
			if of == "" || of == dataset {
				return rollsUpText(x, needles)
			}
		case []any:
			for _, e := range x {
				if walk(e, false, of) {
					return true
				}
			}
		case map[string]any:
			if ds, ok := x["dataset"].(string); ok {
				of = ds
			}
			for k, e := range x {
				if top && k == "datasets" {
					continue
				}
				if walk(e, false, of) {
					return true
				}
			}
		}
		return false
	}
	return walk(def, true, "")
}

// semanticDatasetUse is what one dataset of a consumer asks of the model.
type semanticDatasetUse struct {
	name       string
	attributes []string // asked or filtered by (once each)
	measures   []string
	reagg      map[string]bool   // the measures its fields say may be rolled up
	calculated map[string]string // its calculated fields: name → expression
}

// plain turns what pyjson read into maps and lists, with the numbers as they are.
func plain(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		m := make(map[string]any, len(x))
		for _, kv := range x {
			m[kv.Key] = plain(kv.Value)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = plain(e)
		}
		return out
	}
	return v
}

func isInt(v any, n int64) bool {
	switch x := v.(type) {
	case int64:
		return x == n
	case float64:
		return x == float64(n)
	}
	return false
}

// reachers are the names a column goes by in a dataset's expressions: its own, and those of the calculated fields that
// are made of it, and of those in turn (a field made of a field; the chain is read up to a limit).
func (u semanticDatasetUse) reachers(name string) []string {
	out := []string{name}
	in := map[string]bool{name: true}
	for round := 0; round < 10; round++ {
		grew := false
		for c, expr := range u.calculated {
			if in[c] {
				continue
			}
			for _, n := range out {
				if strings.Contains(expr, ref(n)) {
					in[c] = true
					out = append(out, c)
					grew = true
					break
				}
			}
		}
		if !grew || len(out) > 200 {
			break
		}
	}
	return out
}

// datasetsOn reads the datasets of a definition whose source is the model.
func datasetsOn(def map[string]any, model int64) []semanticDatasetUse {
	var out []semanticDatasetUse
	list, _ := def["datasets"].([]any)
	for _, raw := range list {
		ds, _ := raw.(map[string]any)
		src, _ := ds["source"].(map[string]any)
		if src["kind"] != "semantic_model" || !isInt(src["model_id"], model) {
			continue
		}
		use := semanticDatasetUse{reagg: map[string]bool{}, calculated: map[string]string{}}
		use.name, _ = ds["name"].(string)
		seen := map[string]bool{}
		add := func(into *[]string, v any) {
			if n, ok := v.(string); ok && !seen[n] {
				seen[n] = true
				*into = append(*into, n)
			}
		}
		for _, a := range list2(src["attributes"]) {
			add(&use.attributes, a)
		}
		for _, f := range list2(src["filters"]) {
			if fo, ok := f.(map[string]any); ok {
				add(&use.attributes, fo["attribute"])
			}
		}
		for _, m := range list2(src["measures"]) {
			add(&use.measures, m)
		}
		// a sort by names a column the dataset asks: it is already there
		for _, f := range list2(ds["fields"]) {
			fo, _ := f.(map[string]any)
			mo, _ := fo["model"].(map[string]any)
			if n, _ := fo["name"].(string); mo["role"] == "measure" && mo["reagg"] != nil {
				use.reagg[n] = true
			}
		}
		for _, c := range list2(ds["calculated"]) {
			co, _ := c.(map[string]any)
			n, _ := co["name"].(string)
			e, _ := co["expr"].(string)
			if n != "" {
				use.calculated[n] = e
			}
		}
		out = append(out, use)
	}
	return out
}

func list2(v any) []any {
	l, _ := v.([]any)
	return l
}

// consumerKinds are the two kinds of object that read a model, with the tables Reading reads.
var consumerKinds = []struct {
	kind, table, versions, fk string
}{{"dashboard", "dashboards", "dashboard_versions", "dashboard_id"}, {"report", "reports", "report_versions", "report_id"}}

// semanticPublishImpact is GET /semantic-models/{model_id}/publish-impact: the dashboards and reports that would find
// something changed if the draft were published now. A dataset is affected when it asks (or filters by) an attribute or a
// measure the draft no longer has, or asks a measure the draft no longer adds up that the consumer rolls up. It writes
// nothing and decides nothing: the publication goes on as it did.
func semanticPublishImpact(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "model_id")
	if !ok {
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	m, ok := semanticVisible(d, w, r, c, ids[0])
	if !ok || !scEnsure(d, w, ctx, c, m.ProjectID, perm.Edit) {
		return
	}
	out := semanticPublishImpactOut{PublishedVersion: m.PublishedVersion, Consumers: []semanticImpactConsumer{}}
	if m.PublishedVersion == nil {
		server.JSON(w, http.StatusOK, out) // nothing is read yet: nobody to tell
		return
	}
	v, err := semanticmodels.GetVersion(ctx, d.DB, m.ID, *m.PublishedVersion)
	if err != nil {
		fail(d, w, "semantic models: the published version", err)
		return
	}
	if v == nil {
		server.JSON(w, http.StatusOK, out)
		return
	}
	before, okBefore := shapeFrom(v.Content)
	after, okAfter := shapeFrom(m.Draft)
	if !okBefore || !okAfter {
		server.JSON(w, http.StatusOK, out)
		return
	}
	type found struct {
		kind     string
		object   reports.Report
		datasets []semanticDatasetUse
		def      map[string]any
	}
	var all []found
	for _, k := range consumerKinds {
		objects, err := reports.ReadingWithDefinition(ctx, d.DB, k.table, k.versions, k.fk, "semantic_model", m.ID)
		if err != nil {
			fail(d, w, "semantic models: what reads it", err)
			return
		}
		for _, o := range objects {
			def, _ := plain(o.Definition).(map[string]any)
			if uses := datasetsOn(def, m.ID); len(uses) > 0 {
				all = append(all, found{k.kind, o.Report, uses, def})
			}
		}
	}
	// per dataset, the measures it rolls up that the draft still has: whether they still add up is the engine's to say
	type key struct {
		consumer int
		dataset  string
		measure  string
	}
	rolled := map[key]bool{}
	wanted := map[string]bool{}
	for i, f := range all {
		for _, ds := range f.datasets {
			for _, n := range ds.measures {
				if _, exists := after.measures[n]; exists && ds.reagg[n] && rollsUp(f.def, ds.name, ds.reachers(n)) {
					rolled[key{i, ds.name, n}] = true
					wanted[n] = true
				}
			}
		}
	}
	nowAdds := map[string]bool{}
	described := false
	out.AdditivityChecked = true
	// measures the published version had and the draft has as they were cannot add up differently: the engine is asked
	// only when one changed (a measure only added changes nothing for what already reads)
	if len(wanted) > 0 && measuresChanged(before, after) {
		names := make([]string, 0, len(wanted))
		for n := range wanted {
			names = append(names, n)
		}
		sort.Strings(names)
		cols, err := d.describeDraft(ctx, c, m, names)
		if err != nil {
			out.AdditivityChecked = false
			// what the draft or the engine says is the person's to read; anything else is ours
			var invalid *semanticmodels.Invalid
			var gaps *semanticmodels.GapsError
			var refusal *semanticRefusal
			var refused *semanticmodels.Refusal
			if !errors.As(err, &invalid) && !errors.As(err, &gaps) && !errors.As(err, &refusal) && !errors.As(err, &refused) &&
				!errors.Is(err, context.Canceled) {
				d.Log.Error("semantic models: the publish impact could not describe the draft", "model", m.ID, "err", err)
			}
		}
		described = err == nil
		for _, col := range cols {
			if col.Role == "measure" && col.Reagg != "" {
				nowAdds[col.Name] = true
			}
		}
	}
	for i, f := range all {
		var datasets []semanticImpactDataset
		for _, ds := range f.datasets {
			var changes []semanticImpactChange
			for _, n := range ds.attributes {
				if before.hasAttribute(n) && !after.hasAttribute(n) {
					changes = append(changes, semanticImpactChange{Name: n, Role: "attribute", Change: "removed",
						RenamedTo: renamedTo(before, after, n, "attribute"), Closest: semanticmodels.Closest(n, after.attributeNames())})
				}
			}
			for _, n := range ds.measures {
				if _, was := before.measures[n]; was && !hasMeasure(after, n) {
					changes = append(changes, semanticImpactChange{Name: n, Role: "measure", Change: "removed",
						RenamedTo: renamedTo(before, after, n, "measure"), Closest: semanticmodels.Closest(n, after.measureNames())})
				} else if rolled[key{i, ds.name, n}] && described && !nowAdds[n] {
					changes = append(changes, semanticImpactChange{Name: n, Role: "measure", Change: "not_additive"})
				}
			}
			if len(changes) > 0 {
				datasets = append(datasets, semanticImpactDataset{Name: ds.name, Changes: changes})
			}
		}
		if len(datasets) == 0 {
			continue
		}
		visible, err := reports.CanSee(ctx, c, f.object.ProjectID)
		if err != nil {
			fail(d, w, "semantic models: who sees what reads it", err)
			return
		}
		switch {
		case visible:
			out.Consumers = append(out.Consumers, semanticImpactConsumer{Kind: f.kind, ID: f.object.ID, Name: f.object.Name,
				ProjectID: f.object.ProjectID, Datasets: datasets})
		case f.kind == "dashboard":
			out.OtherDashboards++
		default:
			out.OtherReports++
		}
	}
	sort.Slice(out.Consumers, func(i, j int) bool {
		a, b := out.Consumers[i], out.Consumers[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Kind+fmt.Sprint(a.ID) < b.Kind+fmt.Sprint(b.ID)
	})
	server.JSON(w, http.StatusOK, out)
}

func hasMeasure(s *shapeOf, name string) bool {
	_, ok := s.measures[name]
	return ok
}

// describeDraft is the engine's describe of the DRAFT's measures, with the caller's own authority over the tables and no
// data read: it says which of them still add up.
func (d *Deps) describeDraft(ctx context.Context, c *perm.Checker, m *semanticmodels.Model, measures []string) ([]semanticmodels.Column, error) {
	env := semanticmodels.Env{Q: d.DB, Reader: c,
		Publisher: func(ctx context.Context, m *semanticmodels.Model) (*perm.Checker, string, error) {
			return semanticPublisher(ctx, d, m)
		},
		Engine: func(ctx context.Context, def *semanticmodels.Definition) (string, error) {
			return d.semanticEngineName(ctx, c, def)
		}}
	prepared, err := semanticmodels.PrepareAsk(ctx, env, m, semanticmodels.Ask{Draft: true, Authority: c, Tables: true,
		Question: semanticmodels.Question{Measures: measures},
		Asker: func(*semanticmodels.Prepared) (map[string]any, error) {
			return map[string]any{"login": "", "email": "", "groups": []string{}}, nil
		}})
	if err != nil {
		return nil, err
	}
	raw, err := d.semanticEngineCall(ctx, "/semantic/describe", prepared.Payload, prepared.Restricted)
	if err != nil {
		return nil, err
	}
	described, err := semanticmodels.ParseDescribed(raw)
	if err != nil {
		return nil, err
	}
	return described.Columns, nil
}
