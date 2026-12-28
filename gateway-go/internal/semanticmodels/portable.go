package semanticmodels

// A model as a file (docs/specs/semantic-model-git.md): what its JSON holds that names an object
// of the catalog (a datasource, a folder), read at the four known places, and the columns it
// reads from each datasource. Nothing here touches the database: the API turns the sites into
// labels when it exports, and into the ids of another installation when it imports.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// The file's constants.
const (
	// FileFormat is the `format` of a model's file.
	FileFormat = "tabularia.semantic-model"
	// FileVersion is the `format_version` this code reads and writes; a later one is refused.
	FileVersion = 1
	// FileMax is the largest file, in bytes (as a flow's).
	FileMax = 5 << 20
	// FileSuffix ends the name of a model's file, in a download and in a repository.
	FileSuffix = ".tabularia-semantic-model.json"
)

// The kinds of object a model names, and the roles that make the matching stricter or say what a
// folder is for.
const (
	KindDatasource = "datasource"
	KindFolder     = "folder"
	// RolePermissions: the datasource of a row rule's permissions. It decides who sees which rows, so
	// a namesake in another folder is never guessed.
	RolePermissions = "row_rule_permissions"
	// RoleMaterialized: the folder a materialized model writes to.
	RoleMaterialized = "materialized"
)

// What in a model holds the id of an object (Site.Place).
const (
	PlaceFacts        = "facts"
	PlaceTable        = "table"
	PlaceLoose        = "loose"
	PlaceRule         = "row_rule"
	PlaceMaterialized = "materialized"
)

// Site is one place of the model's JSON that holds the id of an object.
type Site struct {
	// Path is where it is, as a problem says it (`tables[1].datasource_id`).
	Path string
	Kind string
	ID   int64
	Role string
	// Item says in words what holds it, for a sentence.
	Item string
	// Place is what holds it as a page says it in its own language, and Name the table or the attribute it is about.
	Place string
	Name  string

	m   map[string]any
	key string
}

// Ref is the key the file's references and the matching go by: `datasource:41`.
func (s *Site) Ref() string { return fmt.Sprintf("%s:%d", s.Kind, s.ID) }

// Set writes the id of another installation's object in place.
func (s *Site) Set(id int64) { s.m[s.key] = json.Number(strconv.FormatInt(id, 10)) }

// DecodeDefinition reads a model's JSON keeping its numbers as they are written.
func DecodeDefinition(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("more than one value")
	}
	o, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("not an object")
	}
	return o, nil
}

func idOf(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil && i > 0
}

func object(v any) map[string]any {
	o, _ := v.(map[string]any)
	return o
}

// Sites lists, in a fixed order, every id a decoded model holds: the facts', the tables', the
// loose tables of the diagram, the row rules' permissions, and the materialized folder. The model's
// shape is closed (Check refuses a field it does not know), so they are read at known paths and
// not found by walking. A place with no id (a draft's mistake) is not listed.
func Sites(def map[string]any) []*Site {
	var out []*Site
	add := func(m map[string]any, key, path, item, kind, role, place, name string) {
		if m == nil {
			return
		}
		if id, ok := idOf(m[key]); ok {
			out = append(out, &Site{Path: path, Kind: kind, ID: id, Role: role, Item: item, Place: place, Name: name, m: m, key: key})
		}
	}
	if f := object(def["facts"]); f != nil {
		add(f, "datasource_id", "facts.datasource_id", "The facts", KindDatasource, "", PlaceFacts, "")
	}
	if l, ok := def["tables"].([]any); ok {
		for i, t := range l {
			to := object(t)
			alias, _ := to["alias"].(string)
			add(to, "datasource_id", index("tables", i)+".datasource_id", "table «"+alias+"»", KindDatasource, "", PlaceTable, alias)
		}
	}
	if d := object(def["diagram"]); d != nil {
		if l, ok := d["loose"].([]any); ok {
			for i, t := range l {
				to := object(t)
				alias, _ := to["alias"].(string)
				add(to, "datasource_id", index("diagram.loose", i)+".datasource_id", "table «"+alias+"» of the diagram", KindDatasource, "", PlaceLoose, alias)
			}
		}
	}
	if l, ok := def["row_rules"].([]any); ok {
		for i, r := range l {
			ro := object(r)
			attr, _ := ro["attribute"].(string)
			add(object(ro["permissions"]), "datasource_id", index("row_rules", i)+".permissions.datasource_id",
				"row rule on «"+attr+"»", KindDatasource, RolePermissions, PlaceRule, attr)
		}
	}
	if m := object(def["materialized"]); m != nil {
		add(m, "project_id", "materialized.project_id", "The materialized table", KindFolder, RoleMaterialized, PlaceMaterialized, "")
	}
	return out
}

