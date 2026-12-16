package api

// A dataset of a report or a dashboard that reads a semantic model (docs/specs/semantic-model-consumers.md, «Save-time
// checks» and «The engine's describe»): the gateway checks the source for the person who saves and asks the engine, which
// reads no data, for the columns the question would answer.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

// semanticDatasets is the reports' reader of the models (reports.ModelReader).
type semanticDatasets struct{ d *Deps }

// Describe is reports.ModelReader: VIEW on the model's folder, the model published, every name in the published version
// (the closest name said for one that is gone), then the engine's describe, with the model's own authority and no
// data read. The model's shape is the gateway's to read; a measure is the engine's: the gateway never parses one.
func (s semanticDatasets) Describe(ctx context.Context, c *perm.Checker, src pyjson.Object) ([]semanticmodels.Column, error) {
	cols, _, err := s.DescribeOn(ctx, c, src)
	return cols, err
}

// DescribeOn is Describe, and the engine the question would be asked on (the model's own, or the installation's default).
func (s semanticDatasets) DescribeOn(ctx context.Context, c *perm.Checker, src pyjson.Object) ([]semanticmodels.Column, string, error) {
	d := s.d
	m, err := reports.ReadableModel(ctx, d.DB, c, idOf(modelID(src)))
	if err != nil {
		return nil, "", err
	}
	question := reports.ModelQuestion(src)
	env := semanticmodels.Env{Q: d.DB, Reader: c,
		Publisher: func(ctx context.Context, m *semanticmodels.Model) (*perm.Checker, string, error) {
			return semanticPublisher(ctx, d, m)
		},
		Engine: func(ctx context.Context, def *semanticmodels.Definition) (string, error) {
			return d.semanticEngineName(ctx, c, def)
		}}
	prepared, err := semanticmodels.PrepareAsk(ctx, env, m, semanticmodels.Ask{Authority: c, Tables: true,
		Question: semanticmodels.Question{Measures: question.Measures, Attributes: question.Attributes},
		// the columns do not depend on who asks: the rules change the rows, never the columns
		Asker: func(*semanticmodels.Prepared) (map[string]any, error) {
			return map[string]any{"login": "", "email": "", "groups": []string{}}, nil
		}})
	if err != nil {
		return nil, "", semanticDatasetFailure(err)
	}
	if said := prepared.Definition.CheckDataset(question); said != "" {
		return nil, "", &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: fmt.Sprintf("the model «%s»: %s", m.Name, said)}
	}
	raw, err := d.semanticEngineCall(ctx, "/semantic/describe", prepared.Payload, prepared.Restricted)
	if err != nil {
		return nil, "", semanticDatasetFailure(err)
	}
	described, err := semanticmodels.ParseDescribed(raw)
	if err != nil {
		return nil, "", err
	}
	want := len(question.Attributes) + len(question.Measures)
	if len(described.Columns) != want {
		return nil, "", fmt.Errorf("the engine described %d columns of a question of %d: %.200s", len(described.Columns), want, raw)
	}
	return described.Columns, prepared.Engine, nil
}

// semanticDatasetFailure says in a definition's words what stopped a model's source from being read: what is wrong with
// the model or the engine is a refusal (a problem of the dataset); anything else is the gateway's own.
func semanticDatasetFailure(err error, reading ...bool) error {
	var refusal *semanticRefusal
	var r *semanticmodels.Refusal
	var invalid *semanticmodels.Invalid
	var gaps *semanticmodels.GapsError
	var ours *reports.Refusal
	model := len(reading) > 0 // read in a dashboard or a report: a tile says `model`
	switch {
	case errors.As(err, &ours):
		if model && ours.Status < 500 {
			// an engine the administrator turned off: the model cannot be asked now, said as the model's
			return &reports.Refusal{Status: ours.Status, Detail: ours.Detail, Model: true}
		}
		return ours
	case errors.As(err, &r):
		return &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: r.Detail, Model: model}
	case errors.As(err, &refusal):
		status := http.StatusUnprocessableEntity
		if model {
			status = refusal.Status // a 503 of an engine that is not there stays one
		}
		return &reports.Refusal{Status: status, Detail: refusal.Detail, Model: model}
	case errors.As(err, &invalid), errors.As(err, &gaps):
		return &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: semanticmodels.MsgPublishedGone, Model: model}
	}
	return err
}

