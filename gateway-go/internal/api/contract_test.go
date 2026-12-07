package api

// The reference of the routes (GET /openapi.json) against what the routes answer: every answer
// the trash's world records is looked up in the final schema by method and path, and its code
// and its JSON must be what the schema says. A route only this gateway has that disagrees fails
// the test that made the request, a Python route this gateway serves too (the schema of those is
// Python's, with the Patches of openapi_python.go).

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

var (
	contractOnce   sync.Once
	contractDoc    map[string]any
	contractRoutes []contractRoute
	contractGoOnly = map[string]bool{}
	contractMu     sync.Mutex
	contractSeen   = map[string]bool{}
)

type contractRoute struct {
	template string
	re       *regexp.Regexp
	params   int
}

func contractLoad(t testing.TB) {
	contractOnce.Do(func() {
		rec := httptest.NewRecorder()
		apidocs.New("Tabularia", "1", "", OpenAPIExtra()).OpenAPI(rec, nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &contractDoc); err != nil {
			panic(err)
		}
		for p := range contractDoc["paths"].(map[string]any) {
			contractRoutes = append(contractRoutes, contractRoute{p, regexp.MustCompile("^" + paramPattern(p) + "$"), strings.Count(p, "{")})
		}
		for _, r := range server.GoOnlyRoutes() {
			contractGoOnly[r[0]+" "+r[1]] = true
		}
		sort.Slice(contractRoutes, func(i, j int) bool { return contractRoutes[i].params < contractRoutes[j].params })
	})
}

func paramPattern(template string) string {
	var b strings.Builder
	for _, part := range regexp.MustCompile(`\{[^}]+\}`).Split(template, -1) {
		if b.Len() > 0 {
			b.WriteString("[^/]+")
		}
		b.WriteString(regexp.QuoteMeta(part))
	}
	return b.String()
}

// contractOp is the operation of the final schema a request is for.
func contractOp(method, path string) (template string, op map[string]any) {
	for _, r := range contractRoutes { // the fewest parameters first: «/trash/days» before «/trash/{id}»
		if !r.re.MatchString(path) {
			continue
		}
		item := contractDoc["paths"].(map[string]any)[r.template].(map[string]any)
		if op, ok := item[strings.ToLower(method)].(map[string]any); ok {
			return r.template, op
		}
	}
	return "", nil
}

// contractCheck says what is wrong with an answer, by the schema; "" when nothing is.
func contractCheck(method, rawPath string, rec *httptest.ResponseRecorder) (template string, problems []string) {
	path := strings.SplitN(rawPath, "?", 2)[0]
	template, op := contractOp(method, path)
	if op == nil {
		return "", nil // a route the schema does not have (health, the pages): nothing to compare
	}
	responses := op["responses"].(map[string]any)
	resp, ok := responses[strconv.Itoa(rec.Code)].(map[string]any)
	if !ok {
		return template, []string{fmt.Sprintf("the code %d is not one the schema declares (%s)", rec.Code, contractKeys(responses))}
	}
	content, _ := resp["content"].(map[string]any)
	media, _ := content["application/json"].(map[string]any)
	schema, _ := media["schema"].(map[string]any)
	if schema == nil || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		return template, nil
	}
	var body any
	dec := json.NewDecoder(strings.NewReader(rec.Body.String()))
	if err := dec.Decode(&body); err != nil {
		return template, []string{"the body is not JSON: " + err.Error()}
	}
	return template, contractValid(schema, body, "")
}

func contractKeys(m map[string]any) string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return strings.Join(ks, ",")
}

func contractResolve(s map[string]any) map[string]any {
	for {
		ref, ok := s["$ref"].(string)
		if !ok {
			return s
		}
		name := strings.TrimPrefix(ref, "#/components/schemas/")
		next, ok := contractDoc["components"].(map[string]any)["schemas"].(map[string]any)[name].(map[string]any)
		if !ok {
			return map[string]any{}
		}
		s = next
	}
}

