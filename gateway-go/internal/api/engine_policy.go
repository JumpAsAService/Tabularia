package api

import (
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/deps"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/enginepolicy"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd/gatewaymodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// EnginePolicyOut is schemas/models.py EnginePolicyOut.
type EnginePolicyOut struct {
	EngineID   string `json:"engine_id"`
	Allowed    bool   `json:"allowed"`
	FlowsUsing int64  `json:"flows_using"`
	// OthersUsing are the models, reports, dashboards, data APIs, scripts and views that name it.
	OthersUsing int64 `json:"others_using"`
}

func init() {
	register("engine_policy", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodGet, Pattern: "/engine-policy", Handler: deps.Observer(d.Auth, d.DB, d.Log, "/engine-policy", listEnginePolicy(d))},
			{Method: http.MethodPut, Pattern: "/engine-policy/{engine_id}",
				Handler: withBody(deps.Superuser(d.Auth, d.DB, d.Log, "/engine-policy/{engine_id}", setEnginePolicy(d)))},
		}
	})
}

// policyOf is what the panel shows of one engine: the flows that use it (development OR production) and the rest.
func policyOf(uses map[string][]EngineUse, engineID string, allowed bool) EnginePolicyOut {
	out := EnginePolicyOut{EngineID: engineID, Allowed: allowed}
	for _, u := range uses[engineID] {
		if u.Kind == "flow" {
			out.FlowsUsing++
		} else {
			out.OthersUsing++
		}
	}
	return out
}

// listEnginePolicy is GET /engine-policy (list_engine_policy → _state).
func listEnginePolicy(d *Deps) deps.Handler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		off, err := enginepolicy.Disabled(r.Context(), d.DB)
		if err != nil {
			d.Log.Error("engine policy", "err", err)
			server.InternalError(w)
			return
		}
		all, err := enginepolicy.All(r.Context(), d.DB)
		if err != nil {
			fail500(d, w, "engine policy", err)
			return
		}
		uses, err := engineUses(r.Context(), d.DB)
		if err != nil {
			fail500(d, w, "engine policy", err)
			return
		}
		out := make([]EnginePolicyOut, 0, len(all))
		for _, e := range all {
			out = append(out, policyOf(uses, e, !off[e]))
		}
		server.JSON(w, http.StatusOK, out)
	}
}

// setEnginePolicy is PUT /engine-policy/{engine_id} (set_engine_policy): disabling stops
// the choice, not the flows using it; the last allowed engine cannot go.
func setEnginePolicy(d *Deps) deps.Handler {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		var ps pyd.Params
		engineID := ps.Path("engine_id", r.PathValue("engine_id"), pyd.Str()).(string)
		body := ps.Body(bodyOf(r), gatewaymodels.EnginePolicyUpdate)
		if resp := ps.Response(); resp != nil {
			resp.Write(w)
			return
		}
		ctx := r.Context()
		eid := pyd.Lower(pyd.Strip(engineID))
		all, err := enginepolicy.All(ctx, d.DB)
		if err != nil {
			fail500(d, w, "engine policy", err)
			return
		}
		if !slices.Contains(all, eid) {
			server.Refuse(w, notFound(fmt.Sprintf("Unknown engine: '%s'", engineID)))
			return
		}
		off, err := enginepolicy.Disabled(ctx, d.DB)
		if err != nil {
			fail500(d, w, "engine policy", err)
			return
		}
		allowed := body.Get("allowed").(bool)
		if allowed {
			if off[eid] {
				if _, err := d.DB.Exec(ctx, `DELETE FROM disabled_engines WHERE engine_id = $1`, eid); err != nil {
					fail500(d, w, "engine policy", err)
					return
				}
			}
		} else {
			// an additional ClickHouse server does not count: it is never what a flow without an engine gets
			left := 0
			for _, e := range enginepolicy.Known {
				if e != eid && !off[e] {
					left++
				}
			}
			if left == 0 {
				server.Refuse(w, &auth.Refusal{Status: http.StatusUnprocessableEntity,
					Detail: "At least one engine must stay allowed: without one, no flow could be created."})
				return
			}
			if !off[eid] {
				if _, err := d.DB.Exec(ctx, `INSERT INTO disabled_engines (engine_id, disabled_at, disabled_by) VALUES ($1, $2, $3)`,
					eid, time.Now().UTC(), p.User.ID); err != nil {
					fail500(d, w, "engine policy", err)
					return
				}
			}
		}
		uses, err := engineUses(ctx, d.DB)
		if err != nil {
			fail500(d, w, "engine policy", err)
			return
		}
		out := policyOf(uses, eid, allowed)
		action := "engine.disallow"
		if allowed {
			action = "engine.allow"
		}
		kind := "engine"
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: action, TargetType: &kind, TargetLabel: &eid,
			Detail: pyjson.Object{{Key: "flows_using", Value: out.FlowsUsing}}})
		server.JSON(w, http.StatusOK, out)
	}
}