func modelID(src pyjson.Object) any {
	v, _ := src.Get("model_id")
	return v
}

// PrepareDataset is reports.ModelPreparer: the published version asked for the person of `c`, whose login, e-mail and
// groups (without `@`) are the asker of the model's row rules, built as the question route builds them. The tables are
// read with the publisher's authority, read again now; nothing of the asker is in a slot or any other name. Every read
// is audited (without a value of a filter).
func (s semanticDatasets) PrepareDataset(ctx context.Context, c *perm.Checker, m *semanticmodels.Model, dataset, of string,
	q semanticmodels.Question, noRules reports.RowRulesGate) (*reports.ModelRead, error) {
	d := s.d
	reader := c.User()
	env := semanticmodels.Env{Q: d.DB, Reader: c,
		Publisher: func(ctx context.Context, m *semanticmodels.Model) (*perm.Checker, string, error) {
			return semanticPublisher(ctx, d, m)
		},
		Engine: func(ctx context.Context, def *semanticmodels.Definition) (string, error) {
			return d.semanticEngineName(ctx, c, def)
		}}
	prepared, err := semanticmodels.PrepareAsk(ctx, env, m, semanticmodels.Ask{Authority: c, Question: q,
		Asker: func(p *semanticmodels.Prepared) (map[string]any, error) {
			if noRules != nil && len(p.Definition.RowRules) > 0 {
				// the gate decides on this very preparation (a send's check: its rows are the scheduler's, and every recipient
				// is entitled to them): a version or a permissions table that changed since a check cannot slip through
				said, err := noRules(ctx, m, p)
				if err != nil {
					return nil, err
				}
				if said != "" {
					return nil, &reports.Refusal{Status: http.StatusUnprocessableEntity, Model: true, Detail: said}
				}
			}
			return semanticAsker(ctx, d, reader)
		}})
	if err != nil {
		s.audit(ctx, reader, m, dataset, of, q, prepared, "failure")
		return nil, semanticDatasetFailure(err, true)
	}
	s.audit(ctx, reader, m, dataset, of, q, prepared, "success")
	raw, err := json.Marshal(prepared.Payload)
	if err != nil {
		return nil, err
	}
	out, err := pyjson.Loads(string(raw))
	if err != nil {
		return nil, err
	}
	payload, ok := out.(pyjson.Object)
	if !ok {
		return nil, fmt.Errorf("the prepared question of model %d is not an object", m.ID)
	}
	read := &reports.ModelRead{Payload: payload, Restricted: prepared.Restricted, Name: m.Name, Version: prepared.Version}
	for _, src := range prepared.Sources {
		if src.ID != 0 {
			read.Sources = append(read.Sources, src.ID)
		}
	}
	return read, nil
}

