package api

import "github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"

// The reference of the statistical models' groups in Administration, the Bayesian card, and the
// MLflow lists of a Predict node (see openapi_registry.go). The handlers answer some of these
// with maps; the types below say the keys they write, so the reference names them.

// modelPaletteOut is GET /models/groups.
type modelPaletteOut struct {
	DisabledReason *string          `json:"disabled_reason"`
	Groups         []mgPaletteEntry `json:"groups"`
}

// modelGroupsOut is GET /admin/models.
type modelGroupsOut struct {
	Groups         []mgGroupOut `json:"groups"`
	DisabledReason *string      `json:"disabled_reason"`
	StorageReady   bool         `json:"storage_ready"`
	Editable       bool         `json:"editable"`
}

// modelGroupOut is what every route of one group answers.
type modelGroupOut struct {
	Group          mgGroupOut `json:"group"`
	DisabledReason *string    `json:"disabled_reason"`
	StorageReady   bool       `json:"storage_ready"`
	Editable       bool       `json:"editable"`
}

// bayesCardOut is the card of the group bayes in Administration.
type bayesCardOut struct {
	Limits   bayesCardValues    `json:"limits"`
	Defaults bayesCardValues    `json:"defaults"`
	Cache    bayesCardCache     `json:"cache"`
	Compiles []bayesCardCompile `json:"compiles"`
	Editable bool               `json:"editable"`
}

// bayesCacheEmptied is what the emptying of the cache reports.
type bayesCacheEmptied struct {
	Binaries int64 `json:"binaries"`
	Bytes    int64 `json:"bytes"`
	Kept     int64 `json:"kept"`
}

// bayesCacheEmptyOut is the card, and what was emptied.
type bayesCacheEmptyOut struct {
	bayesCardOut
	Emptied bayesCacheEmptied `json:"emptied"`
}

type mlflowExperimentOut struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type mlflowExperimentsOut struct {
	Experiments []mlflowExperimentOut `json:"experiments"`
}

type mlflowMetricOut struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

type mlflowVersionOut struct {
	Model     string           `json:"model"`
	Version   string           `json:"version"`
	Kind      string           `json:"kind"`
	Variant   *string          `json:"variant"`
	CreatedAt *string          `json:"created_at"`
	Flow      *string          `json:"flow"`
	Node      *string          `json:"node"`
	Metric    *mlflowMetricOut `json:"metric"`
}

type mlflowVersionsOut struct {
	Versions []mlflowVersionOut `json:"versions"`
}

