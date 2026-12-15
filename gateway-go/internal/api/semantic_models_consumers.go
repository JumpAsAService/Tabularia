package api

// Who reads a semantic model (docs/specs/semantic-model-consumers.md, «Lineage and who uses a model», piece 11): the
// dashboards and reports with a dataset on it and the flow groups that send them («Used by»), and what publishing the
// draft would change for them (the publish dialog's list). Both are built on `Reading` / `GroupsReading`, which see a model
// dataset like any other source since `semantic_model` is in `reports.PointsTo`. An object is named only to whoever may see
// its folder; the others are counted, as the 409 of a datasource does.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dashboards"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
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
	shown := func(project int64) (bool, error) { return reports.CanSee(ctx, c, project) }
	boards, err := dashboards.Reading(ctx, d.DB, "semantic_model", m.ID)
	if err != nil {
		fail(d, w, "semantic models: the dashboards that read it", err)
		return
	}
	docs, err := reports.ReportsReading(ctx, d.DB, "semantic_model", m.ID)
	if err != nil {
		fail(d, w, "semantic models: the reports that read it", err)
		return
	}
	for _, one := range []struct {
		found  []reports.Report
		into   *[]semanticConsumer
		others *int
	}{{boards, &out.Dashboards, &out.OtherDashboards}, {docs, &out.Reports, &out.OtherReports}} {
		for _, o := range one.found {
			ok, err := shown(o.ProjectID)
			if err != nil {
				fail(d, w, "semantic models: who sees what reads it", err)
				return
			}
			if ok {
				*one.into = append(*one.into, semanticConsumer{ID: o.ID, Name: o.Name, ProjectID: o.ProjectID})
			} else {
				*one.others++
			}
		}
	}
	// the groups that send them, each once (a group may send several of them)
	groups := map[int64]semanticConsumer{}
	boardGroups, err := dashboards.GroupsReading(ctx, d.DB, "semantic_model", m.ID)
	if err != nil {
		fail(d, w, "semantic models: the groups that send the dashboards", err)
		return
	}
	for _, g := range boardGroups {
		groups[g.Group.ID] = semanticConsumer{ID: g.Group.ID, Name: g.Group.Name, ProjectID: g.Group.ProjectID}
	}
	docGroups, err := reports.GroupsReading(ctx, d.DB, "semantic_model", m.ID)
	if err != nil {
		fail(d, w, "semantic models: the groups that send the reports", err)
		return
	}
	for _, g := range docGroups {
		groups[g.Group.ID] = semanticConsumer{ID: g.Group.ID, Name: g.Group.Name, ProjectID: g.Group.ProjectID}
	}
	for _, g := range groups {
		ok, err := shown(g.ProjectID)
		if err != nil {
			fail(d, w, "semantic models: who sees the groups", err)
			return
		}
		if ok {
			out.Groups = append(out.Groups, g)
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
	// measuresJSON is the measures as written: equal in two versions, nothing about what adds up can have changed
	measuresJSON string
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
		Measures []struct {
			Name       string `json:"name"`
			Expression string `json:"expression"`
		} `json:"measures"`
	}
	var raw struct {
		Measures json.RawMessage `json:"measures"`
	}
	_ = json.Unmarshal([]byte(content), &raw)
	if json.Unmarshal([]byte(content), &o) != nil {
		return nil, false
	}
	s := &shapeOf{attributes: map[string]attributeShape{}, measures: map[string]string{}, measuresJSON: string(raw.Measures)}
	for _, a := range o.Attributes {
		s.attributes[a.Name] = attributeShape{dates: a.Dates, made: a.Table + "\x00" + a.Column + "\x00" + a.Expression}
	}
	for _, m := range o.Measures {
		s.measures[m.Name] = m.Expression
	}
	return s, true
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

func (s *shapeOf) attributeNames() []string {
	out := make([]string, 0, len(s.attributes))
	for n := range s.attributes {
		out = append(out, n)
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
		found += "." + level
	}
	return found
}

// aggregateCall matches a call of a function that rolls rows up.
var aggregateCall = regexp.MustCompile(`(?i)\b(sum|avg|average|mean|min|max|median|count\w*|stdev\w*|var\w*|first|last|mode|percentile\w*)\s*\(`)

// rollsUp says whether an expression anywhere in a consumer's definition (outside its datasets) rolls the column up: an
// aggregate call before `[name]`. It reads text, as the person wrote it; a consumer it names without rolling the column up
// is a false alarm for the publisher, never a missed one in the ways a report writes an aggregate.
func rollsUp(def any, name string) bool {
	needle := "[" + strings.ReplaceAll(name, "]", "]]") + "]"
	var walk func(v any, top bool) bool
	walk = func(v any, top bool) bool {
		switch x := v.(type) {
		case string:
			if i := strings.Index(x, needle); i >= 0 {
				for _, loc := range aggregateCall.FindAllStringIndex(x, -1) {
					if loc[1] <= i {
						return true
					}
				}
			}
		case []any:
			for _, e := range x {
				if walk(e, false) {
					return true
				}
			}
		case map[string]any:
			for k, e := range x {
				if top && k == "datasets" {
					continue
				}
				if walk(e, false) {
					return true
				}
			}
		}
		return false
	}
	return walk(def, true)
}

// semanticDatasetUse is what one dataset of a consumer asks of the model.
type semanticDatasetUse struct {
	name       string
	attributes []string // asked, filtered by or sorted by (once each)
	measures   []string
	reagg      map[string]bool // the measures its fields say may be rolled up
}

// datasetsOn reads the datasets of a definition whose source is the model.
func datasetsOn(def map[string]any, model int64) []semanticDatasetUse {
	var out []semanticDatasetUse
	list, _ := def["datasets"].([]any)
	for _, raw := range list {
		ds, _ := raw.(map[string]any)
		src, _ := ds["source"].(map[string]any)
		if src["kind"] != "semantic_model" {
			continue
		}
		if id, ok := src["model_id"].(float64); !ok || int64(id) != model {
			continue
		}
		use := semanticDatasetUse{reagg: map[string]bool{}}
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
		objects, err := reports.Reading(ctx, d.DB, k.table, k.versions, k.fk, "semantic_model", m.ID)
		if err != nil {
			fail(d, w, "semantic models: what reads it", err)
			return
		}
		for _, o := range objects {
			var content string
			err := d.DB.QueryRow(ctx, fmt.Sprintf(`SELECT v.content FROM %s o JOIN %s v ON o.id = v.%s AND o.current_version = v.version
				WHERE o.id = $1`, k.table, k.versions, k.fk), o.ID).Scan(&content)
			if err == pgx.ErrNoRows {
				continue
			} else if err != nil {
				fail(d, w, "semantic models: a consumer's definition", err)
				return
			}
			var def map[string]any
			if json.Unmarshal([]byte(content), &def) != nil {
				continue
			}
			if uses := datasetsOn(def, m.ID); len(uses) > 0 {
				all = append(all, found{k.kind, o, uses, def})
			}
		}
	}
	// the measures a consumer rolls up that the draft still has: whether they still add up is the engine's to say
	still := map[string]bool{}
	for _, f := range all {
		for _, ds := range f.datasets {
			for _, n := range ds.measures {
				if _, exists := after.measures[n]; exists && ds.reagg[n] && rollsUp(f.def, n) {
					still[n] = true
				}
			}
		}
	}
	nowAdds := map[string]bool{}
	described := false
	out.AdditivityChecked = true
	// measures written as they were cannot add up differently: the engine is asked only when they changed
	if len(still) > 0 && before.measuresJSON != after.measuresJSON {
		wanted := make([]string, 0, len(still))
		for n := range still {
			wanted = append(wanted, n)
		}
		sort.Strings(wanted)
		cols, err := d.describeDraft(ctx, c, m, wanted)
		if err != nil {
			out.AdditivityChecked = false
		}
		described = err == nil
		for _, col := range cols {
			if col.Role == "measure" && col.Reagg != "" {
				nowAdds[col.Name] = true
			}
		}
	}
	for _, f := range all {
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
				} else if still[n] && out.AdditivityChecked && described && !nowAdds[n] {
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

func hasMeasure(s *shapeOf, name string) bool {
	_, ok := s.measures[name]
	return ok
}
