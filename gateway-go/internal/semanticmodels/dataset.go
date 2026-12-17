package semanticmodels

// What a dataset of a report or a dashboard asks of a model (docs/specs/semantic-model-consumers.md, «The dataset from a
// model»): its names checked against the published version, the closest name said for one that is gone, and the columns
// the engine's describe answers turned into the report's field types. The gateway reads no formula here: what needs the
// measure language comes from the engine.

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// DatasetQuestion is the part of a dataset's source the model has to know.
type DatasetQuestion struct {
	Attributes, Measures []string
	// Filters are the attributes the filters name, in order; Sort what the dataset sorts by.
	Filters, Sort []string
}

// Closest is the name of `known` nearest to `name` (case ignored), or "" when none is near enough to be what was meant.
func Closest(name string, known []string) string {
	best, bestScore := "", -1.0
	low := strings.ToLower(name)
	for _, k := range known {
		if score := similarity(low, strings.ToLower(k)); score >= 0.6 && score > bestScore {
			best, bestScore = k, score
		}
	}
	return best
}

// similarity is 1 for equal texts and 0 for texts with nothing in common: one less the edits between them over the
// length of the longer.
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	n := len(ra)
	if len(rb) > n {
		n = len(rb)
	}
	if n == 0 {
		return 1
	}
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return 1 - float64(prev[len(rb)])/float64(n)
}

// CheckDataset says what is wrong with the names of a dataset's question, in one sentence, or "": a name the model does
// not have (with the closest it has), a name twice, a date level of an attribute with no dates, a measure where an
// attribute goes, a sort by what the dataset does not ask. The model is the published version's shape.
func (d *Definition) CheckDataset(q DatasetQuestion) string {
	attrs := map[string]Attribute{}
	attributeNames := make([]string, 0, len(d.Attributes))
	for _, a := range d.Attributes {
		attrs[a.Name] = a
		attributeNames = append(attributeNames, a.Name)
		if a.Dates {
			for _, l := range DateLevels {
				attributeNames = append(attributeNames, a.Name+"."+l)
			}
		}
	}
	measures := map[string]bool{}
	measureNames := make([]string, 0, len(d.Measures))
	for _, m := range d.Measures {
		measures[m.Name] = true
		measureNames = append(measureNames, m.Name)
	}
	missing := func(name, noun, other string, known []string, isOther bool) string {
		switch {
		case isOther:
			return fmt.Sprintf("«%s» is %s of the model, not %s", name, a(other), a(noun))
		case utf8.RuneCountInString(name) == 0:
			return "a name is empty"
		}
		if base, _, found := strings.Cut(name, "."); found && noun == "attribute" {
			if a, ok := attrs[base]; ok && !a.Dates {
				return fmt.Sprintf("the attribute «%s» has no date levels: «%s» is not one of its names", base, name)
			}
		}
		msg := fmt.Sprintf("the model has no %s «%s»", noun, name)
		if c := Closest(name, known); c != "" {
			msg += fmt.Sprintf(" (the closest is «%s»)", c)
		}
		return msg
	}
	isAttribute := func(name string) bool { return levelExists(name, attrs) }
	seen := map[string]bool{}
	for _, n := range q.Attributes {
		switch {
		case seen[n]:
			return fmt.Sprintf("it names «%s» twice", n)
		case !isAttribute(n):
			return missing(n, "attribute", "measure", attributeNames, measures[n])
		}
		seen[n] = true
	}
	for _, n := range q.Measures {
		switch {
		case seen[n]:
			return fmt.Sprintf("it names «%s» twice", n)
		case !measures[n]:
			return missing(n, "measure", "attribute", measureNames, isAttribute(n))
		}
		seen[n] = true
	}
	for _, n := range q.Filters {
		if !isAttribute(n) {
			return "a filter: " + missing(n, "attribute", "measure", attributeNames, measures[n])
		}
	}
	for _, n := range q.Sort {
		if !seen[n] {
			return fmt.Sprintf("it sorts by «%s», which it does not ask: sort by one of its attributes or measures", n)
		}
	}
	return ""
}

// Column is a column of the answer a question would have, as the engine's describe says it.
type Column struct {
	Name   string
	Kind   string // the compile's type: text, int, float, bool, date, datetime
	Format string
	// ReportFormat is the Format when a report may write it (at most 64 characters, a pattern the reports read), else "": the
	// engine says it, the one that reads patterns. It is what a dataset's fields carry.
	ReportFormat string
	Role         string // attribute or measure
	// Reagg is how a measure may be rolled up by a consumer (sum, min, max); "" is never re-aggregated.
	Reagg string
	// Many: an attribute beyond a many-to-many join.
	Many bool
}

// Described is the engine's describe: the columns, in the order attributes then measures.
type Described struct {
	Columns  []Column
	Warnings []json.RawMessage
}

// ParseDescribed reads the answer of the engine's /semantic/describe.
func ParseDescribed(raw []byte) (*Described, error) {
	var in struct {
		Columns []struct {
			Name         string  `json:"name"`
			Kind         string  `json:"kind"`
			Format       *string `json:"format"`
			ReportFormat *string `json:"report_format"`
			Role         string  `json:"role"`
			Reagg        *string `json:"reagg"`
			Many         bool    `json:"many"`
		} `json:"columns"`
		Warnings []json.RawMessage `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("the engine's describe: %w: %.200s", err, raw)
	}
	out := &Described{Warnings: in.Warnings}
	for _, c := range in.Columns {
		col := Column{Name: c.Name, Kind: c.Kind, Role: c.Role, Many: c.Many}
		if c.Format != nil {
			col.Format = *c.Format
		}
		if c.ReportFormat != nil {
			col.ReportFormat = *c.ReportFormat
		}
		if c.Reagg != nil {
			col.Reagg = *c.Reagg
		}
		if c.Name == "" || (c.Role != "attribute" && c.Role != "measure") {
			return nil, fmt.Errorf("the engine's describe: a column that is not one: %.200s", raw)
		}
		out.Columns = append(out.Columns, col)
	}
	return out, nil
}

// FieldType is the report's type of a column of the model's kind: text, whole, decimal, date, date-time, condition.
func FieldType(kind string) string {
	switch kind {
	case "text":
		return "string"
	case "int":
		return "integer"
	case "float":
		return "float"
	case "bool":
		return "boolean"
	case "date":
		return "date"
	case "datetime":
		return "datetime"
	}
	return "other"
}

// a is a noun with its article.
func a(noun string) string {
	if strings.ContainsRune("aeiou", rune(noun[0])) {
		return "an " + noun
	}
	return "a " + noun
}
