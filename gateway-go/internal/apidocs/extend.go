package apidocs

// The routes only the Go gateway has. The Python gateway is no longer extended, so
// openapi.json (its FastAPI schema) cannot describe them: the api package declares each one as
// an Op, its bodies and answers as Go values, and Build writes them into the schema. The
// schemas of those values are drawn from the Go types by reflection, so a field added to a
// struct is in the reference at once and the two cannot drift.

import (
	"encoding"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// Auth is how a route knows who calls it.
type Auth int

const (
	// AuthSession is a session cookie or a Bearer `tab_…` API token (the default).
	AuthSession Auth = iota
	// AuthAdmin is AuthSession, and the person must be an administrator.
	AuthAdmin
	// AuthNone needs no sign-in at all: the description says what is checked instead.
	AuthNone
	// AuthPod is the token of a pod Tabularia started (a data API's, a stream consumer's).
	AuthPod
)

// Param is a query parameter (or a path parameter whose type is not the default one).
type Param struct {
	Name        string
	Type        string // "string" (default), "integer", "number", "boolean"
	Description string
	Required    bool
	Enum        []any // strings, or numbers for an integer parameter
}

// Raw is a JSON schema written by hand, for the few bodies that are not a Go type (a file
// upload, a stream of bytes).
type Raw map[string]any

// Resp is one answer of an operation.
type Resp struct {
	Code        int
	Description string
	Body        any    // a Go value whose type gives the schema, a Raw, or nil: no content
	Media       string // "application/json" when empty
}

// Op is the documentation of one route: one path and one method.
type Op struct {
	Method      string
	Path        string
	Tag         string
	Summary     string
	Description string
	Auth        Auth
	// PathTypes sets the type of a path parameter: «integer» for the names ending in «_id»
	// and «version», «string» for the others, unless it says otherwise.
	PathTypes map[string]string
	Query     []Param
	Body      any // the JSON body: a Go value whose type gives the schema, or a Raw
	// BodyRequired names the fields of the body a request must have. A body's schema never
	// lists a field as required on its own: a Go struct that is decoded has no «required»,
	// and most of its fields are optional or have a default. The handler says which are needed.
	BodyRequired []string
	// ReadOnlyOK is a POST that only reads, which a read-only API token may make: the others
	// that change something refuse such a token with 403.
	ReadOnlyOK   bool
	BodyMedia    string // "application/json" when empty
	BodyOptional bool
	// NoPathValidation is a route that does not read its numeric path parameters as FastAPI does: a
	// text that is no number is a 404 (or a 401), not a 422.
	NoPathValidation bool
	Responses        []Resp
}

// Extra is what the Go gateway adds to the Python schema.
type Extra struct {
	Ops []Op
	// Types are Go types that are the answer of a Python route the Go gateway also serves: the
	// component of the same name in openapi.json gets the properties it lacks.
	Types []any
	// Aliases are the same for a component of another name (a Go type named differently from
	// the Python model). A type of the same name as a Python component that is in neither list
	// is another thing: it is written under its own name, with «Go» added.
	Aliases []Alias
	// Patches change an operation the Python schema has, where the Go gateway serves it
	// differently. Only a patch may touch one: an Op on a Python path and method is an error.
	Patches []Patch
}

// Alias says that a Go type's properties belong to a Python component.
type Alias struct {
	Type      any
	Component string
}

// Patch is what the Go gateway changes of a Python route.
type Patch struct {
	Method, Path string
	Description  string // added after the Python one
	Query        []Param
	Responses    []Resp // added; an answer of the same code is replaced
}

// Report says what Build did to the Python components.
type Report struct {
	Added      map[string][]string // component → properties the Go type has and the schema lacked
	PythonOnly map[string][]string // component → properties of the schema the Go type does not have
	Created    []string            // components that did not exist
}

type ErrorDetail struct {
	Detail string `json:"detail"`
}

// errorComponent is the name of the component every refusal of the form {"detail": "…"} refers to.

// Err is an answer {"detail": "…"}: how the gateway refuses.
func Err(code int, description string) Resp {
	return Resp{Code: code, Description: description, Body: ErrorDetail{}}
}

// Invalid is the 422 of a body that does not fit its schema, in FastAPI's own form.
func Invalid() Resp {
	return Resp{Code: 422, Description: "Validation Error", Body: Raw{"$ref": "#/components/schemas/HTTPValidationError"}}
}

// OK is a 200 with a body.
func OK(body any) Resp { return Resp{Code: 200, Description: "Successful Response", Body: body} }

// NoContent is a 204.
func NoContent() Resp { return Resp{Code: 204, Description: "Successful Response"} }

// ---- schemas from Go types ----

type typeMode struct {
	t    reflect.Type
	body bool
}

type generator struct {
	comps    map[string]pyjson.Object
	order    []string
	byType   map[typeMode]string
	owner    map[string]typeMode
	declared map[reflect.Type]string // Go type → the Python component it is
	reserved map[string]bool         // the Python schema's components
	body     bool                    // drawing a request's body: nothing is required
	byName   map[reflect.Type]pyjson.Object
}

func newGenerator() *generator {
	return &generator{comps: map[string]pyjson.Object{}, byType: map[typeMode]string{}, owner: map[string]typeMode{},
		declared: map[reflect.Type]string{}, reserved: map[string]bool{}, byName: map[reflect.Type]pyjson.Object{}}
}

func o(kv ...any) pyjson.Object {
	out := make(pyjson.Object, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, pyjson.KV{Key: kv[i].(string), Value: kv[i+1]})
	}
	return out
}

