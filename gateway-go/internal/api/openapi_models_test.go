package api

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The reference's types for the Bayesian models' and the model groups' routes are written by hand,
// where a handler reads a map or one struct for several routes. These tests keep them equal to what
// the handlers accept and write.

// bayesDocFields are the JSON names of a struct's fields, sorted.
func bayesDocFields(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if name == "-" {
			continue
		}
		if f.Anonymous && name == "" {
			out = append(out, bayesDocFields(f.Type)...)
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

func sortedMapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func TestTheBayesBodiesAreWhatEachRouteReads(t *testing.T) {
	for _, c := range []struct {
		name    string
		typ     any
		allowed []string
	}{
		{"check", bayesCheckIn{}, bayesCheckFields},
		{"create", bayesCreateIn{}, bayesCreateFields},
		{"update", bayesUpdateIn{}, bayesUpdateFields},
	} {
		want := slices.Clone(c.allowed)
		sort.Strings(want)
		if got := bayesDocFields(reflect.TypeOf(c.typ)); !slices.Equal(got, want) {
			t.Errorf("%s: the reference says %v, the route reads %v", c.name, got, want)
		}
		// and the handler's own struct holds each of them
		have := bayesDocFields(reflect.TypeOf(bayesInput{}))
		for _, f := range want {
			if !slices.Contains(have, f) {
				t.Errorf("%s: %s is not a field of bayesInput", c.name, f)
			}
		}
	}
}

func TestABuildBodyOverTheLimitIsRefused(t *testing.T) {
	read := func(body string) (*httptest.ResponseRecorder, bool) {
		rec := httptest.NewRecorder()
		_, ok := mgDecodeBuild(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(body)))
		return rec, ok
	}
	if rec, ok := read(""); !ok || rec.Body.Len() != 0 {
		t.Errorf("an empty body is an empty request: %v %s", ok, rec.Body)
	}
	if rec, ok := read(`{"accept": true, "sizes": ["a"]}`); !ok || rec.Body.Len() != 0 {
		t.Errorf("a body: %v %s", ok, rec.Body)
	}
	rec, ok := read(`{"licence_sha256": "` + strings.Repeat("a", mgBuildBodyMax) + `"}`)
	if ok || rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), `"detail"`) {
		t.Errorf("a body over the limit: %v %d %s", ok, rec.Code, rec.Body)
	}
	if rec, ok := read(`{`); ok || rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("a body that is not JSON: %v %d", ok, rec.Code)
	}
}

func TestTheSemanticModelBodiesAreWhatEachRouteReads(t *testing.T) {
	for _, c := range []struct {
		name    string
		typ     any
		allowed []string
	}{
		{"create", semanticCreateIn{}, semanticCreateFields},
		{"update", semanticUpdateIn{}, semanticUpdateFields},
	} {
		want := slices.Clone(c.allowed)
		sort.Strings(want)
		if got := bayesDocFields(reflect.TypeOf(c.typ)); !slices.Equal(got, want) {
			t.Errorf("%s: the reference says %v, the route reads %v", c.name, got, want)
		}
		have := bayesDocFields(reflect.TypeOf(semanticInput{}))
		for _, f := range want {
			if !slices.Contains(have, f) {
				t.Errorf("%s: %s is not a field of semanticInput", c.name, f)
			}
		}
	}
}