// RefOf is what every site of one object has in common: a table in two roles (the same datasource
// under two aliases) shares one reference. A datasource that is also a row rule's permissions
// takes that role, the stricter one.
type RefOf struct {
	Ref   string
	Kind  string
	ID    int64
	Role  string
	Sites []*Site
}

// References groups the sites by object, in the order they were first met.
func References(sites []*Site) []*RefOf {
	var out []*RefOf
	by := map[string]*RefOf{}
	for _, s := range sites {
		r, ok := by[s.Ref()]
		if !ok {
			r = &RefOf{Ref: s.Ref(), Kind: s.Kind, ID: s.ID}
			by[r.Ref] = r
			out = append(out, r)
		}
		if s.Role == RolePermissions || r.Role == "" {
			r.Role = s.Role
		}
		r.Sites = append(r.Sites, s)
	}
	return out
}

// Strict says a reference may never be matched by a lone namesake.
func (r *RefOf) Strict() bool { return r.Role == RolePermissions }

// formulaColumn is a column a formula names: `[alias.column]`.
var formulaColumn = regexp.MustCompile(`\[([A-Za-z0-9_]+)\.([^\[\]]+)\]`)

// Uses says, for each datasource a decoded model names, the columns it reads from it: the keys of
// its joins (on both sides), the columns of its attributes, the columns its formulas name
// (`[alias.column]`) and the two columns of each row rule's permissions. Sorted, each once.
func Uses(def map[string]any) map[int64][]string {
	alias := map[string]int64{}
	if f := object(def["facts"]); f != nil {
		if a, _ := f["alias"].(string); a != "" {
			if id, ok := idOf(f["datasource_id"]); ok {
				alias[a] = id
			}
		}
	}
	tables, _ := def["tables"].([]any)
	for _, t := range tables {
		to := object(t)
		if a, _ := to["alias"].(string); a != "" {
			if id, ok := idOf(to["datasource_id"]); ok {
				alias[a] = id
			}
		}
	}
	got := map[int64]map[string]bool{}
	use := func(ds int64, column string) {
		if ds == 0 || strings.TrimSpace(column) == "" {
			return
		}
		if got[ds] == nil {
			got[ds] = map[string]bool{}
		}
		got[ds][column] = true
	}
	for _, t := range tables {
		to := object(t)
		a, _ := to["alias"].(string)
		j := object(to["join"])
		from, _ := j["from"].(string)
		pairs, _ := j["on"].([]any)
		for _, p := range pairs {
			pair, ok := p.([]any)
			if !ok || len(pair) != 2 {
				continue
			}
			left, _ := pair[0].(string)
			right, _ := pair[1].(string)
			use(alias[from], left)
			use(alias[a], right)
		}
	}
	formula := func(text string) {
		for _, m := range formulaColumn.FindAllStringSubmatch(text, -1) {
			if ds, known := alias[m[1]]; known {
				use(ds, m[2])
			}
		}
	}
	attrs, _ := def["attributes"].([]any)
	for _, a := range attrs {
		ao := object(a)
		table, _ := ao["table"].(string)
		if column, _ := ao["column"].(string); column != "" {
			use(alias[table], column)
		}
		if e, _ := ao["expression"].(string); e != "" {
			formula(e)
		}
	}
	measures, _ := def["measures"].([]any)
	for _, m := range measures {
		if e, _ := object(m)["expression"].(string); e != "" {
			formula(e)
		}
	}
	rules, _ := def["row_rules"].([]any)
	for _, r := range rules {
		p := object(object(r)["permissions"])
		if id, ok := idOf(p["datasource_id"]); ok {
			who, _ := p["who"].(string)
			value, _ := p["value"].(string)
			use(id, who)
			use(id, value)
		}
	}
	out := map[int64][]string{}
	for ds, cols := range got {
		for c := range cols {
			out[ds] = append(out[ds], c)
		}
		sort.Strings(out[ds])
	}
	return out
}