// audit records a read of a model by a dataset: what was asked and by whom, never a value of a filter.
func (s semanticDatasets) audit(ctx context.Context, reader *auth.User, m *semanticmodels.Model, dataset, of string, q semanticmodels.Question,
	p *semanticmodels.Prepared, outcome string) {
	names := func(v []string) []any {
		out := make([]any, 0, len(v))
		for _, x := range v {
			out = append(out, x)
		}
		return out
	}
	filters := []any{}
	for _, f := range q.Filters {
		var o struct {
			Attribute string `json:"attribute"`
			Op        string `json:"op"`
		}
		if json.Unmarshal(f, &o) == nil {
			filters = append(filters, pyjson.Object{{Key: "attribute", Value: o.Attribute}, {Key: "op", Value: o.Op}})
		}
	}
	var version any = "published"
	var engineName string
	read := []any{}
	if p != nil {
		if p.Version != nil {
			version = *p.Version
		}
		engineName = p.Engine
		for _, src := range p.Sources {
			read = append(read, pyjson.Object{{Key: "id", Value: src.ID}, {Key: "name", Value: src.Name}})
		}
	}
	via := pyjson.Object{{Key: "kind", Value: "dataset"}, {Key: "dataset", Value: dataset}}
	if of != "" {
		via = append(via, pyjson.KV{Key: "of", Value: of}) // a dataset a click made: the one it is of
	}
	info := pyjson.Object{{Key: "measures", Value: smAuditList(names(q.Measures))}, {Key: "attributes", Value: smAuditList(names(q.Attributes))},
		{Key: "filters", Value: smAuditList(filters)}, {Key: "version", Value: version}, {Key: "engine", Value: engineName},
		{Key: "datasources", Value: smAuditList(read)}, {Key: "via", Value: via}}
	audit.Record(ctx, s.d.DB, s.d.Log, audit.Event{Actor: reader, Action: "semantic_model.query", Outcome: outcome,
		TargetType: scPtrStr("semantic_model"), TargetID: scPtrInt(m.ID), TargetLabel: scPtrStr(m.Name), Detail: info})
}

// Rows is reports.ModelRows: the question a dataset was prepared with, changed, asked of the engine as the dataset is (the
// asker is in it): its rows. Nothing is audited here: it is no question of a person, it checks what a click chose.
//
// A check is made at every click and at every refresh of a dashboard that has one, for the same values: the answer is kept for a few
// seconds, by what was asked (the asker is in it: another person's rows are another key), and the question is given a time of its
// own (`deadline_seconds`), past which the engine stops it on its server, as a dataset's read is stopped: the gateway giving up
// leaves a query running there.
func (s semanticDatasets) Rows(ctx context.Context, payload pyjson.Object, restricted bool) ([]map[string]any, error) {
	text, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256(append(text, byte(0), boolByte(restricted)))
	if rows, ok := modelRowsKept.get(key); ok {
		return rows, nil
	}
	var req map[string]any
	if err := json.Unmarshal(text, &req); err != nil {
		return nil, err
	}
	req["deadline_seconds"] = modelRowsSeconds
	cctx, cancel := context.WithTimeout(ctx, (modelRowsSeconds+5)*time.Second)
	defer cancel()
	raw, err := s.d.semanticEngineCall(cctx, "/semantic/query", req, restricted)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, err
	}
	modelRowsKept.put(key, answer.Rows)
	return answer.Rows, nil
}

const (
	// modelRowsSeconds is the time a check of a click has, in the engine; modelRowsKeptFor how long its answer is kept
	modelRowsSeconds = 20
	modelRowsKeptFor = 10 * time.Second
	modelRowsKeptMax = 256
)

func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}

// modelRowsCache is the answers of the checks, for a few seconds.
type modelRowsCache struct {
	mu   sync.Mutex
	rows map[[32]byte]keptRows
}

type keptRows struct {
	rows []map[string]any
	at   time.Time
}

var modelRowsKept = &modelRowsCache{rows: map[[32]byte]keptRows{}}

// reset forgets every answer: the tests that count the engine's calls start from nothing.
func (c *modelRowsCache) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rows = map[[32]byte]keptRows{}
}

func (c *modelRowsCache) get(key [32]byte) ([]map[string]any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	hit, ok := c.rows[key]
	if !ok || time.Since(hit.at) > modelRowsKeptFor {
		delete(c.rows, key)
		return nil, false
	}
	return hit.rows, true
}

func (c *modelRowsCache) put(key [32]byte, rows []map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.rows) >= modelRowsKeptMax {
		for k, v := range c.rows { // those that ended first; when none has, the whole is started again
			if time.Since(v.at) > modelRowsKeptFor {
				delete(c.rows, k)
			}
		}
		if len(c.rows) >= modelRowsKeptMax {
			c.rows = map[[32]byte]keptRows{}
		}
	}
	c.rows[key] = keptRows{rows: rows, at: time.Now()}
}
