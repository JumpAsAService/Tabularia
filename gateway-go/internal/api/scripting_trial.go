package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowaccess"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/flowresolver"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/modelcatalog"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptcfg"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/scriptnodes"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// routes/scripting.py trial_node: the editor's «Run» of a Script, Container or model node of the saved
// flow (script_runs.run_trial): the chain before it on the sources' development sample, the
// node as saved, the nodes after it not run. It answers at once with the run to follow; the
// trial goes on in this process, beating while it runs.

const trialBeatSeconds = 20 // TRIAL_BEAT_SECONDS

func init() {
	register("scripting_trial", func(d *Deps) []server.Route {
		pattern := "/scripting/flows/{flow_id}/nodes/{node_id}/run"
		return []server.Route{{Method: http.MethodPost, Pattern: pattern, Handler: server.Authed(d.Auth, pattern, d.trialNode)}}
	})
}

// trialNode is POST /scripting/flows/{flow_id}/nodes/{node_id}/run.
func (d *Deps) trialNode(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	ids, ok := pathInts(w, r, "flow_id")
	if !ok {
		return
	}
	nodeID := r.PathValue("node_id")
	q := d.req(w, r, p)
	flow, err := loadDraftJobFlow(q.ctx, d.DB, ids[0])
	if err != nil {
		q.fail(err)
		return
	}
	if flow == nil {
		q.refuse(http.StatusNotFound, "Flow not found")
		return
	}
	if !q.ensure(flow.ProjectID, perm.Run) || q.refused(q.acc.EnsureCanOpen(q.ctx, flow.Definition)) {
		return
	}
	text := flow.Definition
	if text == "" {
		text = "{}"
	}
	v, err := pyjson.Loads(text)
	if err != nil {
		q.fail(err)
		return
	}
	definition, isDict := v.(pyjson.Object)
	if !isDict {
		q.fail(errors.New("a flow's definition that is not a dict"))
		return
	}
	var node pyjson.Object
	for _, n := range objectList(definition.Value("nodes")) {
		if n.Value("id") == nodeID {
			node = n
			break
		}
	}
	nodeType, _ := node.Value("type").(string)
	// the body is optional: {"check": "prior_predictive"} asks a Bayesian model node for its prior predictive check
	// (docs/specs/bayes-flow-node.md, «The prior predictive check»), as a trial of its own
	check, ok := trialCheck(w, r)
	if !ok {
		return
	}
	if check != "" && nodeType != bayesNodeType {
		q.refuse(http.StatusUnprocessableEntity, "Only a Bayesian model node has a check to run apart from its run")
		return
	}
	kind := bayesRunKind(nodeType) // the run's kind: a Bayesian model node's runs are the models'
	if node == nil || (nodeType != "script" && nodeType != "container" && nodeType != "model" && nodeType != "model_predict" && nodeType != bayesNodeType) {
		q.refuse(http.StatusNotFound, "The node is not in the saved flow: save the flow first")
		return
	}
	var label string
	var detail pyjson.Object
	if nodeType == bayesNodeType {
		// refused here, with its sentence, before any run exists; the compile asked for now, with the person's
		// authority (docs/specs/bayes-flow-node.md, «From the node to the Job»)
		qq := newQueue(d)
		if _, err := qq.planBayes(q.ctx, &p.User, node, check, false); err != nil {
			var sf *scriptFailed
			if !errors.As(err, &sf) {
				q.fail(err)
				return
			}
			status := http.StatusUnprocessableEntity
			if modelsOff(qq.sc) != "" {
				status = http.StatusConflict
			} else if strings.Contains(sf.msg, " may not use the model group ") || strings.Contains(sf.msg, " is not available to ") {
				status = http.StatusForbidden
			}
			q.refuse(status, upperFirst(sf.msg))
			return
		}
		label, detail = modelLabel(node), pyjson.Object{{Key: "model", Value: bayesNodeType}}
	} else if kind == "script" {
		resolved, saved, _, err := d.resolvedNode(q.ctx, node)
		if err != nil {
			q.fail(err)
			return
		}
		node = resolved
		if _, byRef := scriptnodes.SavedScriptID(node); byRef && saved == nil {
			q.refuse(http.StatusUnprocessableEntity, "The node runs a saved script that no longer exists")
			return
		}
		var env *scriptEnv
		if id, ok := nodeData(node).Value("environmentId").(int64); ok {
			if env, err = loadScriptEnv(q.ctx, d.DB, id); err != nil {
				q.fail(err)
				return
			}
		}
		if env == nil {
			q.refuse(http.StatusUnprocessableEntity, "Choose the node's environment, and save the flow")
			return
		}
		use, err := scriptnodes.CanUse(q.ctx, q.c, d.DB, p.User.ID, env.ID)
		if err != nil {
			q.fail(err)
			return
		}
		if !use {
			q.refuse(http.StatusForbidden, fmt.Sprintf("You cannot run scripts in the environment «%s»", env.Name))
			return
		}
		label, detail = scriptnodes.Label(node), pyjson.Object{{Key: "environment", Value: env.Name}}
	} else if kind == "model" {
		// a statistical model (docs/specs/statistical-models.md, «The trial»): its parameters
		// and its group refused here, with their sentence, before any run exists
		qq := newQueue(d)
		if _, err := qq.planModel(q.ctx, &p.User, node); err != nil {
			var sf *scriptFailed
			if !errors.As(err, &sf) {
				q.fail(err)
				return
			}
			status := http.StatusUnprocessableEntity
			if modelsOff(qq.sc) != "" {
				status = http.StatusConflict
			} else if strings.Contains(sf.msg, " may not use the model group ") {
				status = http.StatusForbidden
			}
			q.refuse(status, upperFirst(sf.msg))
			return
		}
		data := nodeData(node)
		model, _ := data.Value("model").(string)
		label, detail = modelLabel(node), pyjson.Object{{Key: "model", Value: model}, {Key: "group", Value: modelcatalog.GroupOf(model)}}
	} else if kind == "model_predict" {
		// a Predict node (docs/specs/statistical-models.md, «Predict»): the version read from
		// MLflow and checked, its group, its options, refused here before any run exists
		qq := newQueue(d)
		// MLflow is read inside this HTTP request: it gets a limit, not the ten minutes a flow run's
		// download may take
		readCtx, stopReading := context.WithTimeout(q.ctx, predictTrialReadTimeout)
		s, err := qq.planPredict(readCtx, &p.User, node)
		timedOut := readCtx.Err() != nil && q.ctx.Err() == nil
		stopReading()
		if timedOut {
			q.refuse(http.StatusGatewayTimeout, fmt.Sprintf("MLflow did not answer in %d seconds: the model's version and its card could not be read. "+
				"Try again, or check the MLflow server", int(predictTrialReadTimeout/time.Second)))
			return
		}
		if err != nil {
			var sf *scriptFailed
			if !errors.As(err, &sf) {
				q.fail(err)
				return
			}
			q.refuse(predictTrialStatus(qq, sf.msg), upperFirst(sf.msg))
			return
		}
		label, detail = modelLabel(node), pyjson.Object{{Key: "model", Value: s.model}, {Key: "group", Value: s.group},
			{Key: "registered_model", Value: s.version.Name}, {Key: "version", Value: s.version.Version}}
	} else {
		if !scriptcfg.Load(config.FromOS()).Containers.Enabled {
			q.refuse(http.StatusConflict, "Containers are off on this installation")
			return
		}
		data := nodeData(node)
		if _, isInt := data.Value("registryId").(int64); !isInt || !pyjson.Truthy(data.Value("repository")) {
			q.refuse(http.StatusUnprocessableEntity, "Choose the node's registry and image, and save the flow")
			return
		}
		label, detail = flowaccess.ContainerLabel(node), pyjson.Object{{Key: "registry", Value: data.Value("registryId")},
			{Key: "image", Value: data.Value("repository")}, {Key: "tag", Value: pyjson.Or(data.Value("tag"), "latest")}}
	}
	// a trial of the node still going is offered again; one left behind by a process that
	// stopped is closed now
	live, err := idsOf(q.ctx, d.DB, `SELECT id FROM runs WHERE flow_id = $1 AND kind = $2 AND trigger_type = 'trial'
		AND status IN ('PENDING', 'STARTED')`, flow.ID, kind)
	if err != nil {
		q.fail(err)
		return
	}
	sc := scriptcfg.Load(config.FromOS())
	for _, id := range live {
		run, err := q.readRun(id)
		if err != nil || run == nil {
			if err != nil {
				q.fail(err)
				return
			}
			continue
		}
		info, ok := scriptJSON(run.Script)
		if !ok {
			q.fail(errors.New("a trial's script is not JSON"))
			return
		}
		if pyjson.Obj(info).Value("node_id") != nodeID {
			continue
		}
		if run, err = q.closeIfOrphaned(run, sc); err != nil {
			q.fail(err)
			return
		}
		if run.Status == "PENDING" || run.Status == "STARTED" {
			if now, _ := pyjson.Obj(info).Value("check").(string); now != check {
				// the node's sampling and its prior predictive check share its place: one at a time
				q.refuse(http.StatusConflict, "Another trial of this node is still running: wait for it to end")
				return
			}
			server.JSON(w, http.StatusAccepted, pyjson.Object{{Key: "run_id", Value: run.ID}})
			return
		}
	}
	budget, err := budgetSeconds(nodeData(node))
	if err != nil {
		q.fail(err)
		return
	}
	first := pyjson.Object{{Key: "node_id", Value: nodeID}, {Key: "label", Value: label}, {Key: "trial", Value: true},
		{Key: "budget_seconds", Value: budget}}
	if check != "" {
		first = append(first, pyjson.KV{Key: "check", Value: check})
	}
	var runID int64
	if err := d.DB.QueryRow(q.ctx, `INSERT INTO runs (kind, flow_id, task_id, status, launched_by, trigger_type, input_key, output_bucket,
		output_key, publish_description, publish_overwrite, publish_sort_keys, script, started_at) VALUES ($1, $2, '', 'PENDING', $3, 'trial',
		'', '', '', '', false, '[]', $4, $5) RETURNING id`, kind, flow.ID, p.User.ID, pyDumps(first), jobs.Now()).Scan(&runID); err != nil {
		q.fail(err)
		return
	}
	action := "scripting.trial"
	if check != "" {
		detail = append(detail, pyjson.KV{Key: "check", Value: check})
	}
	switch kind {
	case "container":
		action = "container.trial"
	case "model", "model_predict":
		action = "models.trial"
	}
	q.audit(audit.Event{Action: action, TargetType: strp("flow"), TargetID: &flow.ID, TargetLabel: &flow.Name,
		Detail: append(pyjson.Object{{Key: "run_id", Value: runID}, {Key: "node", Value: nodeID}}, detail...)})
	user := p.User
	go d.runTrial(runID, &user, nodeID)
	server.JSON(w, http.StatusAccepted, pyjson.Object{{Key: "run_id", Value: runID}})
}