func init() {
	const tag = "models"
	groupPath := map[string]string{"group_id": "string"}
	readNote := "Open to administrators and to observers (read-only access)."
	noGroup := apidocs.Err(404, "Model group not found")
	notBuildable := apidocs.Err(409, "This installation cannot build the group: it needs Kubernetes and the scripting environments configured, "+
		"and a base image for the group's recipe")
	buildBody := []apidocs.Resp{
		apidocs.Err(400, "The request could not be read"), apidocs.Err(413, "The request is larger than 64 KiB"),
		apidocs.Err(422, "The body is not valid JSON, or the sizes are not sizes of the weights (unknown, given twice or none)"),
	}
	notEnabled := apidocs.Err(409, "Enable the group first")
	docRoutes(
		apidocs.Op{
			Method: "GET", Path: "/models/groups", Tag: tag, Summary: "List Model Groups For The Palette",
			Description: "The groups of statistical models as the flow editor's palette reads them: which are enabled, ready and " +
				"usable by the caller. Open to an administrator and to anyone with EDIT on a folder.",
			Responses: []apidocs.Resp{apidocs.OK(modelPaletteOut{}), apidocs.Err(403, "Edit access to a folder is required")},
		},
		apidocs.Op{
			Method: "GET", Path: "/admin/models", Tag: tag, Summary: "List Model Groups",
			Description: "Every group of statistical models, with its state, versions, limits, who may use it and, for a group " +
				"with weights, its licence. " + readNote,
			Responses: []apidocs.Resp{apidocs.OK(modelGroupsOut{}), apidocs.Err(403, "Administrative read access required")},
		},
		apidocs.Op{
			Method: "GET", Path: "/admin/models/{group_id}", Tag: tag, Summary: "Get Model Group", PathTypes: groupPath,
			Description: "One group of statistical models, with the text of its latest versions' lock, build log and self-test. " + readNote,
			Responses:   []apidocs.Resp{apidocs.OK(modelGroupOut{}), apidocs.Err(403, "Administrative read access required"), noGroup},
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/models/{group_id}/enable", Tag: tag, Summary: "Enable Model Group", Auth: apidocs.AuthAdmin,
			PathTypes: groupPath,
			Description: "Creates the group's managed scripting environment and queues the build of its image. A group with " +
				"weights needs the body: the licence's hash (`licence_sha256`), `accept` true and the `sizes` to download; " +
				"the others read none. Not open to API tokens.",
			Body: mgBuildIn{}, BodyOptional: true,
			Responses: append([]apidocs.Resp{apidocs.OK(modelGroupOut{}), noGroup, notBuildable,
				apidocs.Err(409, "The licence of the weights was not accepted, or the one shown is not the one this installation ships")}, buildBody...),
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/models/{group_id}/disable", Tag: tag, Summary: "Disable Model Group", Auth: apidocs.AuthAdmin,
			PathTypes: groupPath, Description: "The group's nodes stop running; its images stay, and enabling it again uses the current version at once. Not open to API tokens.",
			Responses: []apidocs.Resp{apidocs.OK(modelGroupOut{}), noGroup, apidocs.Err(409, "The group is not enabled")},
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/models/{group_id}/rebuild", Tag: tag, Summary: "Rebuild Model Group", Auth: apidocs.AuthAdmin,
			PathTypes: groupPath,
			Description: "Queues a new version of the group's image. The body is as for «enable»: a group with weights asks for the " +
				"licence's acceptance. Not open to API tokens.",
			Body: mgBuildIn{}, BodyOptional: true,
			Responses: append([]apidocs.Resp{apidocs.OK(modelGroupOut{}), noGroup, notBuildable, notEnabled,
				apidocs.Err(409, "A version is still being built, or the licence of the weights was not accepted")}, buildBody...),
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/models/{group_id}/settings", Tag: tag, Summary: "Set Model Group Limits", Auth: apidocs.AuthAdmin,
			PathTypes: groupPath,
			Description: "The CPU, memory, time and row limits of a group's Jobs; they apply to the next run, without a build. " +
				"`max_rows` null means the recipe's. The group must have been enabled once. Not open to API tokens.",
			Body: mgSettingsIn{}, BodyRequired: []string{"cpu_limit", "memory_limit", "max_timeout_seconds"},
			Responses: []apidocs.Resp{apidocs.OK(modelGroupOut{}), noGroup, notEnabled,
				apidocs.Err(422, "The body is not valid JSON, or a limit is out of range or not a Kubernetes quantity")},
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/models/{group_id}/access", Tag: tag, Summary: "Set Model Group Access", Auth: apidocs.AuthAdmin,
			PathTypes: groupPath,
			Description: "Who may use the group: everyone, or the user groups listed in `group_ids` (ignored when `everyone` is true). " +
				"The group must have been enabled once. Not open to API tokens.",
			Body: mgAccessIn{},
			Responses: []apidocs.Resp{apidocs.OK(modelGroupOut{}), noGroup, notEnabled,
				apidocs.Err(422, "The body is not valid JSON, or a user group does not exist (`Unknown group`)")},
		},
		apidocs.Op{
			Method: "GET", Path: "/admin/models/bayes/compile", Tag: tag, Summary: "Get Bayesian Compile Card",
			Description: "The limits in force and the defaults of the Bayesian models' compiles and cache, what the cache holds " +
				"and the latest compiles. A compile of a model the caller may not see carries no model. " + readNote,
			Responses: []apidocs.Resp{apidocs.OK(bayesCardOut{}), apidocs.Err(403, "Administrative read access required"),
				apidocs.Err(404, "There is no model group bayes")},
		},
		apidocs.Op{
			Method: "PUT", Path: "/admin/models/bayes/compile", Tag: tag, Summary: "Set Bayesian Compile Limits", Auth: apidocs.AuthAdmin,
			Description: "Sets the limits of the compiles, the cache and the sampling /tmp. A field left out, null or equal to the default " +
				"means the default. Quantities are whole numbers of Mi or Gi. Not open to API tokens.",
			Body: bayesCardIn{},
			Responses: []apidocs.Resp{apidocs.OK(bayesCardOut{}), apidocs.Err(404, "There is no model group bayes"),
				apidocs.Err(422, "The body is not valid JSON, or a value is out of range")},
		},
		apidocs.Op{
			Method: "POST", Path: "/admin/models/bayes/cache/empty", Tag: tag, Summary: "Empty Bayesian Binaries Cache", Auth: apidocs.AuthAdmin,
			Description: "Deletes the cache's compiled binaries, but those a compile or a run holds now (`kept`). Not open to API tokens.",
			Responses: []apidocs.Resp{apidocs.OK(bayesCacheEmptyOut{}), apidocs.Err(404, "There is no model group bayes"),
				apidocs.Err(502, "The storage did not delete the binaries: nothing was removed")},
		},
		apidocs.Op{
			Method: "GET", Path: "/models/mlflow/{connection_id}/experiments", Tag: tag, Summary: "List Mlflow Experiments",
			Description: "The experiments of an MLflow connection, for a Predict node. Needs CONNECT on the connection's folder.",
			Responses: []apidocs.Resp{apidocs.OK(mlflowExperimentsOut{}), apidocs.Err(403, "No CONNECT on the connection's folder"),
				apidocs.Err(404, "No such MLflow connection, or MLflow does not know the resource"),
				apidocs.Err(502, "MLflow refused the call"), apidocs.Err(504, "The tracking server did not answer in time")},
		},
		apidocs.Op{
			Method: "GET", Path: "/models/mlflow/{connection_id}/versions", Tag: tag, Summary: "List Mlflow Model Versions",
			Description: "The model versions Tabularia registered in an experiment, newest first, at most 500, for a Predict node. " +
				"Needs CONNECT on the connection's folder.",
			Query: []apidocs.Param{{Name: "experiment", Required: true, Description: "The experiment's name."}},
			Responses: []apidocs.Resp{apidocs.OK(mlflowVersionsOut{}), apidocs.Err(403, "No CONNECT on the connection's folder"),
				apidocs.Err(404, "No such MLflow connection or experiment"), apidocs.Err(422, "No experiment was named"),
				apidocs.Err(502, "MLflow refused the call"), apidocs.Err(504, "The tracking server did not answer in time")},
		},
	)
}
