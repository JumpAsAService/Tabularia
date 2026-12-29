package runlaunch

import "testing"

func TestSaveMemoryOf(t *testing.T) {
	for definition, want := range map[string]bool{
		`{"nodes": [], "edges": [], "options": {"save_memory": true}}`: true,
		`{"options": {"save_memory": false}}`:                          false,
		`{"options": {"save_memory": "true"}}`:                         false,
		`{"options": {"save_memory": 1}}`:                              false,
		`{"options": [true]}`:                                          false,
		`{"options": null}`:                                            false,
		`{"nodes": []}`:                                                false,
		`[1]`:                                                          false,
		`{"options": {"save_memory": true}`:                            false,
		``:                                                             false,
	} {
		if got := SaveMemoryOf(definition); got != want {
			t.Errorf("%q: %v", definition, got)
		}
	}
}
