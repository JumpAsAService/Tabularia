package flowaccess

import (
	"fmt"
	"math"
	"strconv"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptnodes"
)

// ModelCheckDefinition refuses a flow whose model, Predict or Bayesian model node has a timeout, retries or retry
// delay a Script would not be allowed (a delay of years would keep the worker asleep). The group's own timeout cap
// is checked when it runs. The numbers are read as the run reads them (planInt), so that a flow that runs saves.
func ModelCheckDefinition(definition string) *auth.Refusal {
	doc, _ := parse(definition, "{}").(pyjson.Object)
	nodes, _ := doc.Value("nodes").([]any)
	for _, n := range nodes {
		node := pyjson.Obj(n)
		if node == nil {
			continue
		}
		kind := node.Value("type")
		if kind != "model" && kind != "model_predict" && kind != "bayes_model" {
			continue
		}
		d := data(node)
		get := func(k string, def int64) any {
			if v, ok := d.Get(k); ok {
				return v
			}
			return def
		}
		what := map[any]string{"model": "Model", "model_predict": "Predict", "bayes_model": "Bayesian model"}[kind]
		refuseNode := func(message string) *auth.Refusal {
			return refuse(422, fmt.Sprintf("%s «%s»: %s", what, scriptnodes.Label(node), message))
		}
		timeout, okT := planInt(get("timeoutSeconds", 900))
		retries, okR := planInt(get("retries", 0))
		delay, okD := planInt(get("retryDelaySeconds", scriptnodes.DefaultRetryDelaySeconds))
		if !okT || timeout < scriptnodes.MinTimeoutSeconds {
			return refuseNode(fmt.Sprintf("the timeout is a number of seconds, at least %d", scriptnodes.MinTimeoutSeconds))
		}
		if !okR || retries < 0 || retries > scriptnodes.MaxRetries {
			return refuseNode(fmt.Sprintf("the retries are between 0 and %d", scriptnodes.MaxRetries))
		}
		if !okD || delay < 0 || delay > scriptnodes.MaxRetryDelaySeconds {
			return refuseNode(fmt.Sprintf("the delay between retries is between 0 and %d seconds", scriptnodes.MaxRetryDelaySeconds))
		}
	}
	return nil
}

// planInt is a node's whole setting as the run reads it (api.retrySettings with api.pyInt,
// Python's int()): an integer, a boolean, a finite float (truncated), or the text of an integer;
// null is no number.
func planInt(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return int64(x), true
	case string:
		n, err := strconv.ParseInt(pyStrip(x), 10, 64)
		return n, err == nil
	}
	return 0, false
}
