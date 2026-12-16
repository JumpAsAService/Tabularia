package dashboards

// A click on a tile whose dataset asks a semantic model (docs/specs/semantic-model-consumers.md, «Filters, parameters and
// clicks»). The rows of such a tile are not cut by the engine: a measure is right only at the grain and the filters it was asked
// at (a ratio, a distinct count, PERCENT), so the click becomes a filter of the model's question, `attribute in values` (`is_null`
// for the empty group), added to every other tile whose dataset reads the same model, whatever its grain. Each such tile reads a
// dataset of its own, the question asked again with the filters of the clicks that touch it; the tile clicked keeps its dataset
// and its bars. The browser still sends a tile's id and values: the attribute is the one the saved definition says.

import (
	"context"
	"crypto/sha1" //nolint:gosec // a name, not a secret
	"encoding/hex"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pystr"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
)

// a field written by itself, `[Regione]` or `=[Data ordine.year]`; a `]` in a name is written twice
var plainFieldText = regexp.MustCompile(`^\s*=?\s*\[((?:[^\]]|\]\])+)\]\s*$`)

func plainFieldName(expr any) (string, bool) {
	s, ok := expr.(string)
	if !ok {
		return "", false
	}
	m := plainFieldText.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return strings.ReplaceAll(m[1], "]]", "]"), true
}

// tileDataset is the dataset a tile reads as its own rows: the one it names, or the dashboard's only one.
func tileDataset(def pyjson.Object, tile pyjson.Object) string {
	if s, ok := get(tile, "dataset").(string); ok && s != "" {
		return s
	}
	if ds := list(get(def, "datasets")); len(ds) == 1 {
		return pystr.Str(get(objOf(ds[0]), "name"))
	}
	return ""
}

// readsData says whether an item reads its dataset at all: a table, a chart, a KPI, a text that is an expression, or one whose
// condition reads it. A static text, an image and a line read nothing, whatever dataset the dashboard has.
func readsData(item pyjson.Object) bool {
	switch get(item, "type") {
	case "chart", "table", "kpi":
		return true
	case "text":
		if v, ok := get(item, "value").(string); ok && strings.HasPrefix(v, "=") {
			return true
		}
		if s, ok := get(item, "dataset").(string); ok && s != "" {
			return true
		}
	}
	return pystr.Truthy(get(item, "visible"))
}

func datasetNamed(def pyjson.Object, name string) (pyjson.Object, bool) {
	for _, d := range list(get(def, "datasets")) {
		if o := objOf(d); get(o, "name") == name {
			return o, true
		}
	}
	return nil, false
}

// modelOf is the model a dataset asks, when it asks one.
func modelOf(ds pyjson.Object) (int64, bool) {
	src := objOf(get(ds, "source"))
	if get(src, "kind") != "semantic_model" {
		return 0, false
	}
	n, ok := pystr.Number(get(src, "model_id"))
	return int64(n), ok && n > 0
}

// levelExpressions are what a click on a side of a tile chooses values of, from the outermost.
func levelExpressions(tile pyjson.Object, on string) []any {
	switch get(tile, "type") {
	case "chart":
		if on != "rows" || !pystr.Truthy(get(tile, "category")) {
			return nil
		}
		out := []any{get(tile, "category")}
		if pystr.Truthy(get(tile, "split_by")) {
			out = append(out, get(tile, "split_by"))
		}
		return out
	case "table":
		if on == "rows" {
			var out []any
			for _, g := range list(get(tile, "groups")) {
				out = append(out, get(objOf(g), "by"))
			}
			return out
		}
		switch by := get(objOf(get(tile, "matrix")), "columns_by").(type) {
		case []any:
			return by
		case string:
			return []any{by}
		}
	}
	return nil
}

// modelLevel is what one level of a click names in the model: an attribute of the dataset, and its type.
type modelLevel struct{ Attribute, Type string }

