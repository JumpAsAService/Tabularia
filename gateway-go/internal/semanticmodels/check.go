package semanticmodels

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/enginepolicy"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
)

// The limits of a model: a model is something a person draws, not a data dump, and the engine
// compiles every question over it, so what is huge is refused rather than stored.
const (
	// MaxBytes is the size of a model's JSON.
	MaxBytes = 1 << 20
	// MaxTables counts the facts too.
	MaxTables      = 64
	MaxAttributes  = 500
	MaxMeasures    = 500
	MaxHierarchies = 100
	MaxLevels      = 20
	MaxKeyPairs    = 8
	// MaxManyJoins is how many joins may be many-to-many (a bridge table): each is a way a fact row is counted in
	// several groups, and the engine's chain deduplicates for each.
	MaxManyJoins = 4
	MaxRowRules  = 20
	// MaxAggregates is how many aggregate tables a model may have: each is a file written at every run and a
	// candidate the engine looks at for every question.
	MaxAggregates = 20
	// MaxGrain is how many attributes (or date levels) one aggregate's grain may hold.
	MaxGrain = 16
	// MaxSemiAdditive is how many attributes a measure may be non-additive along (time, a scenario,
	// a snapshot…): a handful; each one adds a step to the engine's chain.
	MaxSemiAdditive = 8
	// MaxExpression is the length of a formula, in characters: the engine parses it, so its own
	// limits apply too, but a megabyte of text is no formula.
	MaxExpression = 4000
	MaxName       = 120
	MaxColumn     = 255
	MaxSortBy     = 300
	MaxAlias      = 64
	MaxFormat     = 100
	MaxText       = 2000
)

// Format is the only format of a model's JSON there is.
const Format = 1

// Engines a model can be asked on: the SQL ones (Polars answers no model, its formulas are not SQL).
// An empty engine is the installation's default; «clickhouse» stands for the additional servers too.
var Engines = []string{"duckdb", "chdb", "clickhouse", "bigquery"}

// Modes of a model.
const (
	ModeLive         = "live"
	ModeMaterialized = "materialized"
)

// DateLevels are the stable keys of the levels `dates: true` adds to an attribute, in the
// model's JSON (the interface says them in the person's language).
var DateLevels = []string{"year", "quarter", "month", "day", "week"}

var aliasRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// Problem is one thing wrong with one element of a model: where it is (a path as the JSON is,
// `tables[1].join.from`), the element in words and what is wrong. A save answers 422 with all
// of them, so that the designer shows each next to its item.
type Problem struct {
	Path    string `json:"path"`
	Item    string `json:"item,omitempty"`
	Message string `json:"message"`
	// Pos and Length mark the characters of a formula the engine found wrong (only its problems have them)
	Pos    *int `json:"pos,omitempty"`
	Length *int `json:"length,omitempty"`
}

func (p Problem) Error() string { return p.Path + ": " + p.Message }

// Refused is a model that cannot be saved (422): every problem found, sorted by path.
type Refused struct {
	Problems []Problem
}

func (r *Refused) Error() string {
	return fmt.Sprintf("semantic models: the model has %d problems", len(r.Problems))
}

// Definition is a model as the gateway reads it once its shape is right. The gateway keeps
// the JSON as it was sent (compacted): the engine reads the expressions, which are only
// strings here.
type Definition struct {
	Format       int
	Facts        *Table // nil only in a draft with no table yet
	Tables       []Table
	Attributes   []Attribute
	Hierarchies  []Hierarchy
	Measures     []Measure
	Mode         string
	Engine       string // "" = the installation's default
	Materialized *Materialized
	RowRules     []RowRule
	Aggregates   []Aggregate
	// AutoAggregates: the run chooses and writes more aggregates by itself, from what the model is asked
	AutoAggregates bool
}

// Aggregate is the model summed at a grain: a table of the grain's attributes and the parts of the measures,
// written by the run that writes the materialized table and read by the questions it can answer.
type Aggregate struct {
	Name  string
	Grain []string
}

// Table is the facts' or a dimension's: an alias, a datasource of the catalog and, for a
// dimension, how it joins (many to one, from a table already in the model).
type Table struct {
	Alias        string
	DatasourceID int64
	Join         *Join
}

// Join says «from» which table, on which pairs of columns [column of from, column of this table].
// Many: the table has many rows for one key of «from» (a bridge); what is beyond it counts a fact row once in each group.
type Join struct {
	From string
	On   [][2]string
	Many bool
}

// Attribute is what a question groups and filters by: a column, or a row-level expression.
type Attribute struct {
	Name, Table, Column, Expression, Description string
	Dates, Hidden                                bool
	// SortBy: the attribute (or date level of one) of the same table the groups of this one come out in the order of, as
	// the month's name in the order of its number. Checked in a second pass, once every attribute is known.
	SortBy string
}

// Measure is an aggregate expression.
type Measure struct {
	Name, Expression, Format, Description string
	Certified, Hidden                     bool
	// SemiAdditive: the attributes the measure is not added along, each with what is taken along it,
	// in the author's order (it is part of the meaning: the engine collapses from the last to the first).
	SemiAdditive []SemiAdditive
}

// SemiAdditive is one item of a measure's `semi_additive` list.
type SemiAdditive struct{ Attribute, Take string }

