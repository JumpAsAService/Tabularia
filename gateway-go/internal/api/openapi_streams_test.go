package api

import (
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
)

// What the reference of the data APIs, the streams and the Kafka routes says of a body or an
// answer that is a documentary type, and not the very type the handler uses, is kept with what
// the handler takes or writes by these tests.

// docJSONNames are the names encoding/json gives a struct's fields (embedded ones included).
func docJSONNames(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct {
			out = append(out, docJSONNames(f.Type)...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func sameNames(t *testing.T, what string, got, want []string) {
	t.Helper()
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: the reference has %v, the handler has %v", what, got, want)
	}
}

func TestStreamConsumerBodiesAreWhatTheHandlerReads(t *testing.T) {
	real := docJSONNames(reflect.TypeOf(streamConsumerIn{}))
	sameNames(t, "create", docJSONNames(reflect.TypeOf(streamConsumerCreateIn{})), real)
	var withoutDatasource []string
	for _, n := range real {
		if n != "datasource_name" { // refused when updating
			withoutDatasource = append(withoutDatasource, n)
		}
	}
	sameNames(t, "update", docJSONNames(reflect.TypeOf(streamConsumerUpdateIn{})), withoutDatasource)
}

// functionBody is the source of a top-level function, from its «func name(» to the next «\nfunc ».
func functionBody(t *testing.T, file, name string) string {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	i := strings.Index(src, "\nfunc "+name+"(")
	if i < 0 {
		t.Fatalf("%s has no function %s", file, name)
	}
	rest := src[i+1:]
	if j := strings.Index(rest[1:], "\nfunc "); j >= 0 {
		rest = rest[:j+1]
	}
	return rest
}

func TestDataAPILimitsAreWhatTheHandlerWrites(t *testing.T) {
	body := functionBody(t, "data_apis.go", "dataAPILimits")
	keys := map[string]bool{}
	for _, m := range regexp.MustCompile(`out\["([a-z_0-9]+)"\]`).FindAllStringSubmatch(body, -1) {
		keys[m[1]] = true
	}
	keys["enabled"], keys["reason"] = true, true
	var got []string
	for k := range keys {
		got = append(got, k)
	}
	sameNames(t, "GET /data-apis/limits", docJSONNames(reflect.TypeOf(dataAPILimitsOut{})), got)

	// the two pieces built by functions are run, here with every cap on
	cfg := &config.Config{ScriptsEnabled: true, ScriptsNamespace: "s", ScriptsRegistry: "r",
		DataAPI: config.DataAPIConfig{Enabled: true, XMLA: config.XMLAConfig{Enabled: true}}}
	d := &Deps{Config: cfg}
	keysOf := func(m map[string]any) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		return out
	}
	sameNames(t, "xmla", docJSONNames(reflect.TypeOf(dataAPIXmlaLimits{})), keysOf(xmlaLimits(d)))
	sameNames(t, "runtime_limits", docJSONNames(reflect.TypeOf(dataAPIRuntimeLimits{})), keysOf(runtimeLimits(cfg.DataAPI)))
}

func TestAdminDataAPIListIsWhatTheHandlerWrites(t *testing.T) {
	body := functionBody(t, "data_apis_admin.go", "adminDataAPIs")
	i := strings.Index(body, `server.JSON(w, http.StatusOK, map[string]any{`)
	if i < 0 {
		t.Fatal("the answer's map is not where it was")
	}
	var got []string
	for _, m := range regexp.MustCompile(`"([a-z_0-9]+)":`).FindAllStringSubmatch(body[i:], -1) {
		got = append(got, m[1])
	}
	sameNames(t, "GET /admin/data-apis", docJSONNames(reflect.TypeOf(dataAPIAdminListOut{})), got)
}