// modelLevels says, for a tile and a side, whether the tile reads a dataset that asks a model (`isModel`) and, if it does,
// the attribute each of its levels is. `ok` is false when a level is not one: an expression has no attribute to filter by.
func modelLevels(def pyjson.Object, tile pyjson.Object, on string) (levels []modelLevel, model int64, isModel, ok bool) {
	ds, found := datasetNamed(def, tileDataset(def, tile))
	if !found {
		return nil, 0, false, false
	}
	model, isModel = modelOf(ds)
	if !isModel {
		return nil, 0, false, false
	}
	exprs := levelExpressions(tile, on)
	for _, e := range exprs {
		name, plain := plainFieldName(e)
		typ, attribute := "", false
		for _, f := range list(get(ds, "fields")) {
			fo := objOf(f)
			if get(fo, "name") == name && get(objOf(get(fo, "model")), "role") == "attribute" {
				typ, attribute = pystr.Str(get(fo, "type")), true
			}
		}
		if !plain || !attribute {
			return nil, model, true, false
		}
		levels = append(levels, modelLevel{Attribute: name, Type: typ})
	}
	return levels, model, true, len(levels) > 0
}

// pathOf is a click's value as the levels it names.
func pathOf(v any) []any {
	if p, ok := v.([]any); ok {
		return p
	}
	return []any{v}
}

func valueKey(v any) string {
	text, _ := pyjson.Dumps(v, pyjson.Options{Compact: true})
	return text
}

// checkModelValues is what a click on a model's tile must be, beyond what any click must: the values chosen go together in
// every combination of the levels (the model's filters are ANDed: `a in (…) AND b in (…)` says nothing else), and the empty
// group is chosen alone at its level (a filter takes no «or empty»).
func checkModelValues(tileID string, values []any) error {
	var depth int
	seen := map[string]bool{}
	var levels []map[string]bool
	var empty []bool
	for i, v := range values {
		path := pathOf(v)
		if i == 0 {
			depth = len(path)
			levels = make([]map[string]bool, depth)
			empty = make([]bool, depth)
			for k := range levels {
				levels[k] = map[string]bool{}
			}
		}
		if len(path) != depth {
			return refuse(422, "The click on «%s»: on a model, the values chosen are all of the same level", tileID)
		}
		seen[valueKey(path)] = true
		for k, x := range path {
			levels[k][valueKey(x)] = true
			if x == nil {
				empty[k] = true
			}
		}
	}
	grid := 1
	for k, l := range levels {
		if empty[k] && len(l) > 1 {
			return refuse(422, "The click on «%s»: on a model the empty group can be chosen only alone", tileID)
		}
		grid *= len(l)
	}
	if len(seen) != grid {
		return refuse(422, "The click on «%s»: on a model, the values chosen must go together in every combination of the levels: "+
			"choose them one level at a time", tileID)
	}
	return nil
}

