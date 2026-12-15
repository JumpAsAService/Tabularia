package api

// A dataset of a report or a dashboard that reads a semantic model (docs/specs/semantic-model-consumers.md, «Save-time
// checks» and «The engine's describe»): the gateway checks the source for the person who saves and asks the engine, which
// reads no data, for the columns the question would answer.

import (
	"context"
	"errors"
	"fmt"
	"net/http"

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
	d := s.d
	m, err := reports.ReadableModel(ctx, d.DB, c, idOf(modelID(src)))
	if err != nil {
		return nil, err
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
		return nil, semanticDatasetFailure(err)
	}
	if said := prepared.Definition.CheckDataset(question); said != "" {
		return nil, &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: fmt.Sprintf("the model «%s»: %s", m.Name, said)}
	}
	raw, err := d.semanticEngineCall(ctx, "/semantic/describe", prepared.Payload, prepared.Restricted)
	if err != nil {
		return nil, semanticDatasetFailure(err)
	}
	described, err := semanticmodels.ParseDescribed(raw)
	if err != nil {
		return nil, err
	}
	want := len(question.Attributes) + len(question.Measures)
	if len(described.Columns) != want {
		return nil, fmt.Errorf("the engine described %d columns of a question of %d: %.200s", len(described.Columns), want, raw)
	}
	return described.Columns, nil
}

// semanticDatasetFailure says in a definition's words what stopped a model's source from being read: what is wrong with
// the model or the engine is a refusal (a problem of the dataset); anything else is the gateway's own.
func semanticDatasetFailure(err error) error {
	var refusal *semanticRefusal
	var r *semanticmodels.Refusal
	var invalid *semanticmodels.Invalid
	var gaps *semanticmodels.GapsError
	switch {
	case errors.As(err, &r):
		return &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: r.Detail}
	case errors.As(err, &refusal):
		return &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: refusal.Detail}
	case errors.As(err, &invalid), errors.As(err, &gaps):
		return &reports.Refusal{Status: http.StatusUnprocessableEntity, Detail: semanticmodels.MsgPublishedGone}
	}
	return err
}

func modelID(src pyjson.Object) any {
	v, _ := src.Get("model_id")
	return v
}
