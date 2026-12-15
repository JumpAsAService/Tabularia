package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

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
	"model answers, whatever the client sent: each is `{name, type, model: {role: \"attribute\" | \"measure\", reagg: \"sum\" | \"min\" | \"max\" | null, many}}` " +
	"(`reagg` is how the measure may be rolled up, null never; `many` marks an attribute beyond a many-to-many join), the attributes first, then the measures."

func init() {
	for _, r := range [][2]string{{"PATCH", "/reports/{report_id}"}, {"PATCH", "/dashboards/{dashboard_id}"},
		{"POST", "/projects/{project_id}/dashboards"}, {"POST", "/reports/check"}, {"POST", "/dashboards/check"}} {
		docPatch(apidocs.Patch{Method: r[0], Path: r[1], Description: datasetFromModel})
	}
}