var (
	timeType    = reflect.TypeOf(time.Time{})
	rawJSONType = reflect.TypeOf(json.RawMessage{})
	objectType  = reflect.TypeOf(pyjson.Object{})
	intType     = reflect.TypeOf(pyjson.Int(""))
	marshaler   = reflect.TypeOf((*json.Marshaler)(nil)).Elem()
	textMarsh   = reflect.TypeOf((*encoding.TextMarshaler)(nil)).Elem()
	nameChars   = regexp.MustCompile(`[^A-Za-z0-9_]+`)
)

// componentName is a Go type's name in the components: a Python component's if the type is
// declared to be it; else the type's own for the api package's, the package's before it for the
// others (Column, Settings, Source… say too little alone); «Go» after it where a Python
// component has that name (another thing of the same name); and where a type is drawn both for a
// body and for an answer, the second one is told by its suffix.
func (g *generator) componentName(t reflect.Type) string {
	if c, ok := g.declared[t]; ok {
		return c
	}
	name := strings.Trim(nameChars.ReplaceAllString(t.Name(), "_"), "_")
	pkg := t.PkgPath()
	if pkg = pkg[strings.LastIndex(pkg, "/")+1:]; pkg != "api" && pkg != "apidocs" && pkg != "" {
		name = pkg + "_" + name
	}
	if name != "" { // an unexported type is a component all the same
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	if g.reserved[name] {
		name += "Go"
	}
	if prev, taken := g.owner[name]; taken && prev.t != t {
		name += "_" + strings.ToLower(t.PkgPath()[strings.LastIndex(t.PkgPath(), "/")+1:])
	}
	if prev, taken := g.owner[name]; taken && prev != (typeMode{t, g.body}) {
		if g.body {
			name += "_Request"
		} else {
			name += "_Response"
		}
	}
	return name
}

// schema is the JSON schema of a Go type.
func (g *generator) schema(t reflect.Type) any {
	switch {
	case t == timeType:
		return o("type", "string", "format", "date-time")
	case t == rawJSONType:
		return o()
	case t == objectType:
		return o("type", "object")
	case t == intType:
		return o("type", "integer")
	}
	switch t.Kind() {
	case reflect.Ptr:
		return o("anyOf", []any{g.schema(t.Elem()), o("type", "null")})
	case reflect.Interface:
		return o()
	case reflect.Bool:
		return o("type", "boolean")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if t.Implements(textMarsh) {
			return o("type", "string")
		}
		return o("type", "integer")
	case reflect.Float32, reflect.Float64:
		return o("type", "number")
	case reflect.String:
		return o("type", "string")
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return o("type", "string", "format", "byte")
		}
		return o("type", "array", "items", g.schema(t.Elem()))
	case reflect.Map:
		if t.Elem().Kind() == reflect.Interface {
			return o("type", "object")
		}
		return o("type", "object", "additionalProperties", g.schema(t.Elem()))
	case reflect.Struct:
		if t.Name() == "" {
			return g.structSchema(t)
		}
		if t.Implements(marshaler) || reflect.PtrTo(t).Implements(marshaler) {
			return o() // written by hand: nothing to draw from
		}
		key := typeMode{t, g.body}
		if _, isPython := g.declared[t]; isPython {
			key.body = false // one component, whichever way it is first met
		}
		if name, ok := g.byType[key]; ok {
			return o("$ref", "#/components/schemas/"+name)
		}
		name := g.componentName(t)
		g.byType[key] = name
		g.owner[name] = key
		g.comps[name] = nil // taken: a type that holds itself refers to it
		g.order = append(g.order, name)
		saved := g.body
		g.body = key.body
		s := g.structSchema(t)
		g.body = saved
		g.comps[name] = s
		if _, ok := g.byName[t]; !ok {
			g.byName[t] = s
		}
		return o("$ref", "#/components/schemas/"+name)
	}
	return o()
}

