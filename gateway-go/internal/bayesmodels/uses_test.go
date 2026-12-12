package bayesmodels

import "testing"

// A pin is read as the run reads it (api.wholeNumber): an id written 5.0 is the model 5, or the
// checks of a pin (who may save it, a schedule's reach, «in use») would miss a model that runs.
func TestAPinWrittenAsAWholeFloatIsAPin(t *testing.T) {
	pins := Pinned(`{"nodes": [
		{"id": "a", "type": "bayes_model", "data": {"bayesModelId": 5.0, "bayesModelVersion": 3.0}},
		{"id": "b", "type": "bayes_model", "data": {"bayesModelId": 7}},
		{"id": "c", "type": "bayes_model", "data": {"bayesModelId": 5.5}},
		{"id": "d", "type": "bayes_model", "data": {"bayesModelId": "5"}}]}`)
	if len(pins) != 2 || pins[0] != (Pin{NodeID: "a", ModelID: 5, Version: 3}) || pins[1] != (Pin{NodeID: "b", ModelID: 7}) {
		t.Fatalf("%+v", pins)
	}
	for _, c := range []struct {
		v    any
		want int64
		ok   bool
	}{{int64(4), 4, true}, {4.0, 4, true}, {4.5, 0, false}, {1e300, 0, false}, {"4", 0, false}, {nil, 0, false}} {
		if got, ok := WholeNumber(c.v); got != c.want || ok != c.ok {
			t.Errorf("%v: %d %v", c.v, got, c.ok)
		}
	}
}
