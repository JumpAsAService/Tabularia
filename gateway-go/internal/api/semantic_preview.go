package api

// The semantic models are a preview, switched off by default (docs/specs/semantic-models.md, «Preview switch»):
// SEMANTIC__PREVIEW_ENABLED, or semantic.preview_enabled in Administration → Settings, which wins. Off, every route of the
// models answers 404 with the code `semantic_preview_off`, and a dashboard or report dataset that asks a model is refused
// in words. The switch is read at each request, so the panel takes effect without a restart. Nothing else changes: a
// dashboard or a report without a model reads the same bytes whichever way the switch is.

import (
	"net/http"
	"strings"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// semanticPreviewOffText is what a person is told when the preview is off.
const semanticPreviewOffText = "Semantic models are a work in progress, switched off on this installation"

// semanticPreviewOn is the switch: the panel's value, else the environment's.
func (d *Deps) semanticPreviewOn() bool { return d.Panel != nil && d.Panel.SemanticPreview() }

// modelReader is the models' reader of a save (reports.Reviewer); nil with the preview off, so a dataset that asks a model is
// refused with the sentence of a place that cannot read one.
func (d *Deps) modelReader() reports.ModelReader {
	if !d.semanticPreviewOn() {
		return nil
	}
	return semanticDatasets{d}
}

// modelPreparer is the models' reader of a render (reports.Resolver); nil with the preview off.
func (d *Deps) modelPreparer() reports.ModelPreparer {
	if !d.semanticPreviewOn() {
		return nil
	}
	return semanticDatasets{d}
}

// semanticPreviewOff is the answer of a route of the models with the preview off.
func semanticPreviewOff(w http.ResponseWriter) {
	server.JSON(w, http.StatusNotFound, dataAPICodedRefusal{Code: "semantic_preview_off", Detail: semanticPreviewOffText})
}

// semanticPreviewDocs is the responses of an operation of the models with the preview's 404 said in them: the 404 that is
// there (a model that is not found) also says `semantic_preview_off`, and an operation with none gets one.
func semanticPreviewDocs(op apidocs.Op) []apidocs.Resp {
	if !isSemanticRoute(server.Route{Pattern: op.Path}) {
		return op.Responses
	}
	const off = " The semantic models are switched off on this installation: the same 404, with the `code` «semantic_preview_off»."
	out := make([]apidocs.Resp, 0, len(op.Responses)+1)
	seen := false
	for _, r := range op.Responses {
		if r.Code == http.StatusNotFound && !seen {
			seen = true
			r = apidocs.Resp{Code: r.Code, Description: r.Description + "." + off, Body: dataAPICodedRefusal{}}
		}
		out = append(out, r)
	}
	if !seen {
		out = append(out, apidocs.Resp{Code: http.StatusNotFound, Description: "The semantic models are switched off on this installation (`code` «semantic_preview_off»)", Body: dataAPICodedRefusal{}})
	}
	return out
}

// isSemanticRoute says whether a route belongs to the models: its path has the `semantic-models` segment.
func isSemanticRoute(r server.Route) bool {
	for _, seg := range strings.Split(r.Pattern, "/") {
		if seg == "semantic-models" {
			return true
		}
	}
	return false
}

// guardSemanticRoutes wraps the routes of the models: with the preview on they are untouched; off, they answer 404
// `semantic_preview_off`, for everyone: whoever wants to see the models switches the preview on.
func guardSemanticRoutes(d *Deps, routes []server.Route) []server.Route {
	for i, r := range routes {
		if !isSemanticRoute(r) {
			continue
		}
		inner := r.Handler
		routes[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if d.semanticPreviewOn() {
				inner.ServeHTTP(w, req)
				return
			}
			semanticPreviewOff(w)
		})
	}
	return routes
}