// Takes are the ways to take a value along an attribute of a semi-additive list.
var Takes = []string{"last", "first", "min", "max", "avg", "sum"}

// Hierarchy is an ordered list of attributes (or date levels) to drill down.
type Hierarchy struct {
	Name   string
	Levels []string
}

// Materialized holds the name and the folder of the datasource a materialized model writes.
type Materialized struct {
	Name      string
	ProjectID int64
}

// RowRule filters a model's rows by an attribute, through a permissions datasource.
type RowRule struct {
	Attribute   string
	Permissions Permissions
}

// Permissions names the datasource that says who sees which value, and its two columns.
type Permissions struct {
	DatasourceID int64
	Who, Value   string
}

// Skeleton is the draft of a model just made: no table yet, nothing to ask.
func Skeleton() []byte {
	return []byte(`{"format":1,"tables":[],"attributes":[],"hierarchies":[],"measures":[],"mode":"live"}`)
}

type checker struct {
	problems []Problem
}

func (c *checker) add(path, item, format string, args ...any) {
	c.problems = append(c.problems, Problem{Path: path, Item: item, Message: fmt.Sprintf(format, args...)})
}

// object reads `v` as an object whose keys are among `allowed`; false when it is not one.
func (c *checker) object(v any, path, item string, allowed ...string) (map[string]any, bool) {
	o, isObject := v.(map[string]any)
	if !isObject {
		c.add(path, item, "It must be an object")
		return nil, false
	}
	ok := true
	for _, k := range sortedKeys(o) {
		known := false
		for _, a := range allowed {
			known = known || a == k
		}
		if !known {
			c.add(join(path, k), item, "«%s» is not a field of this element", k)
			ok = false
		}
	}
	return o, ok
}