// trialCheck reads the trial's optional body: no body, `{}` or `{"check": null}` is the node's run; `{"check":
// "prior_predictive"}` the prior predictive check; anything else is refused (422) with the reason, ok false.
func trialCheck(w http.ResponseWriter, r *http.Request) (check string, ok bool) {
	_, payload, good := readJSON(w, r)
	if !good {
		return "", false
	}
	given, isObj := payload.(pyjson.Object)
	if !isObj {
		server.JSON(w, http.StatusUnprocessableEntity, map[string]string{"detail": "The request body must be a JSON object"})
		return "", false
	}
	switch c := given.Value("check").(type) {
	case nil:
		return "", true
	case string:
		if c == bayesCheckPrior {
			return c, true
		}
	}
	server.JSON(w, http.StatusUnprocessableEntity, map[string]string{"detail": "The only check a trial runs apart from the node is «prior_predictive»"})
	return "", false
}

// runTrial is run_trial: the trial carried to its end, beating while it runs.
func (d *Deps) runTrial(runID int64, user *auth.User, nodeID string) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	// _beat_trial is a task of the event loop: it first runs when the trial first waits on
	// the network (a call to the registry, the engine, Kubernetes); a trial refused before
	// that never beats
	var once sync.Once
	beat := func() { once.Do(func() { go d.beatTrial(ctx, runID) }) }
	if err := d.trialRun(ctx, runID, user, nodeID, beat); err != nil {

		var why string
		if m := errorDetail(err); m != "" {
			why = m
		} else {
			why = pyErrorName(err)
		}
		if _, err2 := d.DB.Exec(context.Background(), `UPDATE runs SET status = 'FAILURE', finished_at = $2, error = $3 WHERE id = $1
			AND status NOT IN ('SUCCESS', 'FAILURE')`, runID, jobs.Now(), runes(why, 2000)); err2 != nil {
			d.Log.Error("trial: its outcome not written", "run", runID, "err", err2)
		}
		d.Log.Info("trial ended with an error", "run", runID, "err", err)
	}
}