// a date, or a date and a time (a space or a T between, seconds and up to six decimals optional), then a zone:
// 1 the date, 2 the time of day («10:30:00.5») or nothing, 3 the zone or nothing
var isoMoment = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2})(?:[T ](\d{2}:\d{2}(?::\d{2}(?:\.\d{1,6})?)?)(Z|[+-]\d{2}:\d{2})?)?$`)

func zeroTime(t string) bool { return strings.Trim(t, "0:.") == "" }

// clickLevel is what a click chooses at one level: the attribute, and the values of it, or the empty group alone.
type clickLevel struct {
	Attribute, Type string
	Values          []any
	Empty           bool
}

// ModelClick is a click as a filter of its model's question.
type ModelClick struct {
	Tile, On string
	// Dataset is the dataset the tile reads, the one the click is judged on
	Dataset string
	Model   int64
	Levels  []clickLevel
	// Nothing: no value of the click is one the attribute can hold or one that is there, so it filters nothing and the engine
	// finds nothing chosen: it counts for nothing (but it is still said to be a click on a model: the engine never filters rows by it)
	Nothing bool
}

// Attributes are the attribute of each level chosen.
func (c *ModelClick) Attributes() []string {
	out := make([]string, 0, len(c.Levels))
	for _, l := range c.Levels {
		out = append(out, l.Attribute)
	}
	return out
}

// Filters are the question's filters the click makes: `attribute in values`, `is_null` for the empty group.
func (c *ModelClick) Filters() []any {
	if c.Nothing {
		return nil
	}
	var out []any
	for _, l := range c.Levels {
		if l.Empty {
			out = append(out, pyjson.Object{{Key: "attribute", Value: l.Attribute}, {Key: "op", Value: "is_null"}})
		} else {
			out = append(out, pyjson.Object{{Key: "attribute", Value: l.Attribute}, {Key: "op", Value: "in"}, {Key: "value", Value: l.Values}})
		}
	}
	return out
}

func (c *ModelClick) key() string { return c.Tile + "." + c.On }

// coerce is a value a click gave as the model's attribute holds it: an address has only texts, a chart its raw keys. A value that
// is not one the attribute can hold names nothing, and is left out, as one that is no longer there is.
func coerce(typ string, v any) (any, bool) { return coerceIn(typ, v, nil) }

// reportZone is the zone a dashboard's date-times are shown in: its `timezone`, UTC when it says none or one that is not known (the
// engine reads it the same way). The model's date-times are UTC; a click's keys are the ones the tile shows.
func reportZone(def pyjson.Object) *time.Location {
	name := strings.TrimSpace(pystr.Str(get(def, "timezone")))
	if name == "" || name == "UTC" {
		return nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil || loc == time.UTC {
		return nil
	}
	return loc
}

// utcMoments are a date-time key as the model holds it: the tile shows it in the dashboard's zone (a key without a zone is that
// local time; one with a zone is an instant, whatever zone it says), the model compares it in UTC. Nil zone: nothing to convert.
// The hour that a clock change repeats (Europe/Rome, 2024-10-27 02:30) is two instants: both are returned, since the key does not
// say which one it was. An hour that does not exist is the one Go reads it as. The text is the engine's own (`isoformat`): the
// fraction, in microseconds, only when there is one.
func utcMoments(date, clock, zone string, loc *time.Location) ([]string, bool) {
	if loc == nil && zone == "" {
		if clock == "" {
			return []string{date}, true
		}
		return []string{date + "T" + clock}, true
	}
	if clock == "" {
		clock = "00:00:00"
	}
	if strings.Count(clock, ":") == 1 {
		clock += ":00"
	}
	var instants []time.Time
	if zone != "" {
		at, err := time.Parse("2006-01-02T15:04:05.999999999Z07:00", date+"T"+clock+zone)
		if err != nil {
			return nil, false
		}
		instants = []time.Time{at}
	} else {
		at, err := time.ParseInLocation("2006-01-02T15:04:05.999999999", date+"T"+clock, loc)
		if err != nil {
			return nil, false
		}
		instants = []time.Time{at}
		// the other reading of the same wall clock, when the zone had another offset a day before or after
		wall := time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), at.Nanosecond(), time.UTC)
		for _, day := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
			_, offset := at.Add(day).Zone()
			other := wall.Add(-time.Duration(offset) * time.Second)
			if _, now := other.In(loc).Zone(); now == offset && !other.Equal(at) && !hasInstant(instants, other) {
				instants = append(instants, other)
			}
		}
	}
	sort.Slice(instants, func(a, b int) bool { return instants[a].Before(instants[b]) })
	out := make([]string, 0, len(instants))
	for _, at := range instants {
		utc := at.UTC()
		layout := "2006-01-02T15:04:05"
		if utc.Nanosecond()/1000 != 0 {
			layout += ".000000"
		}
		out = append(out, utc.Format(layout))
	}
	return out, true
}

func hasInstant(l []time.Time, t time.Time) bool {
	for _, x := range l {
		if x.Equal(t) {
			return true
		}
	}
	return false
}

// coerceIn is `coerce` for a dashboard whose date-times are shown in `loc` (nil: UTC).
func coerceIn(typ string, v any, loc *time.Location) (any, bool) {
	all, ok := coerceAllIn(typ, v, loc)
	if !ok {
		return nil, false
	}
	return all[0], true
}

// coerceAllIn is `coerceIn` with every value the key can mean: one, but for a date-time in the hour a clock change repeats.
func coerceAllIn(typ string, v any, loc *time.Location) ([]any, bool) {
	if typ == "datetime" {
		if text, isText := v.(string); isText {
			if m := isoMoment.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
				if _, err := time.Parse("2006-01-02", m[1]); err == nil {
					if outs, ok := utcMoments(m[1], m[2], m[3], loc); ok {
						all := make([]any, len(outs))
						for i, o := range outs {
							all[i] = o
						}
						return all, true
					}
				}
			}
		}
		return nil, false
	}
	one, ok := coerceOne(typ, v)
	if !ok {
		return nil, false
	}
	return []any{one}, true
}

func coerceOne(typ string, v any) (any, bool) {
	text, isText := v.(string)
	switch typ {
	case "integer":
		switch x := v.(type) {
		case int64:
			return x, true
		case float64:
			if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
				return int64(x), true
			}
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
				return n, true
			}
		}
	case "float":
		switch x := v.(type) {
		case int64:
			return float64(x), true
		case float64:
			if !math.IsInf(x, 0) && !math.IsNaN(x) {
				return x, true
			}
		case string:
			if n, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
				return n, true
			}
		}
	case "boolean":
		switch x := v.(type) {
		case bool:
			return x, true
		case string:
			if x == "true" || x == "false" {
				return x == "true", true
			}
		}
	case "date":
		if isText {
			if m := isoMoment.FindStringSubmatch(strings.TrimSpace(text)); m != nil && (m[2] == "" || zeroTime(m[2])) {
				if _, err := time.Parse("2006-01-02", m[1]); err == nil {
					return m[1], true
				}
			}
		}
	default: // a text
		if isText && !strings.ContainsRune(text, 0) {
			return text, true
		}
	}
	return nil, false
}

// ModelClicks are the clicks of a request that are on a tile of a model's dataset whose levels are attributes (those CheckedClicks let
// through). One whose values none is one the attributes can hold is one that counts for nothing (`Nothing`), and still a click on a model.
func ModelClicks(def pyjson.Object, clicks []any) []*ModelClick {
	tiles := tilesByID(def)
	zone := reportZone(def)
	var out []*ModelClick
	for _, cv := range clicks {
		click := objOf(cv)
		tileID, _ := get(click, "tile").(string)
		tile, known := tiles[tileID]
		on, _ := get(click, "on").(string)
		if !known {
			continue
		}
		levels, model, isModel, ok := modelLevels(def, tile, on)
		if !isModel || !ok {
			continue
		}
		values := list(get(click, "values"))
		if len(values) == 0 {
			continue
		}
		depth := len(pathOf(values[0]))
		if depth > len(levels) {
			continue
		}
		mc := &ModelClick{Tile: tileID, On: on, Dataset: tileDataset(def, tile), Model: model}
		for k := 0; k < depth; k++ {
			level := clickLevel{Attribute: levels[k].Attribute, Type: levels[k].Type}
			seen := map[string]bool{}
			wasEmpty := false
			for _, v := range values {
				x := pathOf(v)[k]
				if x == nil {
					wasEmpty = true
					continue
				}
				if all, ok := coerceAllIn(levels[k].Type, x, zone); ok {
					for _, c := range all {
						if !seen[valueKey(c)] {
							seen[valueKey(c)] = true
							level.Values = append(level.Values, c)
						}
					}
				}
			}
			switch {
			case wasEmpty && len(level.Values) == 0:
				level.Empty = true
			case len(level.Values) == 0, wasEmpty:
				mc.Nothing = true // nothing of it can be there, or the empty group with others, which nobody asked
			}
			mc.Levels = append(mc.Levels, level)
		}
		out = append(out, mc)
	}
	return out
}

// with is the object with the key set, on a copy: pyjson.Object.Set writes into the object it is given, and what a plan reads
// (the dashboard written as a report) is read again after it.
func with(o pyjson.Object, key string, value any) pyjson.Object {
	return append(pyjson.Object{}, o...).Set(key, value)
}

// mentions says whether a tile writes the name of a dataset as a text: an aggregate that names the dataset it reads
// (`SUM([x], "sales")`).
func mentions(node any, name string) bool {
	switch x := node.(type) {
	case string:
		return strings.Contains(x, `"`+name+`"`) || strings.Contains(x, "'"+name+"'")
	case pyjson.Object:
		for _, kv := range x {
			if mentions(kv.Value, name) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if mentions(e, name) {
				return true
			}
		}
	}
	return false
}

// usableModelClicks are the clicks a reader may use: one on a tile that needs a dataset they may not read counts for nothing,
// so it filters nothing (the engine says the same of the click itself).
func usableModelClicks(def pyjson.Object, clicks []*ModelClick, resolved, refused pyjson.Object) []*ModelClick {
	tiles := tilesByID(def)
	var out []*ModelClick
	for _, c := range clicks {
		if _, ok := resolved.Get(c.Dataset); !ok || c.Nothing {
			continue
		}
		banned := false
		for _, kv := range refused {
			if mentions(tiles[c.Tile], kv.Key) {
				banned = true
			}
		}
		if !banned {
			out = append(out, c)
		}
	}
	return out
}

// Variant is a dataset a tile reads once clicks on other tiles narrow its model's question: the dataset `Of`, asked again with
// the filters of those clicks.
type Variant struct {
	Name, Of string
	Filters  []any
}

// variantName is the same whoever asks and in whatever order the clicks came: the dataset and the clicks that touch it.
func variantName(of string, clicks []*ModelClick) string {
	keys := make([]string, 0, len(clicks))
	for _, c := range clicks {
		keys = append(keys, c.key())
	}
	sort.Strings(keys)
	sum := sha1.Sum([]byte(of + "\x00" + strings.Join(keys, "\x00"))) //nolint:gosec
	return "__click_" + hex.EncodeToString(sum[:])[:12]
}

// ModelPlan is what the clicks on tiles of a model's datasets change in a request: the datasets the tiles they touch read, which
// tile reads which, and the clicks as the engine takes them.
type ModelPlan struct {
	Variants []*Variant
	// TileDataset is the variant each touched tile reads, by tile id
	TileDataset map[string]string
	// Renames are, by tile id, the datasets of the same model a touched tile names in its expressions (`MAX([m], "totals")`), each
	// with the variant it reads once the clicks narrow the model: the name is written to the variant in the tile's own text
	Renames map[string]map[string]string
	// Only is the dashboard's one dataset, when the items that name none read it: they name it once there is another
	Only   string
	Clicks []any
}

// planModelClicks finds the tiles the clicks touch and the datasets they read. `tiles` are those asked (nil: every one).
func planModelClicks(def pyjson.Object, every, clicks []*ModelClick, resolved pyjson.Object, asked []any, hasTiles bool, all []any) *ModelPlan {
	plan := &ModelPlan{TileDataset: map[string]string{}, Renames: map[string]map[string]string{}, Clicks: all}
	if len(every) == 0 {
		return plan
	}
	want := map[string]bool{}
	for _, t := range asked {
		want[pystr.Str(t)] = true
	}
	made := map[string]*Variant{}
	for _, t := range list(get(def, "tiles")) {
		tile := objOf(t)
		id := pystr.Str(get(tile, "id"))
		if hasTiles && !want[id] {
			continue
		}
		name := tileDataset(def, tile)
		ds, found := datasetNamed(def, name)
		if !found || !readsData(tile) {
			continue
		}
		model, isModel := modelOf(ds)
		if _, read := resolved.Get(name); !isModel || !read {
			continue
		}
		var touching []*ModelClick
		for _, c := range clicks {
			if c.Model == model && c.Tile != id {
				touching = append(touching, c)
			}
		}
		if len(touching) == 0 {
			continue
		}
		v := variantName(name, touching)
		if made[v] == nil {
			var filters []any
			sorted := append([]*ModelClick{}, touching...)
			sort.Slice(sorted, func(i, j int) bool { return sorted[i].key() < sorted[j].key() })
			for _, c := range sorted {
				filters = append(filters, c.Filters()...)
			}
			made[v] = &Variant{Name: v, Of: name, Filters: filters}
			plan.Variants = append(plan.Variants, made[v])
		}
		plan.TileDataset[id] = v
		// a dataset of the same model the tile names (a total asked of no attribute) is narrowed by the same clicks: the click filters
		// what the tile says it reads, not only the dataset it reads by default
		for _, other := range list(get(def, "datasets")) {
			od := objOf(other)
			on := pystr.Str(get(od, "name"))
			if m, isM := modelOf(od); on == name || !isM || m != model || !namesScope(tile, on) {
				continue
			}
			if _, read := resolved.Get(on); !read {
				continue
			}
			ov := variantName(on, touching)
			if made[ov] == nil {
				var filters []any
				sorted := append([]*ModelClick{}, touching...)
				sort.Slice(sorted, func(i, j int) bool { return sorted[i].key() < sorted[j].key() })
				for _, c := range sorted {
					filters = append(filters, c.Filters()...)
				}
				made[ov] = &Variant{Name: ov, Of: on, Filters: filters}
				plan.Variants = append(plan.Variants, made[ov])
			}
			if plan.Renames[id] == nil {
				plan.Renames[id] = map[string]string{}
			}
			plan.Renames[id][on] = ov
		}
	}
	if ds := list(get(def, "datasets")); len(ds) == 1 && len(plan.Variants) > 0 {
		plan.Only = pystr.Str(get(objOf(ds[0]), "name"))
	}
	// the clicks the engine judges on the dataset they were made on, and not on the one the tile now reads
	judged := make([]any, 0, len(all))
	chosen := map[string]string{}
	for _, c := range every {
		chosen[c.key()] = c.Dataset
	}
	for _, cv := range all {
		click := objOf(cv)
		on := or(get(click, "on"), "rows")
		if base, ok := chosen[pystr.Str(get(click, "tile"))+"."+pystr.Str(on)]; ok {
			click = append(pyjson.Object{}, click...).Set("base", base)
		}
		judged = append(judged, click)
	}
	plan.Clicks = judged
	return plan
}

// resolveVariants reads each variant as the reader may: the dataset it is of, with the filters of the clicks. One that cannot be
// read is its tiles' refusal, said as the dataset's would be.
func resolveVariants(ctx context.Context, rs *reports.Resolver, shaped pyjson.Object, values pyjson.Object, plan *ModelPlan,
	datasets, refused pyjson.Object) (pyjson.Object, pyjson.Object, error) {
	if len(plan.Variants) == 0 {
		return datasets, refused, nil
	}
	engines := rs.NewEngines()
	for _, v := range plan.Variants {
		base, _ := datasetNamed(shaped, v.Of)
		src := append(pyjson.Object{}, objOf(get(base, "source"))...).Set("click", v.Filters).Set("click_of", v.Of)
		own := append(pyjson.Object{}, base...).Set("name", v.Name).Set("source", src)
		got, said, err := resolveOneAs(ctx, rs, with(shaped, "datasets", []any{own}), values, v.Name, v.Of, engines)
		if err != nil {
			return nil, nil, err
		}
		if said != nil {
			refused = refused.Set(v.Name, said)
			continue
		}
		for _, kv := range got {
			// `of`: the dataset it is the model asked again for, so that what the engine says of it names the one the person wrote
			if spec, ok := kv.Value.(pyjson.Object); ok && kv.Key == v.Name {
				kv.Value = append(pyjson.Object{}, spec...).Set("of", v.Of)
			}
			datasets = datasets.Set(kv.Key, kv.Value)
		}
	}
	return datasets, refused, nil
}

// Rewrite is a dashboard written as a report with what the clicks change: the datasets the touched tiles read, added, and those
// tiles pointed at them. A dashboard with one dataset names it on every item that read it unnamed, so that it still reads it
// beside the others.
func (p *ModelPlan) Rewrite(shaped pyjson.Object) pyjson.Object {
	if p == nil || len(p.Variants) == 0 {
		return shaped
	}
	datasets := append([]any{}, list(get(shaped, "datasets"))...)
	for _, v := range p.Variants {
		base, _ := datasetNamed(shaped, v.Of)
		datasets = append(datasets, append(pyjson.Object{}, base...).Set("name", v.Name))
	}
	sections := objOf(get(shaped, "sections"))
	body := objOf(get(sections, "body"))
	items := make([]any, 0)
	for _, it := range list(get(body, "items")) {
		item := objOf(it)
		if renames := p.Renames[pystr.Str(get(item, "id"))]; len(renames) > 0 {
			item = renamedIn(item, renames).(pyjson.Object)
		}
		if v, ok := p.TileDataset[pystr.Str(get(item, "id"))]; ok {
			item = with(item, "dataset", v)
		} else if p.Only != "" && !pystr.Truthy(get(item, "dataset")) && readsData(item) {
			item = with(item, "dataset", p.Only)
		}
		items = append(items, item)
	}
	return with(with(shaped, "datasets", datasets), "sections", with(sections, "body", with(body, "items", items)))
}

// scopeSpan is a text in an expression that names a dataset as the one an aggregate or a LOOKUP reads: where it is, and what it says.
type scopeSpan struct {
	start, end int
	name       string
}

// exprToken is a piece of an expression: a text ("…"), a column ([…]), a name, a bracket or a comma; anything else is skipped.
type exprToken struct {
	kind       byte // 's' text, 'f' column, 'n' name, '(' ')' ','
	start, end int
	text       string
}

// exprTokens reads an expression as far as the calls in it need: the texts with their quotes doubled, the columns with their
// brackets doubled, the names and the punctuation between.
func exprTokens(s string) []exprToken {
	var out []exprToken
	i := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == '"':
			j := i + 1
			var b strings.Builder
			for j < len(s) {
				if s[j] == '"' {
					if j+1 < len(s) && s[j+1] == '"' {
						b.WriteByte('"')
						j += 2
						continue
					}
					j++
					break
				}
				b.WriteByte(s[j])
				j++
			}
			out = append(out, exprToken{'s', i, j, b.String()})
			i = j
		case c == '[':
			j := i + 1
			for j < len(s) {
				if s[j] == ']' {
					if j+1 < len(s) && s[j+1] == ']' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			out = append(out, exprToken{'f', i, j, s[i:j]})
			i = j
		case c == '(' || c == ')' || c == ',':
			out = append(out, exprToken{c, i, i + 1, string(c)})
			i++
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			j := i + 1
			for j < len(s) && (s[j] == '_' || s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z' || s[j] >= '0' && s[j] <= '9') {
				j++
			}
			out = append(out, exprToken{'n', i, j, strings.ToUpper(s[i:j])})
			i = j
		default:
			i++
		}
	}
	return out
}

// valueArgs is how many arguments an aggregate takes before the dataset it may name.
var valueArgs = map[string]int{"SUMIF": 2, "COUNTIF": 1}

var aggregateNames = map[string]bool{"SUM": true, "AVG": true, "MIN": true, "MAX": true, "COUNT": true, "COUNTDISTINCT": true,
	"FIRST": true, "LAST": true, "SUMIF": true, "COUNTIF": true}

// scopesIn finds the texts of an expression that are the dataset an aggregate (its last argument, after its values) or a LOOKUP (its
// fourth) reads: `SUM([x], "sales")`, `LOOKUP([k], [k], [v], "sales")`. A text anywhere else (a filter's `[a] = "Nord"`, a label) is
// not one.
func scopesIn(s string) []scopeSpan {
	toks := exprTokens(s)
	var out []scopeSpan
	for i, t := range toks {
		if t.kind != 'n' || i+1 >= len(toks) || toks[i+1].kind != '(' || !(aggregateNames[t.text] || t.text == "LOOKUP") {
			continue
		}
		depth := 0
		var args [][]exprToken
		var cur []exprToken
		closed := false
		for k := i + 1; k < len(toks); k++ {
			x := toks[k]
			if x.kind == '(' {
				depth++
				if depth == 1 {
					continue
				}
			}
			if x.kind == ')' {
				depth--
				if depth == 0 {
					closed = true
					break
				}
			}
			if x.kind == ',' && depth == 1 {
				args = append(args, cur)
				cur = nil
				continue
			}
			cur = append(cur, x)
		}
		if !closed {
			continue
		}
		if len(cur) > 0 || len(args) > 0 {
			args = append(args, cur)
		}
		var last []exprToken
		if len(args) > 0 {
			last = args[len(args)-1]
		}
		if len(last) != 1 || last[0].kind != 's' {
			continue
		}
		n := len(args)
		scoped := false
		switch {
		case t.text == "LOOKUP":
			scoped = n == 4
		case n == valuesOf(t.text)+1:
			scoped = true
		case t.text == "COUNT" && n == 1:
			scoped = true
		}
		if scoped {
			out = append(out, scopeSpan{last[0].start, last[0].end, last[0].text})
		}
	}
	return out
}

// valuesOf is how many arguments an aggregate takes before the dataset it may name.
func valuesOf(name string) int {
	if n, ok := valueArgs[name]; ok {
		return n
	}
	return 1
}

// namesScope says whether a tile reads the dataset by name in an expression: as the dataset an aggregate or a LOOKUP reads.
func namesScope(node any, name string) bool {
	switch x := node.(type) {
	case string:
		for _, sp := range scopesIn(x) {
			if sp.name == name {
				return true
			}
		}
	case pyjson.Object:
		for _, kv := range x {
			if namesScope(kv.Value, name) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if namesScope(e, name) {
				return true
			}
		}
	}
	return false
}

// renamedIn is a tile with the datasets it reads by name (`SUM([m], "totals")`) written as the variants that replace them, on a
// copy. Only the text that is the dataset of an aggregate or a LOOKUP is rewritten: a title, a label, a literal in a filter that
// says the same word is what it was.
func renamedIn(node any, names map[string]string) any {
	switch x := node.(type) {
	case string:
		spans := scopesIn(x)
		// right to left, so a rewrite never moves the text of one still to come: scopesIn gives the outer call before the
		// inner one, and an inner call in an argument that is not the last sits to the left of the outer's dataset
		sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
		for i := len(spans) - 1; i >= 0; i-- {
			if to, ok := names[spans[i].name]; ok {
				x = x[:spans[i].start] + `"` + strings.ReplaceAll(to, `"`, `""`) + `"` + x[spans[i].end:]
			}
		}
		return x
	case pyjson.Object:
		out := make(pyjson.Object, len(x))
		for i, kv := range x {
			out[i] = pyjson.KV{Key: kv.Key, Value: renamedIn(kv.Value, names)}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = renamedIn(e, names)
		}
		return out
	}
	return node
}