func sortedKeys(o map[string]any) []string {
	keys := make([]string, 0, len(o))
	for k := range o {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func index(path string, i int) string { return fmt.Sprintf("%s[%d]", path, i) }

// str reads a string field: absent is "" (and a problem when required), another type is a problem.
func (c *checker) str(o map[string]any, key, path, item string, required bool, max int) string {
	v, present := o[key]
	if !present || v == nil {
		if required {
			c.add(join(path, key), item, "«%s» is needed", key)
		}
		return ""
	}
	s, ok := v.(string)
	if !ok {
		c.add(join(path, key), item, "«%s» must be a text", key)
		return ""
	}
	if required && strings.TrimSpace(s) == "" {
		c.add(join(path, key), item, "«%s» must not be empty", key)
		return ""
	}
	if utf8.RuneCountInString(s) > max {
		c.add(join(path, key), item, "«%s» is longer than %d characters", key, max)
		return ""
	}
	return s
}

func (c *checker) boolean(o map[string]any, key, path, item string) bool {
	v, present := o[key]
	if !present || v == nil {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		c.add(join(path, key), item, "«%s» must be true or false", key)
	}
	return b
}

// integer reads a whole number field (a datasource's or a folder's id).
func (c *checker) integer(o map[string]any, key, path, item string) (int64, bool) {
	v, present := o[key]
	if !present || v == nil {
		c.add(join(path, key), item, "«%s» is needed", key)
		return 0, false
	}
	n, ok := v.(json.Number)
	if ok {
		if i, err := n.Int64(); err == nil && i > 0 && i <= 2147483647 {
			return i, true
		}
	}
	c.add(join(path, key), item, "«%s» must be the id of an existing item, a whole number", key)
	return 0, false
}

// list reads an array field with at most max elements; absent is empty.
func (c *checker) list(o map[string]any, key, path, item string, max int) []any {
	v, present := o[key]
	if !present || v == nil {
		return nil
	}
	l, ok := v.([]any)
	if !ok {
		c.add(join(path, key), item, "«%s» must be a list", key)
		return nil
	}
	if len(l) > max {
		c.add(join(path, key), item, "There are more than %d elements in «%s»", max, key)
		return nil
	}
	return l
}

// engineColumnPrefix starts the columns the engine names for itself while it compiles a question (`__tab_p0`, `__tab_one`…): an
// attribute or a measure that starts so could be taken for one of them. A table's alias is not refused: its columns are
// `alias.column`, with a dot, which no name of the engine's has.
const engineColumnPrefix = "__tab_"

// ownName is `name` for an attribute or a measure, which are the names of the answer's columns: it also refuses the engine's prefix.
func (c *checker) ownName(o map[string]any, path, item string) string {
	n := c.name(o, path, item)
	if strings.HasPrefix(n, engineColumnPrefix) {
		c.add(join(path, "name"), item, "A name cannot start with «%s»: the engine names its own columns that way", engineColumnPrefix)
	}
	if strings.Contains(n, "\\") {
		c.add(join(path, "name"), item, "A name cannot hold a backslash (\\): the engines do not write it alike")
	}
	return n
}

// name checks the name of an attribute, a measure or a hierarchy: the interface shows it, formulas
// name measures by it in brackets, and a date level is `<attribute>.<level>`, so none of
// «.», «[» and «]» can be in it.
func (c *checker) name(o map[string]any, path, item string) string {
	n := c.str(o, "name", path, item, true, MaxName)
	if n == "" {
		return ""
	}
	if n != strings.TrimSpace(n) {
		c.add(join(path, "name"), item, "The name must not start or end with a space")
	}
	if strings.ContainsAny(n, ".[]") {
		c.add(join(path, "name"), item, "The name must not contain «.», «[» or «]»: formulas and date levels use them")
	}
	for _, r := range n {
		if unicode.IsControl(r) {
			c.add(join(path, "name"), item, "The name must not contain control characters")
			break
		}
	}
	return n
}

// semiAdditive reads a measure's list: each item names an attribute of the model (not a date level)
// once, and a way to take a value along it. Whether the attribute can be ordered and whether the
// measure has an aggregate of its own is for the engine, which knows the columns and reads the formula.
func (c *checker) semiAdditive(mo map[string]any, path, item string, attrs map[string]Attribute) []SemiAdditive {
	lpath := join(path, "semi_additive")
	var out []SemiAdditive
	seen := map[string]bool{}
	for j, iv := range c.list(mo, "semi_additive", path, item, MaxSemiAdditive) {
		ipath := index(lpath, j)
		io, _ := c.object(iv, ipath, item, "attribute", "take")
		if io == nil {
			continue
		}
		it := SemiAdditive{Attribute: c.str(io, "attribute", ipath, item, true, MaxName), Take: c.str(io, "take", ipath, item, true, MaxName)}
		if it.Attribute != "" {
			if _, ok := attrs[it.Attribute]; !ok {
				// the hint only for a date level: an attribute removed since is the common case, and it is no level
				hint := ""
				if levelExists(it.Attribute, attrs) {
					hint = " (a date level cannot be named here: name the date attribute)"
				}
				c.add(join(ipath, "attribute"), item, "There is no attribute «%s» in the model%s", it.Attribute, hint)
			} else if seen[it.Attribute] {
				c.add(join(ipath, "attribute"), item, "The attribute «%s» is already in the list: each one appears once", it.Attribute)
			}
			seen[it.Attribute] = true
		}
		if it.Take != "" {
			known := false
			for _, t := range Takes {
				known = known || t == it.Take
			}
			if !known {
				c.add(join(ipath, "take"), item, "«%s» is not a way to take a value: use %s", it.Take, strings.Join(Takes, ", "))
			}
		}
		out = append(out, it)
	}
	return out
}

func (c *checker) alias(o map[string]any, path, item string) string {
	a := c.str(o, "alias", path, item, true, MaxAlias)
	if a != "" && !aliasRe.MatchString(a) {
		c.add(join(path, "alias"), item, "The alias may hold only letters, digits and «_»")
		return ""
	}
	return a
}

// Check reads a model's JSON and says everything wrong with its shape, or gives it as a Definition.
// A model published needs its facts (`publish`); a draft may have no table yet. The
// expressions are not read here: they are strings of a reasonable length, the engine checks
// them. The datasources are not looked up here either (CheckAccess).
func Check(raw []byte, publish bool) (*Definition, []Problem) {
	if len(raw) > MaxBytes {
		return nil, []Problem{{Path: "", Message: fmt.Sprintf("The model is larger than %d bytes", MaxBytes)}}
	}
	// the decoder reads bytes that are not UTF-8 as U+FFFD, but the draft is stored as it was
	// sent, and the database refuses them (and a NUL in a text): refused here, as a 422
	if !utf8.Valid(raw) || bytes.Contains(raw, []byte(`\u0000`)) {
		return nil, []Problem{{Path: "", Message: "The model is not valid UTF-8 text, or holds a NUL character"}}
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var top any
	if err := dec.Decode(&top); err != nil || dec.More() {
		return nil, []Problem{{Path: "", Message: "The model is not valid JSON"}}
	}
	c := &checker{}
	def := c.definition(top, publish)
	if len(c.problems) > 0 {
		sort.SliceStable(c.problems, func(i, j int) bool { return c.problems[i].Path < c.problems[j].Path })
		return nil, c.problems
	}
	return def, nil
}

func (c *checker) definition(top any, publish bool) *Definition {
	o, _ := c.object(top, "", "The model", "format", "facts", "tables", "attributes", "hierarchies", "measures", "mode",
		"engine", "materialized", "row_rules", "aggregates", "auto_aggregates", "diagram")
	if o == nil {
		return nil
	}
	def := &Definition{}
	if n, isNum := o["format"].(json.Number); !isNum || n.String() != "1" {
		c.add("format", "The model", "«format» must be %d", Format)
	} else {
		def.Format = Format
	}

	// tables, by alias: the facts first
	aliases := map[string]bool{}
	item := func(alias string) string { return "table «" + alias + "»" }
	if f, present := o["facts"]; present && f != nil {
		fo, _ := c.object(f, "facts", "The facts", "alias", "datasource_id")
		if fo != nil {
			t := Table{Alias: c.alias(fo, "facts", "The facts")}
			if id, ok := c.integer(fo, "datasource_id", "facts", "The facts"); ok {
				t.DatasourceID = id
			}
			if t.Alias != "" {
				aliases[t.Alias] = true
			}
			def.Facts = &t
		}
	} else if publish {
		c.add("facts", "The model", "A model needs its facts: the table that holds what is measured")
	}

	rawTables := c.list(o, "tables", "", "The model", MaxTables-1)
	for i, tv := range rawTables {
		path := index("tables", i)
		to, _ := c.object(tv, path, "A table", "alias", "datasource_id", "join")
		if to == nil {
			continue
		}
		t := Table{Alias: c.alias(to, path, "A table")}
		it := "A table"
		if t.Alias != "" {
			it = item(t.Alias)
			if aliases[t.Alias] {
				c.add(join(path, "alias"), it, "The alias «%s» is already used by another table", t.Alias)
			}
			aliases[t.Alias] = true
		}
		if id, ok := c.integer(to, "datasource_id", path, it); ok {
			t.DatasourceID = id
		}
		if jv, present := to["join"]; !present || jv == nil {
			c.add(join(path, "join"), it, "A table other than the facts must say how it joins")
		} else if jo, _ := c.object(jv, join(path, "join"), it, "from", "on", "many"); jo != nil {
			j := &Join{From: c.str(jo, "from", join(path, "join"), it, true, MaxAlias)}
			j.Many = c.boolean(jo, "many", join(path, "join"), it)
			for k, pv := range c.list(jo, "on", join(path, "join"), it, MaxKeyPairs) {
				pp := index(join(join(path, "join"), "on"), k)
				pair, isList := pv.([]any)
				if !isList || len(pair) != 2 {
					c.add(pp, it, "A key is a pair: the column of the table it joins from and the column of this one")
					continue
				}
				var cols [2]string
				good := true
				for m := range pair {
					s, isStr := pair[m].(string)
					if !isStr || strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > MaxColumn {
						c.add(index(pp, m), it, "A column name must be a text that is not empty")
						good = false
						continue
					}
					cols[m] = s
				}
				if good {
					j.On = append(j.On, cols)
				}
			}
			if jl, _ := jo["on"].([]any); len(jl) == 0 {
				c.add(join(join(path, "join"), "on"), it, "A join needs at least one pair of key columns")
			}
			t.Join = j
		}
		def.Tables = append(def.Tables, t)
	}
	if len(rawTables) == 0 {
		def.Tables = []Table{}
	}
	c.joinTree(def, aliases)
	c.manyJoins(def)
	c.diagram(o, aliases)

	// attributes and measures share one namespace: a question names either
	names := map[string]string{}
	rawAttrs := c.list(o, "attributes", "", "The model", MaxAttributes)
	attrByName := map[string]Attribute{}
	for i, av := range rawAttrs {
		path := index("attributes", i)
		ao, _ := c.object(av, path, "An attribute", "name", "table", "column", "expression", "dates", "description", "hidden", "sort_by")
		if ao == nil {
			continue
		}
		a := Attribute{Name: c.ownName(ao, path, "An attribute")}
		it := "An attribute"
		if a.Name != "" {
			it = "attribute «" + a.Name + "»"
			if names[a.Name] != "" {
				c.add(join(path, "name"), it, "The name «%s» is already used by %s", a.Name, names[a.Name])
			}
			names[a.Name] = it
		}
		a.Table = c.str(ao, "table", path, it, true, MaxAlias)
		if a.Table != "" && !aliases[a.Table] {
			c.add(join(path, "table"), it, "There is no table «%s» in the model", a.Table)
		}
		a.Column = c.str(ao, "column", path, it, false, MaxColumn)
		a.Expression = c.str(ao, "expression", path, it, false, MaxExpression)
		hasColumn, hasExpr := strings.TrimSpace(a.Column) != "", strings.TrimSpace(a.Expression) != ""
		switch {
		case hasColumn && hasExpr:
			c.add(path, it, "An attribute is a column or an expression, not both")
		case !hasColumn && !hasExpr:
			c.add(path, it, "An attribute needs a column or an expression")
		}
		a.Dates = c.boolean(ao, "dates", path, it)
		a.Hidden = c.boolean(ao, "hidden", path, it)
		a.Description = c.str(ao, "description", path, it, false, MaxText)
		a.SortBy = c.str(ao, "sort_by", path, it, false, MaxSortBy)
		def.Attributes = append(def.Attributes, a)
		if a.Name != "" {
			attrByName[a.Name] = a
		}
	}
	if def.Attributes == nil {
		def.Attributes = []Attribute{}
	}
	c.sortBy(def, attrByName)

	rawMeasures := c.list(o, "measures", "", "The model", MaxMeasures)
	for i, mv := range rawMeasures {
		path := index("measures", i)
		mo, _ := c.object(mv, path, "A measure", "name", "expression", "format", "description", "certified", "hidden", "semi_additive")
		if mo == nil {
			continue
		}
		m := Measure{Name: c.ownName(mo, path, "A measure")}
		it := "A measure"
		if m.Name != "" {
			it = "measure «" + m.Name + "»"
			if names[m.Name] != "" {
				c.add(join(path, "name"), it, "The name «%s» is already used by %s", m.Name, names[m.Name])
			}
			names[m.Name] = it
		}
		m.Expression = c.str(mo, "expression", path, it, true, MaxExpression)
		m.Format = c.str(mo, "format", path, it, false, MaxFormat)
		m.Description = c.str(mo, "description", path, it, false, MaxText)
		m.Certified = c.boolean(mo, "certified", path, it)
		m.Hidden = c.boolean(mo, "hidden", path, it)
		m.SemiAdditive = c.semiAdditive(mo, path, it, attrByName)
		def.Measures = append(def.Measures, m)
	}
	if def.Measures == nil {
		def.Measures = []Measure{}
	}

	hierNames := map[string]bool{}
	for i, hv := range c.list(o, "hierarchies", "", "The model", MaxHierarchies) {
		path := index("hierarchies", i)
		ho, _ := c.object(hv, path, "A hierarchy", "name", "levels")
		if ho == nil {
			continue
		}
		h := Hierarchy{Name: c.name(ho, path, "A hierarchy")}
		it := "A hierarchy"
		if h.Name != "" {
			it = "hierarchy «" + h.Name + "»"
			if hierNames[h.Name] {
				c.add(join(path, "name"), it, "The name «%s» is already used by another hierarchy", h.Name)
			}
			hierNames[h.Name] = true
		}
		levels := c.list(ho, "levels", path, it, MaxLevels)
		if len(levels) == 0 {
			c.add(join(path, "levels"), it, "A hierarchy needs at least one level")
		}
		seen := map[string]bool{}
		for k, lv := range levels {
			lp := index(join(path, "levels"), k)
			s, isStr := lv.(string)
			if !isStr || s == "" {
				c.add(lp, it, "A level is the name of an attribute")
				continue
			}
			if seen[s] {
				c.add(lp, it, "The level «%s» is there twice", s)
			}
			seen[s] = true
			if !levelExists(s, attrByName) {
				c.add(lp, it, "«%s» is no attribute of the model, nor a date level of one that has «dates»: a date level is written <attribute>.<%s>",
					s, strings.Join(DateLevels, "|"))
			}
			h.Levels = append(h.Levels, s)
		}
		def.Hierarchies = append(def.Hierarchies, h)
	}
	if def.Hierarchies == nil {
		def.Hierarchies = []Hierarchy{}
	}

	// mode, and where a materialized model writes
	def.Mode = ModeLive
	if mv, present := o["mode"]; present && mv != nil {
		if s, isStr := mv.(string); isStr && (s == ModeLive || s == ModeMaterialized) {
			def.Mode = s
		} else {
			c.add("mode", "The model", "«mode» is «%s» or «%s»", ModeLive, ModeMaterialized)
		}
	}
	if ev, present := o["engine"]; present && ev != nil {
		if e, isStr := ev.(string); isStr && slices.Contains(Engines, enginepolicy.Family(e)) {
			def.Engine = e
		} else {
			c.add("engine", "The model", "«engine» is one of %s, or empty for the installation's default", strings.Join(Engines, ", "))
		}
	}
	if mv, present := o["materialized"]; present && mv != nil {
		mo, _ := c.object(mv, "materialized", "The materialized table", "name", "project_id")
		if mo != nil {
			m := Materialized{Name: c.str(mo, "name", "materialized", "The materialized table", true, MaxName)}
			if id, ok := c.integer(mo, "project_id", "materialized", "The materialized table"); ok {
				m.ProjectID = id
			}
			def.Materialized = &m
		}
	} else if def.Mode == ModeMaterialized {
		c.add("materialized", "The model", "A materialized model needs the name and the folder of the datasource it writes")
	}

	for i, rv := range c.list(o, "row_rules", "", "The model", MaxRowRules) {
		path := index("row_rules", i)
		it := "A row rule"
		ro, _ := c.object(rv, path, it, "attribute", "permissions")
		if ro == nil {
			continue
		}
		r := RowRule{Attribute: c.str(ro, "attribute", path, it, true, MaxName)}
		if r.Attribute != "" {
			it = "row rule on «" + r.Attribute + "»"
			if _, known := attrByName[r.Attribute]; !known {
				c.add(join(path, "attribute"), it, "There is no attribute «%s» in the model", r.Attribute)
			}
		}
		pp := join(path, "permissions")
		if pv, present := ro["permissions"]; !present || pv == nil {
			c.add(pp, it, "A row rule needs the datasource that says who sees which value")
		} else if po, _ := c.object(pv, pp, it, "datasource_id", "who", "value"); po != nil {
			if id, ok := c.integer(po, "datasource_id", pp, it); ok {
				r.Permissions.DatasourceID = id
			}
			r.Permissions.Who = c.str(po, "who", pp, it, true, MaxColumn)
			r.Permissions.Value = c.str(po, "value", pp, it, true, MaxColumn)
			if r.Permissions.Who != "" && r.Permissions.Who == r.Permissions.Value {
				c.add(join(pp, "value"), it, "«who» and «value» are the same column: the permissions need one column for the user and another for the value")
			}
		}
		def.RowRules = append(def.RowRules, r)
	}
	c.aggregates(o, def, attrByName, publish)
	return def
}

// aggregates checks the model's aggregates: each has a name of its own and a grain that is not empty, made of
// attributes of the model or date levels (`Attribute.year`), each once. They are written by the run that writes the
// table, so a published version that has them is materialized.
func (c *checker) aggregates(o map[string]any, def *Definition, attrs map[string]Attribute, publish bool) {
	names := map[string]bool{}
	for i, av := range c.list(o, "aggregates", "", "The model", MaxAggregates) {
		path := index("aggregates", i)
		ao, _ := c.object(av, path, "An aggregate", "name", "grain")
		if ao == nil {
			continue
		}
		a := Aggregate{Name: c.name(ao, path, "An aggregate")}
		it := "An aggregate"
		if a.Name != "" {
			it = "aggregate «" + a.Name + "»"
			if names[a.Name] {
				c.add(join(path, "name"), it, "The name «%s» is already used by another aggregate", a.Name)
			}
			names[a.Name] = true
		}
		grain := c.list(ao, "grain", path, it, MaxGrain)
		if len(grain) == 0 {
			c.add(join(path, "grain"), it, "An aggregate needs at least one attribute in its grain")
		}
		seen := map[string]bool{}
		for k, gv := range grain {
			gp := index(join(path, "grain"), k)
			s, isStr := gv.(string)
			if !isStr || s == "" {
				c.add(gp, it, "A grain is made of names of attributes")
				continue
			}
			if seen[s] {
				c.add(gp, it, "«%s» is in the grain twice", s)
			}
			seen[s] = true
			if !levelExists(s, attrs) {
				c.add(gp, it, "«%s» is no attribute of the model, nor a date level of one that has «dates»: a date level is written <attribute>.<%s>",
					s, strings.Join(DateLevels, "|"))
			} else if def.BeyondMany(attributeOf(s, attrs).Table) {
				c.add(gp, it, "«%s» is beyond a many-to-many join: an aggregate holds one row of the facts in one group, and an attribute across a bridge "+
					"puts it in several; ask it from the model's own tables", s)
			}
			a.Grain = append(a.Grain, s)
		}
		def.Aggregates = append(def.Aggregates, a)
	}
	if publish && len(def.Aggregates) > 0 && def.Mode != ModeMaterialized {
		c.add("aggregates", "The model", "Aggregates are written by the run that writes the materialized table: make the model materialized, or take them out")
	}
	def.AutoAggregates = c.boolean(o, "auto_aggregates", "", "The model")
	if publish && def.AutoAggregates && def.Mode != ModeMaterialized {
		c.add("auto_aggregates", "The model", "Automatic aggregates are written by the run that writes the materialized table: make the model materialized, or turn them off")
	}
	if def.Aggregates == nil {
		def.Aggregates = []Aggregate{}
	}
}

// MaxDiagramCoord bounds a position of the canvas: far beyond anything drawn, short of what a
// browser cannot place.
const MaxDiagramCoord = 1e6

// MinCardWidth and MaxCardWidth bound the width a person gave a card: wider than the designer
// lets it be made, and still something a browser draws.
const (
	MinCardWidth = 120
	MaxCardWidth = 2000
)

// diagram checks the layout of the canvas:
// `{"positions": {"<alias>": {"x": n, "y": n, "w": n}}, "loose": [{"alias": "a", "datasource_id": 1}]}`.
// It is only how the tables are drawn (the engine ignores it), but it is checked as strictly as the
// rest, so that it cannot grow without bound: positions only for tables of the model or loose ones,
// finite numbers of reasonable size, and a limited number of loose tables. A loose table is one put
// on the canvas that is not joined to the model yet: it has an alias (not used by a table of the model,
// nor by another loose one) and a datasource, and no more.
func (c *checker) diagram(o map[string]any, aliases map[string]bool) {
	v, present := o["diagram"]
	if !present || v == nil {
		return
	}
	d, _ := c.object(v, "diagram", "The diagram", "positions", "loose")
	if d == nil {
		return
	}
	drawn := map[string]bool{}
	for a := range aliases {
		drawn[a] = true
	}
	for i, lv := range c.list(d, "loose", "diagram", "The diagram", MaxTables) {
		path := index("diagram.loose", i)
		lo, _ := c.object(lv, path, "The diagram", "alias", "datasource_id")
		if lo == nil {
			continue
		}
		alias := c.alias(lo, path, "The diagram")
		if alias != "" {
			if drawn[alias] {
				c.add(join(path, "alias"), "The diagram", "The alias «%s» is already used by another table", alias)
			}
			drawn[alias] = true
		}
		c.integer(lo, "datasource_id", path, "The diagram")
	}
	pv, present := d["positions"]
	if !present || pv == nil {
		return
	}
	positions, isObject := pv.(map[string]any)
	if !isObject {
		c.add("diagram.positions", "The diagram", "«positions» must be an object that gives each table its place")
		return
	}
	// one place for each table drawn: the model's (at most MaxTables) and the loose ones (as many)
	if len(positions) > 2*MaxTables {
		c.add("diagram.positions", "The diagram", "There are more than %d positions in «positions»", 2*MaxTables)
		return
	}
	for _, alias := range sortedKeys(positions) {
		path := join("diagram.positions", alias)
		if !drawn[alias] {
			c.add(path, "The diagram", "There is no table «%s» in the model: remove its position", alias)
			continue
		}
		po, _ := c.object(positions[alias], path, "The diagram", "x", "y", "w")
		if po == nil {
			continue
		}
		for _, axis := range []string{"x", "y"} {
			n, isNum := po[axis].(json.Number)
			f, err := 0.0, error(nil)
			if isNum {
				f, err = n.Float64()
			}
			if !isNum || err != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > MaxDiagramCoord {
				c.add(join(path, axis), "The diagram", "«%s» must be a number between -%.0f and %.0f", axis, MaxDiagramCoord, MaxDiagramCoord)
			}
		}
		// the width is optional: a card nobody widened has none
		if wv, has := po["w"]; has && wv != nil {
			n, isNum := wv.(json.Number)
			f, err := 0.0, error(nil)
			if isNum {
				f, err = n.Float64()
			}
			if !isNum || err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < MinCardWidth || f > MaxCardWidth {
				c.add(join(path, "w"), "The diagram", "«w» must be a number between %d and %d", MinCardWidth, MaxCardWidth)
			}
		}
	}
}

// levelExists: an attribute's name, or `<attribute>.<level>` of one with dates.
func levelExists(s string, attrs map[string]Attribute) bool {
	if _, ok := attrs[s]; ok {
		return true
	}
	// as the engine reads it: the level is what follows the LAST dot (an attribute's name may hold dots)
	i := strings.LastIndex(s, ".")
	if i < 0 {
		return false
	}
	name, level := s[:i], s[i+1:]
	if a, ok := attrs[name]; !ok || !a.Dates {
		return false
	}
	for _, l := range DateLevels {
		if l == level {
			return true
		}
	}
	return false
}

// attributeOf is the attribute a name stands for: the attribute itself, or the one whose date level it is.
func attributeOf(s string, attrs map[string]Attribute) Attribute {
	if a, ok := attrs[s]; ok {
		return a
	}
	name := s
	if i := strings.LastIndex(s, "."); i >= 0 {
		name = s[:i]
	}
	return attrs[name]
}

// BeyondMany says whether a table is reached through a many-to-many join: its own, or one of the tables on its way to
// the facts. What is across one has several rows for a fact row, so a question that groups or filters by it counts a
// fact row once in each group, and the materialized table (one row for each fact row) does not hold it.
func (d *Definition) BeyondMany(alias string) bool {
	byAlias := map[string]Table{}
	for _, t := range d.Tables {
		byAlias[t.Alias] = t
	}
	for steps := 0; steps <= len(d.Tables); steps++ {
		t, ok := byAlias[alias]
		if !ok || t.Join == nil {
			return false
		}
		if t.Join.Many {
			return true
		}
		alias = t.Join.From
	}
	return false // a circle: said by joinTree
}

// NeedsTables says whether a question cannot be asked of the materialized table and must read the model's own tables:
// it names (as an attribute of its rows or columns, or in a filter) an attribute that is beyond a many-to-many join, or
// the model has a row rule on one. The wide table has a row for each fact row and holds none of them. `filters` are the
// filters as they came, raw: only their `attribute` is read.
func (d *Definition) NeedsTables(attributes, columns []string, filters []json.RawMessage) bool {
	attrs := map[string]Attribute{}
	for _, a := range d.Attributes {
		attrs[a.Name] = a
	}
	beyond := func(name string) bool {
		a, ok := attrs[name]
		if !ok {
			base, _, _ := strings.Cut(name, ".")
			a, ok = attrs[base]
		}
		return ok && d.BeyondMany(a.Table)
	}
	for _, r := range d.RowRules {
		if beyond(r.Attribute) {
			return true
		}
	}
	for _, n := range append(append([]string{}, attributes...), columns...) {
		if beyond(n) {
			return true
		}
	}
	for _, raw := range filters {
		var f struct {
			Attribute string `json:"attribute"`
		}
		if json.Unmarshal(raw, &f) == nil && beyond(f.Attribute) {
			return true
		}
	}
	return false
}

// manyJoins checks the many-to-many joins: at most MaxManyJoins, and none from a table that is itself beyond one (one
// bridge on a path keeps the meaning simple).
func (c *checker) manyJoins(def *Definition) {
	count := 0
	for i, t := range def.Tables {
		if t.Join == nil || !t.Join.Many {
			continue
		}
		count++
		path := join(join(index("tables", i), "join"), "many")
		it := "table «" + t.Alias + "»"
		if count > MaxManyJoins {
			c.add(path, it, "A model has at most %d many-to-many joins", MaxManyJoins)
		}
		if def.BeyondMany(t.Join.From) {
			c.add(path, it, "«%s» is already beyond a many-to-many join: there is one bridge on a path, so a many-to-many join cannot start from it", t.Join.From)
		}
	}
}

// joinTree checks that every dimension joins from a table of the model and that the joins make
// a tree from the facts: a table whose chain of «from» does not end at the facts is in a cycle
// (or hangs from one), and a table has one «from», so there is one path between two tables.
func (c *checker) joinTree(def *Definition, aliases map[string]bool) {
	from := map[string]string{}
	for i, t := range def.Tables {
		if t.Alias == "" || t.Join == nil || t.Join.From == "" {
			continue
		}
		path := join(join(index("tables", i), "join"), "from")
		it := "table «" + t.Alias + "»"
		switch {
		case !aliases[t.Join.From]:
			c.add(path, it, "There is no table «%s» in the model to join from", t.Join.From)
		case t.Join.From == t.Alias:
			c.add(path, it, "A table cannot join from itself")
		default:
			from[t.Alias] = t.Join.From
		}
	}
	if def.Facts == nil || def.Facts.Alias == "" {
		return
	}
	for i, t := range def.Tables {
		if t.Alias == "" || from[t.Alias] == "" {
			continue
		}
		cur, steps := t.Alias, 0
		for cur != def.Facts.Alias && steps <= len(def.Tables) {
			next, ok := from[cur]
			if !ok {
				// its chain ends at a table that has a problem of its own (said above)
				cur = def.Facts.Alias
				break
			}
			cur = next
			steps++
		}
		if cur != def.Facts.Alias {
			c.add(join(join(index("tables", i), "join"), "from"), "table «"+t.Alias+"»",
				"The joins go round in a circle and never reach the facts: every table must join, through others if need be, from the facts")
		}
	}
}

// DatasourceRef is a datasource a model names, with where it is named.
type DatasourceRef struct {
	Path string
	Item string
	ID   int64
	// Alias is the table's, for the facts and the dimensions; Rule is the row rule's number, from 1, for
	// a permissions datasource: neither for anything else
	Alias string
	Rule  int
}

// Datasources lists the datasources a model names: the facts', the dimensions' and the
// permissions' of its row rules.
func (d *Definition) Datasources() []DatasourceRef {
	var out []DatasourceRef
	if d.Facts != nil && d.Facts.DatasourceID != 0 {
		out = append(out, DatasourceRef{Path: "facts.datasource_id", Item: "The facts", ID: d.Facts.DatasourceID, Alias: d.Facts.Alias})
	}
	for i, t := range d.Tables {
		out = append(out, DatasourceRef{Path: join(index("tables", i), "datasource_id"), Item: "table «" + t.Alias + "»", ID: t.DatasourceID, Alias: t.Alias})
	}
	for i, r := range d.RowRules {
		out = append(out, DatasourceRef{Path: join(join(index("row_rules", i), "permissions"), "datasource_id"),
			Item: "row rule on «" + r.Attribute + "»", ID: r.Permissions.DatasourceID, Rule: i + 1})
	}
	return out
}

// CheckAccess looks up what a model names in the catalog, for the person who saves it: every
// datasource must exist and be readable by them (VIEW on its folder), and the folder a
// materialized model writes to must exist and be one they may write in (EDIT). A datasource
// that does not exist and one they may not read are said alike, so that a save does not tell
// what is there to someone who may not see it.
func CheckAccess(ctx context.Context, c *perm.Checker, q perm.Querier, def *Definition) ([]Problem, error) {
	refs := def.Datasources()
	var problems []Problem
	if len(refs) > 0 {
		ids := make([]int64, 0, len(refs))
		for _, r := range refs {
			ids = append(ids, r.ID)
		}
		rows, err := q.Query(ctx, `SELECT id, project_id FROM datasources WHERE id = ANY($1)`, ids)
		if err != nil {
			return nil, err
		}
		folder := map[int64]int64{}
		for rows.Next() {
			var id, project int64
			if err := rows.Scan(&id, &project); err != nil {
				rows.Close()
				return nil, err
			}
			folder[id] = project
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		may := map[int64]bool{}
		for _, r := range refs {
			project, found := folder[r.ID]
			ok := false
			if found {
				seen, known := may[project]
				if !known {
					var err error
					if seen, err = c.Has(ctx, project, perm.View); err != nil {
						return nil, err
					}
					may[project] = seen
				}
				ok = seen
			}
			if !ok {
				problems = append(problems, Problem{Path: r.Path, Item: r.Item,
					Message: fmt.Sprintf("There is no datasource %d that you may read", r.ID)})
			}
		}
	}
	if def.Materialized != nil && def.Materialized.ProjectID != 0 {
		var one int
		err := q.QueryRow(ctx, `SELECT 1 FROM projects WHERE id = $1`, def.Materialized.ProjectID).Scan(&one)
		ok := err == nil
		if ok {
			if ok, err = c.Has(ctx, def.Materialized.ProjectID, perm.Edit); err != nil {
				return nil, err
			}
		} else if !isNoRows(err) {
			return nil, err
		}
		if !ok {
			problems = append(problems, Problem{Path: "materialized.project_id", Item: "The materialized table",
				Message: fmt.Sprintf("There is no folder %d that you may write in", def.Materialized.ProjectID)})
		}
	}
	sort.SliceStable(problems, func(i, j int) bool { return problems[i].Path < problems[j].Path })
	return problems, nil
}

// sortBy checks the `sort_by` of the attributes, once every attribute is known: it names an attribute (or a date level of
// one that has dates) of the SAME table, which is not the attribute itself and has no `sort_by` of its own (no chain). The
// same table means no other table is read for the order, so which tables a question needs does not change.
func (c *checker) sortBy(def *Definition, attrs map[string]Attribute) {
	for i, a := range def.Attributes {
		if a.SortBy == "" {
			continue
		}
		path, it := join(index("attributes", i), "sort_by"), "attribute «"+a.Name+"»"
		if !levelExists(a.SortBy, attrs) {
			c.add(path, it, "«%s» is no attribute of the model, nor a date level of one that has «dates»: a date level is written <attribute>.<%s>",
				a.SortBy, strings.Join(DateLevels, "|"))
			continue
		}
		target := attributeOf(a.SortBy, attrs)
		switch {
		case target.Name == a.Name && a.SortBy == a.Name:
			c.add(path, it, "An attribute cannot be ordered by itself")
		case target.Name == a.Name:
			c.add(path, it, "An attribute cannot be ordered by a date level of itself: «%s»", a.SortBy)
		case target.Table != a.Table:
			c.add(path, it, "«%s» is of table «%s» and this attribute of «%s»: an attribute is ordered by one of its own table", a.SortBy, target.Table, a.Table)
		case target.SortBy != "":
			c.add(path, it, "«%s» is itself ordered by «%s»: an order does not follow a chain, name the last attribute", target.Name, target.SortBy)
		case def.BeyondMany(a.Table):
			c.add(path, it, "An attribute beyond a many-to-many join cannot be ordered by another: a fact row has several values of both, and which key goes with which name is not told")
		}
	}
}