// beatTrial is _beat_trial: the trial says it is alive while its process runs it.
func (d *Deps) beatTrial(ctx context.Context, runID int64) {
	for {
		if _, err := d.DB.Exec(ctx, `UPDATE runs SET heartbeat_at = $2 WHERE id = $1 AND status NOT IN ('SUCCESS', 'FAILURE')`,
			runID, jobs.Now()); err != nil && ctx.Err() == nil {
			d.Log.Debug("trial: beat not written", "run", runID, "err", err)
		}
		if !jobs.Sleep(ctx, trialBeatSeconds*time.Second) {
			return
		}
	}
}

// trialRun is _run_trial's body: the node run as a trial, the Script and Container nodes
// before it standing in with their latest output.
func (d *Deps) trialRun(ctx context.Context, runID int64, user *auth.User, nodeID string, firstIO func()) error {
	q := newQueue(d)
	req := d.jobRequest(ctx, user)
	run, err := req.readRun(runID)
	if err != nil || run == nil || run.FlowID == nil {
		return err
	}
	current, err := loadUser(ctx, d.DB, user.ID)
	if err != nil || current == nil {
		return err
	}
	flow, err := loadDraftJobFlow(ctx, d.DB, *run.FlowID)
	if err != nil || flow == nil {
		return err
	}
	text := flow.Definition
	if text == "" {
		text = "{}"
	}
	v, err := pyjson.Loads(text)
	if err != nil {
		return &pyJSONError{err}
	}
	definition := pyjson.Obj(v)
	var node pyjson.Object
	for _, n := range objectList(definition.Value("nodes")) {
		if n.Value("id") == nodeID {
			node = n
			break
		}
	}
	if node == nil || bayesRunKind(pyjson.Str(node.Value("type"))) != run.Kind {
		return &scriptFailed{"the node is no longer in the saved flow"}
	}
	// the Script, Container and model nodes before this one: their latest output stands in for them
	var nodes []savedNode
	steps := append(flowaccess.ScriptNodes(definition), flowaccess.ContainerNodes(definition)...)
	for _, n := range append(steps, flowaccess.ModelNodes(definition)...) {
		if id := n.Value("id"); pyjson.Truthy(id) {
			nodes = append(nodes, savedNode{id: id})
		}
	}
	latest, err := latestOutputs(ctx, d.DB, flow.ID, nodes)
	if err != nil {
		return err
	}
	upstream := flowresolver.ScriptOutputs{}
	for _, n := range nodes {
		if e := latest[jsonKey(n.id)]; e != nil && e.output != nil {
			upstream[flowresolver.ScriptOutputKey(n.id)] = &flowresolver.Source{Bucket: plainValue(e.output.Value("bucket")), Key: plainValue(e.output.Value("key"))}
		}
	}
	resolveDS := d.flowDsResolver(ctx)
	// the check the trial was asked with is in its row (written with it, before this goroutine started)
	check := ""
	if own, isJSON := scriptJSON(run.Script); isJSON {
		check, _ = pyjson.Obj(own).Value("check").(string)
	}
	r := &scriptNodeRun{q: q, user: current, flow: flow, definition: definition, node: node, trigger: "trial", mode: "development",
		outputs: upstream, resolveDS: resolveDS, trial: runID, check: check, firstIO: firstIO}
	switch pyjson.Str(node.Value("type")) {
	case "container":
		_, err = q.runContainer(ctx, r)
	case bayesNodeType:
		_, err = q.runBayes(ctx, r)
	case "model":
		_, err = q.runModel(ctx, r)
	case "model_predict":
		_, err = q.runPredict(ctx, r)
	default:
		_, err = q.runScript(ctx, r)
	}
	return err
}

// plainValue is a column read as a pointer, as its value (nil for NULL).
func plainValue(v any) any {
	if p, ok := v.(*string); ok {
		if p == nil {
			return nil
		}
		return *p
	}
	return v
}