// FileRef is a reference as the file says it: what the object was called where the file was made.
type FileRef struct {
	Ref    string   `json:"ref"`
	Kind   string   `json:"kind"`
	ID     *int64   `json:"id,omitempty"`
	Name   *string  `json:"name,omitempty"`
	Folder []string `json:"folder,omitempty"`
	Role   string   `json:"role,omitempty"`
	Uses   []string `json:"uses,omitempty"`
}

// FileModel is the `model` of a file: the name and the description as they are when it is made,
// and the definition as it is in the designer.
type FileModel struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Definition  any    `json:"definition"`
}

// File is a model as a JSON file.
type File struct {
	Format        string            `json:"format"`
	FormatVersion int               `json:"format_version"`
	ExportedFrom  map[string]string `json:"exported_from"`
	Model         FileModel         `json:"model"`
	References    []FileRef         `json:"references"`
}

// Marshal writes a file as it is kept: indented, the definition's keys sorted (it is decoded to
// maps), no time, and a formula's `<`, `>` and `&` as they are (a review of a formula in a diff
// is what the file is for). Two files of the same version are the same bytes.
func (f *File) Marshal() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	return b.Bytes(), nil // Encode ends with a line break
}

// Parsed is a file that was read and found to be a model's.
type Parsed struct {
	ExportedFrom map[string]string
	Name         string
	Description  string
	// Definition is the model's definition as the file has it, decoded, its numbers as written
	Definition map[string]any
	References map[string]FileRef
}

// Unreadable is a file that is not a model's, or one this code does not read: a sentence for the
// person (422).
type Unreadable struct{ Detail string }

func (u *Unreadable) Error() string { return u.Detail }

// Parse reads a model's file. It refuses what is not one, one of a later format, and a model with no
// definition; the keys of `model` it does not know are ignored, and written back by nothing.
func Parse(raw []byte) (*Parsed, error) {
	var top map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return nil, &Unreadable{"This is not a Tabularia semantic model's file"}
	}
	if o, ok := generic.(map[string]any); !ok || o["format"] != FileFormat {
		return nil, &Unreadable{"This is not a Tabularia semantic model's file"}
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, &Unreadable{"This is not a Tabularia semantic model's file"}
	}
	var version json.Number
	if err := json.Unmarshal(top["format_version"], &version); err != nil {
		return nil, &Unreadable{"This is not a Tabularia semantic model's file"}
	}
	if v, err := version.Int64(); err != nil || v < 1 || v > FileVersion {
		return nil, &Unreadable{fmt.Sprintf("This model's file is of a later format (%s) than this Tabularia reads (%d): upgrade Tabularia to import it",
			version.String(), FileVersion)}
	}
	var model struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Definition  json.RawMessage `json:"definition"`
	}
	if m, ok := top["model"]; !ok || json.Unmarshal(m, &model) != nil {
		return nil, &Unreadable{"The file holds no model"}
	}
	// the database refuses a NUL in a text: a sentence here, not a failure there
	if strings.ContainsRune(model.Name, 0) || strings.ContainsRune(model.Description, 0) {
		return nil, &Unreadable{"The file's model has a name or a description with a NUL character"}
	}
	def, err := DecodeDefinition(model.Definition)
	if err != nil {
		return nil, &Unreadable{"The file's model has no definition"}
	}
	p := &Parsed{Name: strings.TrimSpace(model.Name), Description: model.Description, Definition: def,
		ExportedFrom: map[string]string{}, References: map[string]FileRef{}}
	if from, ok := top["exported_from"]; ok {
		var strs map[string]string
		if json.Unmarshal(from, &strs) == nil {
			p.ExportedFrom = strs
		}
	}
	if refs, ok := top["references"]; ok {
		var list []FileRef
		if json.Unmarshal(refs, &list) == nil {
			for _, r := range list {
				p.References[r.Ref] = r
			}
		}
	}
	return p, nil
}