// structSchema is an object schema from the fields encoding/json writes.
func (g *generator) structSchema(t reflect.Type) pyjson.Object {
	props := pyjson.Object{}
	var required []any
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			parts := strings.Split(tag, ",")
			name := parts[0]
			if f.Anonymous && name == "" {
				ft := f.Type
				if ft.Kind() == reflect.Ptr {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					walk(ft)
					continue
				}
			}
			if !f.IsExported() {
				continue
			}
			if name == "" {
				name = f.Name
			}
			omit, asString := false, false
			for _, p := range parts[1:] {
				switch p {
				case "omitempty", "omitzero":
					omit = true
				case "string":
					asString = true
				}
			}
			var s any
			if asString {
				s = o("type", "string")
			} else {
				s = g.schema(f.Type)
			}
			// a slice left nil is written as null: the field says so with `openapi:"nullable"`
			if f.Tag.Get("openapi") == "nullable" {
				s = o("anyOf", []any{s, o("type", "null")})
			}
			props = props.Set(name, s)
			if !omit {
				required = append(required, name)
			}
		}
	}
	walk(t)
	out := o("type", "object", "properties", props)
	if len(required) > 0 && !g.body {
		out = append(out, pyjson.KV{Key: "required", Value: required})
	}
	return out
}

// bodySchema is the schema of a body or of an answer: a Raw as it is, a Go value by its type.
func (g *generator) bodySchema(v any, body bool, required []string) any {
	if r, ok := v.(Raw); ok {
		return rawObject(r)
	}
	g.body = body
	defer func() { g.body = false }()
	s := g.schema(reflect.TypeOf(v))
	if len(required) > 0 {
		req := make([]any, len(required))
		for i, r := range required {
			req[i] = r
		}
		return o("allOf", []any{s}, "required", req)
	}
	return s
}