// norm is a value as a comparison sees it, whether the answer's JSON or the click gave it.
func norm(v any) string {
	switch x := v.(type) {
	case nil:
		return "\x00null"
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case int64:
		return strconv.FormatFloat(float64(x), 'g', -1, 64)
	case string:
		return strings.TrimSuffix(strings.Replace(x, " ", "T", 1), ".000000")
	}
	return valueKey(v)
}

// verifyClicks drops from each click the values that are not there (docs/specs/dashboards.md: a value that no longer exists is
// dropped, and a click with none left counts for nothing). The model is asked, as the reader (the question the dataset was prepared
// as, its own filters kept): the attributes of the click, no measure, the filters of the click. A model that cannot be asked, or an
// answer that does not hold the attribute, leaves the click as it came: the engine judges it on its rows all the same.
func verifyClicks(ctx context.Context, rs *reports.Resolver, datasets pyjson.Object, clicks []*ModelClick) {
	if rs.Models == nil {
		return
	}
	for _, c := range clicks {
		got, ok := datasets.Get(c.Dataset)
		if !ok || c.Nothing {
			continue
		}
		spec := objOf(got)
		payload := objOf(get(spec, "semantic"))
		question := objOf(get(payload, "question"))
		filters := append([]any{}, list(get(question, "filters"))...)
		filters = append(filters, c.Filters()...)
		asked := with(with(with(with(with(question, "attributes", stringsAsAny(c.Attributes())), "measures", []any{}), "columns", []any{}),
			"sort", []any{}), "filters", filters)
		rows, err := rs.Models.Rows(ctx, with(payload, "question", asked), get(spec, "restricted") == true)
		if err != nil {
			continue
		}
		present := make([]map[string]bool, len(c.Levels))
		unknown := false
		for k := range present {
			present[k] = map[string]bool{}
		}
		for _, row := range rows {
			for k, l := range c.Levels {
				v, has := row[l.Attribute]
				if !has {
					unknown = true
					continue
				}
				present[k][norm(v)] = true
			}
		}
		if unknown {
			continue
		}
		for k := range c.Levels {
			l := &c.Levels[k]
			if l.Empty {
				if !present[k][norm(nil)] {
					c.Nothing = true
				}
				continue
			}
			var kept []any
			for _, v := range l.Values {
				if present[k][norm(v)] {
					kept = append(kept, v)
				}
			}
			if len(kept) == 0 {
				c.Nothing = true
			}
			l.Values = kept
		}
	}
}

func stringsAsAny(l []string) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s
	}
	return out
}
