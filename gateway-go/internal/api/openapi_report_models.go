package api

import (
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/reports"
)

// A dataset that reads a semantic model (docs/specs/semantic-model-consumers.md, «The dataset from a model»): the schema of
// the report's and the dashboard's definition is free in the reference (an object), so what a model's source and its
// fields look like is said where the definition is saved and checked.

const datasetFromModel = "A dataset may ask a published semantic model a question: its `source` is " +
	"`{\"kind\": \"semantic_model\", \"model_id\": 12, \"attributes\": [\"Region\", \"Order date.year\"], \"measures\": [\"Revenue\"], " +
	"\"filters\": [{\"attribute\": \"Region\", \"op\": \"in\", \"value\": \"{region}\"}], \"sort\": [{\"by\": \"Revenue\", \"direction\": \"desc\"}]}` " +
	"(at least one attribute or measure; a date level is `<attribute>.<level>`; the filters' operators are `=`, `!=`, `in`, `not_in`, `<`, `<=`, `>`, `>=`, " +
	"`between`, `is_null`, `not_null`; a value is a literal, a placeholder or a `{parameter}`; a filter left with no value is dropped when the definition is saved). " +
	"Whoever saves needs VIEW on the model's folder and the model must be published (the dataset always reads the published version). " +
	"Every name must exist in it: the refusal names the closest one that does. The dataset's `fields` are written by the gateway at every save from what the " +
	"model answers, whatever the client sent: each is `{name, type, model: {role: \"attribute\" | \"measure\", reagg: \"sum\" | \"min\" | \"max\" | null, many, format}}` " +
	"(`reagg` is how the measure may be rolled up, null never; `many` marks an attribute beyond a many-to-many join; `format` is the format the model declares " +
	"for the column, written only when it declares one of at most 64 characters that the reports read, and used by the tiles and columns made from the field from then on: " +
	"those already made keep theirs, and a change of the model's format is not carried to them), the attributes first, then the measures."

const fieldsOfModel = "For a dataset that asks a semantic model the answer also says, in each field, `model` (`{role, reagg, many, format}` as the saved `fields` have it) " +
	"and, when the question could be asked with the parameters' defaults, `preview` (the first 20 rows of the answer; the person who asks is the asker of " +
	"the model's row rules), `notice` (`no_rows_visible`) and, when it could not, `preview_error` in words. `rows` counts what a dataset reads, up to its cap. " +
	"A request that says `\"count\": false` gets the fields only: no question is asked of the model."

func init() {
	// the answer of the fields routes also says what a model makes of each column, and the preview of a question to a model
	docAlias(fieldsOut{}, "FieldsOut")
	docAlias(reports.Field{}, "FieldOut")
	docAlias(fieldsRequest{}, "app__routes__reports__FieldsRequest")
	docAlias(dashboardFieldsRequest{}, "app__routes__dashboards__FieldsRequest")
	for _, r := range [][2]string{{"POST", "/reports/{report_id}/fields"}, {"POST", "/dashboards/{dashboard_id}/fields"}} {
		docPatch(apidocs.Patch{Method: r[0], Path: r[1], Description: fieldsOfModel})
	}
	for _, r := range [][2]string{{"PATCH", "/reports/{report_id}"}, {"PATCH", "/dashboards/{dashboard_id}"},
		{"POST", "/projects/{project_id}/dashboards"}, {"POST", "/reports/check"}, {"POST", "/dashboards/check"}} {
		docPatch(apidocs.Patch{Method: r[0], Path: r[1], Description: datasetFromModel})
	}
}