// contractValid walks a value by its schema: the types, the keys an object may have, those it
// must. A free schema (none of «type», «properties», a composition) accepts anything.
func contractValid(s map[string]any, v any, at string) []string {
	s = contractResolve(s)
	for _, k := range []string{"anyOf", "oneOf"} {
		if alts, ok := s[k].([]any); ok {
			var all []string
			for _, a := range alts {
				m, _ := a.(map[string]any)
				bad := contractValid(m, v, at)
				if len(bad) == 0 {
					return nil
				}
				all = append(all, bad...)
			}
			return []string{fmt.Sprintf("%s: none of the %d forms fits (%s)", at, len(alts), strings.Join(all, "; "))}
		}
	}
	var problems []string
	if all, ok := s["allOf"].([]any); ok {
		for _, a := range all {
			m, _ := a.(map[string]any)
			problems = append(problems, contractValid(m, v, at)...)
		}
	}
	typ, _ := s["type"].(string)
	switch x := v.(type) {
	case nil:
		if typ != "" && typ != "null" {
			problems = append(problems, at+": null where the schema says "+typ)
		}
	case bool:
		if typ != "" && typ != "boolean" {
			problems = append(problems, at+": a boolean where the schema says "+typ)
		}
	case float64:
		if typ != "" && typ != "number" && !(typ == "integer" && x == float64(int64(x))) {
			problems = append(problems, at+": a number where the schema says "+typ)
		}
	case string:
		if typ != "" && typ != "string" {
			problems = append(problems, at+": a string where the schema says "+typ)
		}
	case []any:
		if typ != "" && typ != "array" {
			return append(problems, at+": an array where the schema says "+typ)
		}
		if items, ok := s["items"].(map[string]any); ok {
			for i, e := range x {
				problems = append(problems, contractValid(items, e, fmt.Sprintf("%s[%d]", at, i))...)
			}
		}
	case map[string]any:
		if typ != "" && typ != "object" {
			return append(problems, at+": an object where the schema says "+typ)
		}
		props, _ := s["properties"].(map[string]any)
		if props != nil {
			for k, e := range x {
				p, ok := props[k].(map[string]any)
				if !ok {
					if extra, isSchema := s["additionalProperties"].(map[string]any); isSchema {
						problems = append(problems, contractValid(extra, e, at+"."+k)...)
					} else if s["additionalProperties"] != true {
						problems = append(problems, at+"."+k+": a key the schema does not have")
					}
					continue
				}
				problems = append(problems, contractValid(p, e, at+"."+k)...)
			}
		} else if extra, ok := s["additionalProperties"].(map[string]any); ok {
			for k, e := range x {
				problems = append(problems, contractValid(extra, e, at+"."+k)...)
			}
		}
		if req, ok := s["required"].([]any); ok {
			for _, r := range req {
				if _, has := x[r.(string)]; !has {
					problems = append(problems, at+"."+r.(string)+": required, and not there")
				}
			}
		}
	}
	return problems
}

// contractRecord is what a world calls after each request it makes.
func contractRecord(t *testing.T, method, rawPath string, rec *httptest.ResponseRecorder) {
	t.Helper()
	contractLoad(t)
	template, problems := contractCheck(method, rawPath, rec)
	if template == "" {
		return
	}
	key := method + " " + template
	contractMu.Lock()
	contractSeen[key] = true
	contractMu.Unlock()
	if file := os.Getenv("OPENAPI_CONTRACT_LOG"); file != "" {
		if f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, "COVER", key)
			f.Close()
		}
	}
	if len(problems) == 0 {
		return
	}
	// FastAPI's schema leaves out what an HTTPException answers ({"detail": …}, of any code): for a
	// Python route that is not a difference. What a Python route answers in success is compared.
	if !contractGoOnly[key] && rec.Code >= 400 && strings.HasPrefix(strings.TrimSpace(rec.Body.String()), `{"detail"`) {
		return
	}
	text := fmt.Sprintf("%s %s answered %d, and the reference (%s) says otherwise:\n  %s\n  body: %.300s",
		method, rawPath, rec.Code, key, strings.Join(problems, "\n  "), rec.Body.String())
	t.Error(text)
}