func rawObject(r map[string]any) pyjson.Object {
	keys := make([]string, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make(pyjson.Object, 0, len(keys))
	for _, k := range keys {
		out = append(out, pyjson.KV{Key: k, Value: rawValue(r[k])})
	}
	return out
}

// rawValue is a value of a Raw as pyjson writes it: the maps in it ordered, the lists walked.
func rawValue(v any) any {
	switch x := v.(type) {
	case Raw:
		return rawObject(x)
	case map[string]any:
		return rawObject(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = rawValue(e)
		}
		return out
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out
	}
	return v
}

// ---- operations ----

var nonWord = regexp.MustCompile(`\W`)

var snakeChars = regexp.MustCompile(`[^A-Za-z0-9]+`)

func snake(s string) string {
	return strings.ToLower(strings.Trim(snakeChars.ReplaceAllString(s, "_"), "_"))
}

// OperationID is FastAPI's: the summary, the path and the method, in snake case.
func (op Op) OperationID() string {
	return snake(op.Summary) + nonWord.ReplaceAllString(op.Path, "_") + "_" + strings.ToLower(op.Method)
}

var pathParam = regexp.MustCompile(`\{([^}]+)\}`)

func (op Op) pathType(name string) string {
	if t, ok := op.PathTypes[name]; ok {
		return t
	}
	if strings.HasSuffix(name, "_id") || name == "version" {
		return "integer"
	}
	return "string"
}

var statusText = map[int]string{
	400: "The request cannot be understood", 401: "Not signed in, or the token is not valid",
	403: "The person may not do this", 404: "Not found", 409: "Conflict with the current state",
	413: "The body is too large", 422: "Validation Error",
}

// readOnlyDetail is what a read-only token's refused request is told.
const readOnlyDetail = "Read-only token: this request changes data"

// changes says whether the operation changes something: what a read-only token is refused.
func (op Op) changes() bool {
	switch op.Method {
	case "GET", "HEAD", "OPTIONS":
		return false
	}
	return !op.ReadOnlyOK
}

// answers are the operation's answers, with the ones every route of its kind has: a 401 where it
// asks who calls, a 403 for who is not an administrator and for a read-only token, and a 422 of
// FastAPI's own form where a path parameter is a number or a body is read. Answers of the same
// code are one: their reasons joined, and their schemas where they differ.
func (op Op) answers() []Resp {
	resps := append([]Resp(nil), op.Responses...)
	add := func(r Resp) { resps = append(resps, r) }
	has := func(code int) bool {
		for _, r := range resps {
			if r.Code == code {
				return true
			}
		}
		return false
	}
	if op.Auth != AuthNone && !has(401) {
		add(Err(401, ""))
	}
	if op.Auth == AuthAdmin {
		add(Err(403, "The person is not an administrator"))
	}
	if (op.Auth == AuthSession || op.Auth == AuthAdmin) && op.changes() {
		add(Err(403, readOnlyDetail))
	}
	validated := op.Body != nil
	for _, m := range pathParam.FindAllStringSubmatch(op.Path, -1) {
		validated = validated || op.pathType(m[1]) == "integer" && !op.NoPathValidation
	}
	if validated {
		add(Invalid())
	}
	return resps
}

func (g *generator) operation(op Op) pyjson.Object {
	out := pyjson.Object{}
	set := func(k string, v any) { out = out.Set(k, v) }
	set("tags", []any{op.Tag})
	set("summary", op.Summary)
	desc := op.Description
	if op.Auth == AuthAdmin {
		if desc != "" {
			desc += "\n\n"
		}
		desc += "Administrators only."
	}
	if desc != "" {
		set("description", desc)
	}
	set("operationId", op.OperationID())
	switch op.Auth {
	case AuthSession, AuthAdmin:
		set("security", []any{o("_RequestToken", []any{})})
	case AuthPod:
		set("security", []any{o("PodToken", []any{})})
	case AuthNone:
		set("security", []any{})
	}
	var params []any
	for _, m := range pathParam.FindAllStringSubmatch(op.Path, -1) {
		params = append(params, o("name", m[1], "in", "path", "required", true, "schema", o("type", op.pathType(m[1]))))
	}
	for _, q := range op.Query {
		params = append(params, queryParameter(q))
	}
	if len(params) > 0 {
		set("parameters", params)
	}
	if op.Body != nil {
		media := op.BodyMedia
		if media == "" {
			media = "application/json"
		}
		set("requestBody", o("required", !op.BodyOptional, "content", o(media, o("schema", g.bodySchema(op.Body, true, op.BodyRequired)))))
	}
	set("responses", g.responses(op.answers()))
	return out
}

func queryParameter(q Param) pyjson.Object {
	typ := q.Type
	if typ == "" {
		typ = "string"
	}
	s := o("type", typ)
	if len(q.Enum) > 0 {
		s = append(s, pyjson.KV{Key: "enum", Value: append([]any(nil), q.Enum...)})
	}
	p := o("name", q.Name, "in", "query", "required", q.Required)
	if q.Description != "" {
		p = append(p, pyjson.KV{Key: "description", Value: q.Description})
	}
	return append(p, pyjson.KV{Key: "schema", Value: s})
}

// responses writes the answers by code, those of one code merged.
func (g *generator) responses(resps []Resp) pyjson.Object {
	sort.SliceStable(resps, func(i, j int) bool { return resps[i].Code < resps[j].Code })
	rs := pyjson.Object{}
	for i := 0; i < len(resps); {
		j := i
		for j < len(resps) && resps[j].Code == resps[i].Code {
			j++
		}
		rs = rs.Set(strconv.Itoa(resps[i].Code), g.response(resps[i:j]))
		i = j
	}
	return rs
}

func (g *generator) response(group []Resp) pyjson.Object {
	var reasons []string
	var schemas []any
	seen := map[string]bool{}
	media := "application/json"
	for _, r := range group {
		d := r.Description
		if d == "" {
			d = statusText[r.Code]
		}
		if d != "" && !seen[d] {
			seen[d] = true
			reasons = append(reasons, d)
		}
		if r.Body != nil {
			if r.Media != "" {
				media = r.Media
			}
			s := g.bodySchema(r.Body, false, nil)
			text, _ := pyjson.Dumps(s, pyjson.Options{Compact: true})
			if !seen["schema:"+text] {
				seen["schema:"+text] = true
				schemas = append(schemas, s)
			}
		}
	}
	resp := o("description", strings.Join(reasons, "; "))
	switch len(schemas) {
	case 0:
	case 1:
		resp = resp.Set("content", o(media, o("schema", schemas[0])))
	default:
		resp = resp.Set("content", o(media, o("schema", o("oneOf", schemas))))
	}
	return resp
}

// Build writes Extra into the Python schema (its text, openapi.json): the paths after the
// Python ones in the order the Ops are given, the components the Ops and the Types draw, and
// the properties a Go type has that the Python component it is lacks. It never takes anything
// away: an Op on a path and method the Python schema has is an error (a Patch is how one
// changes it). The result is the schema's text, written as json.dumps does.
func Build(base string, extra Extra) (string, Report, error) {
	rep := Report{Added: map[string][]string{}, PythonOnly: map[string][]string{}}
	v, err := pyjson.Loads(base)
	if err != nil {
		return "", rep, err
	}
	doc, ok := v.(pyjson.Object)
	if !ok {
		return "", rep, fmt.Errorf("the schema is not an object")
	}
	paths, _ := doc.Value("paths").(pyjson.Object)
	comps, _ := doc.Value("components").(pyjson.Object)
	schemas, _ := comps.Value("schemas").(pyjson.Object)
	if paths == nil || schemas == nil {
		return "", rep, fmt.Errorf("the schema has no paths or components")
	}
	g := newGenerator()
	for _, kv := range schemas {
		g.reserved[kv.Key] = true
	}
	type pair struct {
		t         reflect.Type
		component string
	}
	var pairs []pair
	declare := func(t reflect.Type, component string) error {
		if !g.reserved[component] {
			return fmt.Errorf("%s is declared to be the component %s, which the Python schema does not have", t, component)
		}
		if _, ok := g.declared[t]; !ok {
			g.declared[t] = component
		}
		pairs = append(pairs, pair{t, component})
		return nil
	}
	for _, v := range extra.Types {
		t := reflect.TypeOf(v)
		if err := declare(t, strings.ToUpper(t.Name()[:1])+t.Name()[1:]); err != nil {
			return "", rep, err
		}
	}
	for _, a := range extra.Aliases {
		if err := declare(reflect.TypeOf(a.Type), a.Component); err != nil {
			return "", rep, err
		}
	}
	for _, p := range pairs {
		g.schema(p.t)
	}
	usesPod := false
	for _, op := range extra.Ops {
		if op.Auth == AuthPod {
			usesPod = true
		}
		item, _ := paths.Value(op.Path).(pyjson.Object)
		method := strings.ToLower(op.Method)
		if _, taken := item.Get(method); taken {
			return "", rep, fmt.Errorf("%s %s is a route of the Python schema: change it with a Patch", op.Method, op.Path)
		}
		paths = paths.Set(op.Path, item.Set(method, g.operation(op)))
	}
	for _, pt := range extra.Patches {
		item, _ := paths.Value(pt.Path).(pyjson.Object)
		opObj, ok := item.Value(strings.ToLower(pt.Method)).(pyjson.Object)
		if !ok {
			return "", rep, fmt.Errorf("%s %s is not a route of the Python schema", pt.Method, pt.Path)
		}
		paths = paths.Set(pt.Path, item.Set(strings.ToLower(pt.Method), g.patch(opObj, pt)))
	}
	if len(extra.Ops) > 0 {
		g.schema(reflect.TypeOf(ErrorDetail{}))
	}
	for _, name := range g.order {
		if g.reserved[name] {
			continue // a Python component: its properties are added below
		}
		schemas = schemas.Set(name, g.comps[name])
		rep.Created = append(rep.Created, name)
	}
	for _, p := range pairs {
		gen, ok := g.byName[p.t]
		if !ok {
			return "", rep, fmt.Errorf("%s is not a struct", p.t)
		}
		existing, _ := schemas.Value(p.component).(pyjson.Object)
		merged, added, pyOnly := mergeProperties(existing, gen)
		schemas = schemas.Set(p.component, merged)
		if len(added) > 0 {
			rep.Added[p.component] = append(rep.Added[p.component], added...)
		}
		if len(pyOnly) > 0 {
			rep.PythonOnly[p.component] = pyOnly
		}
	}
	comps = comps.Set("schemas", schemas)
	if usesPod {
		ss, _ := comps.Value("securitySchemes").(pyjson.Object)
		ss = ss.Set("PodToken", o("type", "http", "scheme", "bearer",
			"description", "The token of a pod Tabularia started, handed to it as an environment variable."))
		comps = comps.Set("securitySchemes", ss)
	}
	doc = doc.Set("paths", paths).Set("components", comps)
	text, err := pyjson.Dumps(doc, pyjson.Options{Compact: true})
	return text, rep, err
}

// patch is a Python operation changed as the Patch says.
func (g *generator) patch(op pyjson.Object, pt Patch) pyjson.Object {
	if pt.Description != "" {
		d, _ := op.Value("description").(string)
		if d != "" {
			d += "\n\n"
		}
		op = op.Set("description", d+pt.Description)
	}
	if len(pt.Query) > 0 {
		params, _ := op.Value("parameters").([]any)
		for _, q := range pt.Query {
			params = append(params, queryParameter(q))
		}
		op = op.Set("parameters", params)
	}
	if len(pt.Responses) > 0 {
		rs, _ := op.Value("responses").(pyjson.Object)
		added := g.responses(append([]Resp(nil), pt.Responses...))
		for _, kv := range added {
			rs = rs.Set(kv.Key, kv.Value)
		}
		sort.SliceStable(rs, func(i, j int) bool { return rs[i].Key < rs[j].Key })
		op = op.Set("responses", rs)
	}
	return op
}

// mergeProperties adds to `existing` the properties `gen` has and it lacks.
func mergeProperties(existing, gen pyjson.Object) (pyjson.Object, []string, []string) {
	have, ok := existing.Value("properties").(pyjson.Object)
	if !ok {
		return existing, nil, nil
	}
	want, _ := gen.Value("properties").(pyjson.Object)
	var added, pyOnly []string
	for _, kv := range want {
		if _, ok := have.Get(kv.Key); !ok {
			have = have.Set(kv.Key, kv.Value)
			added = append(added, kv.Key)
		}
	}
	for _, kv := range have {
		if _, ok := want.Get(kv.Key); !ok {
			pyOnly = append(pyOnly, kv.Key)
		}
	}
	return existing.Set("properties", have), added, pyOnly
}

// BuildForTest is Build on the embedded schema.
func BuildForTest(extra Extra) (string, Report, error) { return Build(schema, extra) }

// Base is the embedded Python schema's text, with its placeholders.
func Base() string { return schema }
