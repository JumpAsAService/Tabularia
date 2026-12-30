package server

// The routes the Go gateway serves and the Python one does not have: the Python gateway is
// no longer extended, so a new route exists only here. Each is declared by hand, as
// Starlette would compile it, and takes its place in the FastAPI table right after the
// route `after` (its first entry: a FastAPI route, or a Go-only one placed before it), so the order the routes are tried in stays FastAPI's for
// all the others. The list is explicit: a Go route that is in neither table is still an
// error (api's TestEveryPythonRouteHasItsGoHandler). A route added here needs its entry in
// the API reference too (api/openapi_*.go): TestEveryGoOnlyRouteIsDocumentedAndNothingElse.
var goOnlyRoutes = []struct {
	after string
	route pyRoute
}{
	// a step's row count and «Cancel» on a slow preview (api/proxy.go)
	// a flow as a JSON file, and back (api/flows_export.go)
	{after: "/flows/{flow_id}/email-test", route: pyRoute{path: "/flows/{flow_id}/export", methods: []string{"GET"}, regex: `^/flows/(?P<flow_id>[^/]+)/export$`}},
	// the ClickHouse servers next to the default one (api/clickhouse_servers.go)
	{after: "/admin/engine-settings/clickhouse-check", route: pyRoute{path: "/admin/clickhouse-servers", methods: []string{"GET"}, regex: `^/admin/clickhouse\-servers$`}},
	{after: "/admin/clickhouse-servers", route: pyRoute{path: "/admin/clickhouse-servers/{name}", methods: []string{"PUT", "DELETE"}, regex: `^/admin/clickhouse\-servers/(?P<name>[^/]+)$`}},
	{after: "/admin/clickhouse-servers/{name}", route: pyRoute{path: "/admin/clickhouse-servers/{name}/check", methods: []string{"POST"}, regex: `^/admin/clickhouse\-servers/(?P<name>[^/]+)/check$`}},
	// the memory of a kind of worker (api/workers_memory.go)
	{after: "/admin/workers/{kind}/scaling", route: pyRoute{path: "/admin/workers/{kind}/memory", methods: []string{"PUT", "DELETE"}, regex: `^/admin/workers/(?P<kind>[^/]+)/memory$`}},
	// the numbers and the charts of Administration → Monitoring (api/monitoring.go)
	{after: "/admin/performance/warehouse", route: pyRoute{path: "/admin/monitoring", methods: []string{"GET"}, regex: `^/admin/monitoring$`}},
	{after: "/git/webhook", route: pyRoute{path: "/projects/{project_id}/flows/import/plan", methods: []string{"POST"}, regex: `^/projects/(?P<project_id>[^/]+)/flows/import/plan$`}},
	{after: "/flows/{flow_id}/export", route: pyRoute{path: "/flows/{flow_id}/publish", methods: []string{"POST"}, regex: `^/flows/(?P<flow_id>[^/]+)/publish$`}},
	{after: "/flows/{flow_id}/publish", route: pyRoute{path: "/flows/{flow_id}/tests", methods: []string{"GET", "POST"}, regex: `^/flows/(?P<flow_id>[^/]+)/tests$`}},
	{after: "/flows/{flow_id}/tests", route: pyRoute{path: "/flows/{flow_id}/tests/run", methods: []string{"POST"}, regex: `^/flows/(?P<flow_id>[^/]+)/tests/run$`}},
	{after: "/flows/{flow_id}/tests/run", route: pyRoute{path: "/flow-tests/{test_id}", methods: []string{"PATCH", "DELETE"}, regex: `^/flow\-tests/(?P<test_id>[^/]+)$`}},
	// flows written to Git (api/flow_git.go)
	{after: "/flow-tests/{test_id}", route: pyRoute{path: "/admin/git", methods: []string{"GET", "PUT"}, regex: `^/admin/git$`}},
	{after: "/admin/git", route: pyRoute{path: "/admin/git/check", methods: []string{"POST"}, regex: `^/admin/git/check$`}},
	{after: "/admin/git/check", route: pyRoute{path: "/admin/git/write-all", methods: []string{"POST"}, regex: `^/admin/git/write\-all$`}},
	{after: "/admin/git/write-all", route: pyRoute{path: "/admin/git/retry", methods: []string{"POST"}, regex: `^/admin/git/retry$`}},
	// an installation follows a branch (api/flow_git_follow.go)
	{after: "/admin/git/retry", route: pyRoute{path: "/admin/git/skip", methods: []string{"POST"}, regex: `^/admin/git/skip$`}},
	{after: "/admin/git/skip", route: pyRoute{path: "/admin/git/follow", methods: []string{"GET"}, regex: `^/admin/git/follow$`}},
	{after: "/admin/git/follow", route: pyRoute{path: "/admin/git/map", methods: []string{"PUT"}, regex: `^/admin/git/map$`}},
	{after: "/admin/git/map", route: pyRoute{path: "/admin/git/sync", methods: []string{"POST"}, regex: `^/admin/git/sync$`}},
	{after: "/admin/git/sync", route: pyRoute{path: "/admin/git/webhook-secret", methods: []string{"POST"}, regex: `^/admin/git/webhook\-secret$`}},
	{after: "/admin/git/webhook-secret", route: pyRoute{path: "/git/webhook", methods: []string{"POST"}, regex: `^/git/webhook$`}},
	{after: "/projects/{project_id}/flows/import/plan", route: pyRoute{path: "/projects/{project_id}/flows/import", methods: []string{"POST"}, regex: `^/projects/(?P<project_id>[^/]+)/flows/import$`}},
	{after: "/tasks/cache-status", route: pyRoute{path: "/tasks/count", methods: []string{"POST"}, regex: `^/tasks/count$`}},
	{after: "/tasks/count", route: pyRoute{path: "/tasks/preview/cancel", methods: []string{"POST"}, regex: `^/tasks/preview/cancel$`}},
	// a step's column profile (api/proxy.go)
	{after: "/tasks/preview/cancel", route: pyRoute{path: "/tasks/profile", methods: []string{"POST"}, regex: `^/tasks/profile$`}},
	// the report of a statistics step, drawn from the rows the test writes (api/proxy.go)
	{after: "/tasks/profile", route: pyRoute{path: "/tasks/stat-report", methods: []string{"POST"}, regex: `^/tasks/stat\-report$`}},
	// the report of a model step's run, drawn from the results it kept (api/proxy_model_report.go)
	{after: "/tasks/stat-report", route: pyRoute{path: "/tasks/model-report", methods: []string{"POST"}, regex: `^/tasks/model\-report$`}},
	// «stop» on a render nobody waits for any more (api/proxy.go)
	{after: "/tasks/model-report", route: pyRoute{path: "/tasks/exports/{task_id}/cancel", methods: []string{"POST"}, regex: `^/tasks/exports/(?P<task_id>[^/]+)/cancel$`}},
	// the flow editor's right-click menu (api/flow_shortcuts.go)
	{after: "/users/me/locale", route: pyRoute{path: "/users/me/flow-shortcuts", methods: []string{"GET", "PUT"}, regex: `^/users/me/flow\-shortcuts$`}},
	// Explore's top level, the objects one changed last (api/explore_recent.go)
	{after: "/search", route: pyRoute{path: "/explore/recent", methods: []string{"GET"}, regex: `^/explore/recent$`}},
	// the home page, each person's grid of widgets (api/home.go)
	{after: "/explore/recent", route: pyRoute{path: "/home", methods: []string{"GET", "PUT"}, regex: `^/home$`}},
	{after: "/home", route: pyRoute{path: "/home/reset", methods: []string{"POST"}, regex: `^/home/reset$`}},
	// what its widgets read that no other page serves (api/home_data.go)
	{after: "/home/reset", route: pyRoute{path: "/home/favourites", methods: []string{"GET"}, regex: `^/home/favourites$`}},
	{after: "/home/favourites", route: pyRoute{path: "/home/favourites/{kind}/{object_id}", methods: []string{"PUT", "DELETE"}, regex: `^/home/favourites/(?P<kind>[^/]+)/(?P<object_id>[^/]+)$`}},
	{after: "/home/favourites/{kind}/{object_id}", route: pyRoute{path: "/home/next-runs", methods: []string{"GET"}, regex: `^/home/next\-runs$`}},
	{after: "/home/next-runs", route: pyRoute{path: "/home/flow-runs", methods: []string{"GET"}, regex: `^/home/flow\-runs$`}},
	// share links: the creators' side and the admin tab (api/share_links.go)
	{after: "/home/flow-runs", route: pyRoute{path: "/share-links", methods: []string{"GET", "POST"}, regex: `^/share\-links$`}},
	{after: "/share-links", route: pyRoute{path: "/share-links/{link_id}/password", methods: []string{"POST"}, regex: `^/share\-links/(?P<link_id>[^/]+)/password$`}},
	{after: "/share-links/{link_id}/password", route: pyRoute{path: "/share-links/{link_id}/revoke", methods: []string{"POST"}, regex: `^/share\-links/(?P<link_id>[^/]+)/revoke$`}},
	{after: "/share-links/{link_id}/revoke", route: pyRoute{path: "/admin/share-links", methods: []string{"GET"}, regex: `^/admin/share\-links$`}},
	{after: "/admin/share-links", route: pyRoute{path: "/admin/share-links/settings", methods: []string{"PUT"}, regex: `^/admin/share\-links/settings$`}},
	// share links: the recipient's side, with no account (api/share_public.go)
	{after: "/admin/share-links/settings", route: pyRoute{path: "/share/{token}", methods: []string{"GET"}, regex: `^/share/(?P<token>[^/]+)$`}},
	{after: "/share/{token}", route: pyRoute{path: "/share/{token}/frame", methods: []string{"GET"}, regex: `^/share/(?P<token>[^/]+)/frame$`}},
	{after: "/share/{token}/frame", route: pyRoute{path: "/share/{token}/session", methods: []string{"POST"}, regex: `^/share/(?P<token>[^/]+)/session$`}},
	{after: "/share/{token}/session", route: pyRoute{path: "/share/{token}/password", methods: []string{"POST"}, regex: `^/share/(?P<token>[^/]+)/password$`}},
	{after: "/share/{token}/password", route: pyRoute{path: "/share/{token}/parameters", methods: []string{"GET"}, regex: `^/share/(?P<token>[^/]+)/parameters$`}},
	{after: "/share/{token}/parameters", route: pyRoute{path: "/share/{token}/data", methods: []string{"POST"}, regex: `^/share/(?P<token>[^/]+)/data$`}},
	{after: "/share/{token}/data", route: pyRoute{path: "/share/{token}/render", methods: []string{"POST"}, regex: `^/share/(?P<token>[^/]+)/render$`}},
	{after: "/share/{token}/render", route: pyRoute{path: "/share/{token}/exports/{handle}", methods: []string{"GET"}, regex: `^/share/(?P<token>[^/]+)/exports/(?P<handle>[^/]+)$`}},
	{after: "/share/{token}/exports/{handle}", route: pyRoute{path: "/share/{token}/exports/{handle}/file", methods: []string{"GET"}, regex: `^/share/(?P<token>[^/]+)/exports/(?P<handle>[^/]+)/file$`}},
	{after: "/share/{token}/exports/{handle}/file", route: pyRoute{path: "/share/{token}/comment", methods: []string{"POST"}, regex: `^/share/(?P<token>[^/]+)/comment$`}},
	// data APIs: the object, its versions and its keys (api/data_apis.go, api/data_apis_keys.go)
	{after: "/share/{token}/comment", route: pyRoute{path: "/data-apis/limits", methods: []string{"GET"}, regex: `^/data\-apis/limits$`}},
	{after: "/data-apis/limits", route: pyRoute{path: "/data-apis", methods: []string{"GET"}, regex: `^/data\-apis$`}},
	{after: "/data-apis", route: pyRoute{path: "/projects/{project_id}/data-apis", methods: []string{"GET", "POST"}, regex: `^/projects/(?P<project_id>[^/]+)/data\-apis$`}},
	{after: "/projects/{project_id}/data-apis", route: pyRoute{path: "/data-apis/{api_id}", methods: []string{"GET", "PATCH", "DELETE"}, regex: `^/data\-apis/(?P<api_id>[^/]+)$`}},
	{after: "/data-apis/{api_id}", route: pyRoute{path: "/data-apis/{api_id}/duplicate", methods: []string{"POST"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/duplicate$`}},
	{after: "/data-apis/{api_id}/duplicate", route: pyRoute{path: "/data-apis/{api_id}/activate", methods: []string{"POST"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/activate$`}},
	{after: "/data-apis/{api_id}/activate", route: pyRoute{path: "/data-apis/{api_id}/pause", methods: []string{"POST"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/pause$`}},
	{after: "/data-apis/{api_id}/pause", route: pyRoute{path: "/data-apis/{api_id}/versions", methods: []string{"GET"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/versions$`}},
	{after: "/data-apis/{api_id}/versions", route: pyRoute{path: "/data-apis/{api_id}/versions/{version}", methods: []string{"GET"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/versions/(?P<version>[^/]+)$`}},
	{after: "/data-apis/{api_id}/versions/{version}", route: pyRoute{path: "/data-apis/{api_id}/versions/{version}/restore", methods: []string{"POST"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/versions/(?P<version>[^/]+)/restore$`}},
	{after: "/data-apis/{api_id}/versions/{version}/restore", route: pyRoute{path: "/data-apis/{api_id}/keys", methods: []string{"GET", "POST"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/keys$`}},
	{after: "/data-apis/{api_id}/keys", route: pyRoute{path: "/data-apis/{api_id}/keys/{key_id}/revoke", methods: []string{"POST"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/keys/(?P<key_id>[^/]+)/revoke$`}},
	{after: "/data-apis/{api_id}/keys/{key_id}/revoke", route: pyRoute{path: "/data-apis/{api_id}/keys/{key_id}/renew", methods: []string{"POST"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/keys/(?P<key_id>[^/]+)/renew$`}},
	// data APIs: their pods, with the pod token of their own API only (api/data_apis_pods.go)
	{after: "/data-apis/{api_id}/keys/{key_id}/renew", route: pyRoute{path: "/internal/data-apis/{api_id}/manifest", methods: []string{"GET"}, regex: `^/internal/data\-apis/(?P<api_id>[^/]+)/manifest$`}},
	{after: "/internal/data-apis/{api_id}/manifest", route: pyRoute{path: "/internal/data-apis/{api_id}/usage", methods: []string{"POST"}, regex: `^/internal/data\-apis/(?P<api_id>[^/]+)/usage$`}},
	// the pods of the consumers of a stream: a batch begun and committed, their configuration and report (api/stream_pods.go)
	{after: "/internal/data-apis/{api_id}/usage", route: pyRoute{path: "/internal/stream-consumers/{consumer_id}/batches", methods: []string{"POST"}, regex: `^/internal/stream\-consumers/(?P<consumer_id>[^/]+)/batches$`}},
	{after: "/internal/stream-consumers/{consumer_id}/batches", route: pyRoute{path: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit", methods: []string{"POST"}, regex: `^/internal/stream\-consumers/(?P<consumer_id>[^/]+)/batches/(?P<batch>[^/]+)/commit$`}},
	{after: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit", route: pyRoute{path: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit-with-rejected", methods: []string{"POST"}, regex: `^/internal/stream\-consumers/(?P<consumer_id>[^/]+)/batches/(?P<batch>[^/]+)/commit\-with\-rejected$`}},
	{after: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit-with-rejected", route: pyRoute{path: "/internal/stream-consumers/{consumer_id}/config", methods: []string{"GET"}, regex: `^/internal/stream\-consumers/(?P<consumer_id>[^/]+)/config$`}},
	{after: "/internal/stream-consumers/{consumer_id}/config", route: pyRoute{path: "/internal/stream-consumers/{consumer_id}/report", methods: []string{"POST"}, regex: `^/internal/stream\-consumers/(?P<consumer_id>[^/]+)/report$`}},
	// data APIs: how their pods are, for the page (api/data_apis_status.go)
	// the consumers of a stream as objects of a folder (api/stream_consumers.go)
	{after: "/internal/stream-consumers/{consumer_id}/report", route: pyRoute{path: "/stream-consumers", methods: []string{"GET"}, regex: `^/stream\-consumers$`}},
	{after: "/stream-consumers", route: pyRoute{path: "/projects/{project_id}/stream-consumers", methods: []string{"GET", "POST"}, regex: `^/projects/(?P<project_id>[^/]+)/stream\-consumers$`}},
	{after: "/projects/{project_id}/stream-consumers", route: pyRoute{path: "/stream-consumers/{consumer_id}", methods: []string{"GET", "PATCH", "DELETE"}, regex: `^/stream\-consumers/(?P<consumer_id>[^/]+)$`}},
	{after: "/stream-consumers/{consumer_id}", route: pyRoute{path: "/stream-consumers/{consumer_id}/start", methods: []string{"POST"}, regex: `^/stream\-consumers/(?P<consumer_id>[^/]+)/start$`}},
	{after: "/stream-consumers/{consumer_id}/start", route: pyRoute{path: "/stream-consumers/{consumer_id}/stop", methods: []string{"POST"}, regex: `^/stream\-consumers/(?P<consumer_id>[^/]+)/stop$`}},
	// their events, for the Runs page and a consumer's page (api/stream_events.go)
	{after: "/stream-consumers/{consumer_id}/stop", route: pyRoute{path: "/stream-consumers/{consumer_id}/events", methods: []string{"GET"}, regex: `^/stream\-consumers/(?P<consumer_id>[^/]+)/events$`}},
	{after: "/stream-consumers/{consumer_id}/events", route: pyRoute{path: "/stream-events", methods: []string{"GET"}, regex: `^/stream\-events$`}},
	{after: "/stream-events", route: pyRoute{path: "/data-apis/{api_id}/status", methods: []string{"GET"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/status$`}},
	// data APIs: the documentation, for the page, with no key (api/data_apis_docs.go)
	{after: "/data-apis/{api_id}/status", route: pyRoute{path: "/data-apis/{api_id}/documentation", methods: []string{"GET"}, regex: `^/data\-apis/(?P<api_id>[^/]+)/documentation$`}},
	// data APIs in Administration: every one, paused or deleted by an administrator (api/data_apis_admin.go)
	{after: "/data-apis/{api_id}/documentation", route: pyRoute{path: "/admin/data-apis", methods: []string{"GET"}, regex: `^/admin/data\-apis$`}},
	{after: "/admin/data-apis", route: pyRoute{path: "/admin/data-apis/{api_id}/pause", methods: []string{"POST"}, regex: `^/admin/data\-apis/(?P<api_id>[^/]+)/pause$`}},
	{after: "/admin/data-apis/{api_id}/pause", route: pyRoute{path: "/admin/data-apis/{api_id}", methods: []string{"DELETE"}, regex: `^/admin/data\-apis/(?P<api_id>[^/]+)$`}},
	// the runtime of a data API, set by an administrator only (api/data_apis_admin.go)
	{after: "/admin/data-apis/{api_id}", route: pyRoute{path: "/admin/data-apis/{api_id}/runtime", methods: []string{"PUT"}, regex: `^/admin/data\-apis/(?P<api_id>[^/]+)/runtime$`}},
	// a Kafka connection's topics and a sample of a topic, read by the gateway (api/connections_kafka.go)
	{after: "/connections/{conn_id}/s3/files", route: pyRoute{path: "/connections/{conn_id}/kafka/topics", methods: []string{"POST"}, regex: `^/connections/(?P<conn_id>[^/]+)/kafka/topics$`}},
	{after: "/connections/{conn_id}/kafka/topics", route: pyRoute{path: "/connections/{conn_id}/kafka/sample", methods: []string{"POST"}, regex: `^/connections/(?P<conn_id>[^/]+)/kafka/sample$`}},
	// the trash: what was deleted and can still be restored, for an administrator (api/trash.go)
	{after: "/admin/data-apis/{api_id}/runtime", route: pyRoute{path: "/trash", methods: []string{"GET"}, regex: `^/trash$`}},
	{after: "/trash", route: pyRoute{path: "/trash/days", methods: []string{"GET"}, regex: `^/trash/days$`}},
	{after: "/trash/days", route: pyRoute{path: "/trash/{item_id}/restore", methods: []string{"POST"}, regex: `^/trash/(?P<item_id>[^/]+)/restore$`}},
	{after: "/trash/{item_id}/restore", route: pyRoute{path: "/trash/{item_id}", methods: []string{"DELETE"}, regex: `^/trash/(?P<item_id>[^/]+)$`}},
	// a scripting environment's version: its internet access, set by an administrator (api/scripting.go)
	{after: "/admin/scripting/environments/{environment_id}/versions/{version_id}/current", route: pyRoute{
		path: "/admin/scripting/environments/{environment_id}/versions/{version_id}", methods: []string{"PATCH"},
		regex: `^/admin/scripting/environments/(?P<environment_id>[^/]+)/versions/(?P<version_id>[^/]+)$`}},
	// the statistical models' groups: the palette's list, and the section of Administration (api/models_admin.go)
	{after: "/admin/scripting/environments/{environment_id}/versions/{version_id}", route: pyRoute{path: "/models/groups", methods: []string{"GET"}, regex: `^/models/groups$`}},
	{after: "/models/groups", route: pyRoute{path: "/admin/models", methods: []string{"GET"}, regex: `^/admin/models$`}},
	{after: "/admin/models", route: pyRoute{path: "/admin/models/{group_id}", methods: []string{"GET"}, regex: `^/admin/models/(?P<group_id>[^/]+)$`}},
	{after: "/admin/models/{group_id}", route: pyRoute{path: "/admin/models/{group_id}/enable", methods: []string{"POST"}, regex: `^/admin/models/(?P<group_id>[^/]+)/enable$`}},
	{after: "/admin/models/{group_id}/enable", route: pyRoute{path: "/admin/models/{group_id}/disable", methods: []string{"POST"}, regex: `^/admin/models/(?P<group_id>[^/]+)/disable$`}},
	{after: "/admin/models/{group_id}/disable", route: pyRoute{path: "/admin/models/{group_id}/rebuild", methods: []string{"POST"}, regex: `^/admin/models/(?P<group_id>[^/]+)/rebuild$`}},
	{after: "/admin/models/{group_id}/rebuild", route: pyRoute{path: "/admin/models/{group_id}/settings", methods: []string{"PUT"}, regex: `^/admin/models/(?P<group_id>[^/]+)/settings$`}},
	{after: "/admin/models/{group_id}/settings", route: pyRoute{path: "/admin/models/{group_id}/access", methods: []string{"PUT"}, regex: `^/admin/models/(?P<group_id>[^/]+)/access$`}},
	// a Predict node's lists: the experiments and the versions Tabularia registered (api/models_mlflow.go)
	// the group bayes's card: the compile limits, the cache of binaries, the sampling /tmp (api/models_admin_bayes.go)
	{after: "/admin/models/{group_id}/access", route: pyRoute{path: "/admin/models/bayes/compile", methods: []string{"GET", "PUT"}, regex: `^/admin/models/bayes/compile$`}},
	{after: "/admin/models/bayes/compile", route: pyRoute{path: "/admin/models/bayes/cache/empty", methods: []string{"POST"}, regex: `^/admin/models/bayes/cache/empty$`}},
	{after: "/admin/models/bayes/cache/empty", route: pyRoute{path: "/models/mlflow/{connection_id}/experiments", methods: []string{"GET"}, regex: `^/models/mlflow/(?P<connection_id>[^/]+)/experiments$`}},
	{after: "/models/mlflow/{connection_id}/experiments", route: pyRoute{path: "/models/mlflow/{connection_id}/versions", methods: []string{"GET"}, regex: `^/models/mlflow/(?P<connection_id>[^/]+)/versions$`}},
	// the saved Bayesian models: the object, its versions and its uses (api/bayes_models.go)
	{after: "/models/mlflow/{connection_id}/versions", route: pyRoute{path: "/bayes-models/check", methods: []string{"POST"}, regex: `^/bayes\-models/check$`}},
	{after: "/bayes-models/check", route: pyRoute{path: "/bayes-models", methods: []string{"GET"}, regex: `^/bayes\-models$`}},
	{after: "/bayes-models", route: pyRoute{path: "/projects/{project_id}/bayes-models", methods: []string{"GET", "POST"}, regex: `^/projects/(?P<project_id>[^/]+)/bayes\-models$`}},
	{after: "/projects/{project_id}/bayes-models", route: pyRoute{path: "/bayes-models/{model_id}", methods: []string{"GET", "PATCH", "DELETE"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)$`}},
	{after: "/bayes-models/{model_id}", route: pyRoute{path: "/bayes-models/{model_id}/duplicate", methods: []string{"POST"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/duplicate$`}},
	{after: "/bayes-models/{model_id}/duplicate", route: pyRoute{path: "/bayes-models/{model_id}/versions", methods: []string{"GET"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/versions$`}},
	{after: "/bayes-models/{model_id}/versions", route: pyRoute{path: "/bayes-models/{model_id}/versions/{version}", methods: []string{"GET"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/versions/(?P<version>[^/]+)$`}},
	{after: "/bayes-models/{model_id}/versions/{version}", route: pyRoute{path: "/bayes-models/{model_id}/versions/{version}/restore", methods: []string{"POST"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/versions/(?P<version>[^/]+)/restore$`}},
	{after: "/bayes-models/{model_id}/versions/{version}/restore", route: pyRoute{path: "/bayes-models/{model_id}/versions/{version}/compile", methods: []string{"POST"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/versions/(?P<version>[^/]+)/compile$`}},
	{after: "/bayes-models/{model_id}/versions/{version}/compile", route: pyRoute{path: "/bayes-models/{model_id}/uses", methods: []string{"GET"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/uses$`}},
	// the runs the Bayesian editor's assistant may read: the nodes' latest runs and one run's facts (api/bayes_runs.go)
	{after: "/bayes-models/{model_id}/uses", route: pyRoute{path: "/bayes-models/{model_id}/runs", methods: []string{"GET"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/runs$`}},
	{after: "/bayes-models/{model_id}/runs", route: pyRoute{path: "/bayes-models/{model_id}/runs/{run_id}/facts", methods: []string{"GET"}, regex: `^/bayes\-models/(?P<model_id>[^/]+)/runs/(?P<run_id>[^/]+)/facts$`}},
	// the semantic models: the object, its draft, its versions (api/semantic_models.go)
	{after: "/bayes-models/{model_id}/runs/{run_id}/facts", route: pyRoute{path: "/semantic-models", methods: []string{"GET"}, regex: `^/semantic\-models$`}},
	{after: "/semantic-models", route: pyRoute{path: "/projects/{project_id}/semantic-models", methods: []string{"GET", "POST"}, regex: `^/projects/(?P<project_id>[^/]+)/semantic\-models$`}},
	{after: "/projects/{project_id}/semantic-models", route: pyRoute{path: "/semantic-models/{model_id}", methods: []string{"GET", "PATCH", "DELETE"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)$`}},
	{after: "/semantic-models/{model_id}", route: pyRoute{path: "/semantic-models/{model_id}/publish", methods: []string{"POST"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/publish$`}},
	{after: "/semantic-models/{model_id}/publish", route: pyRoute{path: "/semantic-models/{model_id}/duplicate", methods: []string{"POST"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/duplicate$`}},
	{after: "/semantic-models/{model_id}/duplicate", route: pyRoute{path: "/semantic-models/{model_id}/versions", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/versions$`}},
	{after: "/semantic-models/{model_id}/versions", route: pyRoute{path: "/semantic-models/{model_id}/versions/{version}", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/versions/(?P<version>[^/]+)$`}},
	{after: "/semantic-models/{model_id}/versions/{version}", route: pyRoute{path: "/semantic-models/{model_id}/versions/{version}/restore", methods: []string{"POST"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/versions/(?P<version>[^/]+)/restore$`}},
	// asked and checked (api/semantic_models_ask.go)
	{after: "/semantic-models/{model_id}/versions/{version}/restore", route: pyRoute{path: "/semantic-models/{model_id}/query", methods: []string{"POST"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/query$`}},
	{after: "/semantic-models/{model_id}/query", route: pyRoute{path: "/semantic-models/{model_id}/query/cancel", methods: []string{"POST"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/query/cancel$`}},
	{after: "/semantic-models/{model_id}/query/cancel", route: pyRoute{path: "/semantic-models/{model_id}/check", methods: []string{"POST"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/check$`}},
	// written to a datasource, on a schedule (api/semantic_models_run.go)
	{after: "/semantic-models/{model_id}/check", route: pyRoute{path: "/semantic-models/{model_id}/run", methods: []string{"POST"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/run$`}},
	{after: "/semantic-models/{model_id}/run", route: pyRoute{path: "/semantic-models/{model_id}/runs", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/runs$`}},
	{after: "/semantic-models/{model_id}/runs", route: pyRoute{path: "/semantic-models/{model_id}/schedule", methods: []string{"PUT"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/schedule$`}},
	// who may be asked as, and who writes a row rule's permissions (api/semantic_models_writers.go)
	{after: "/semantic-models/{model_id}/schedule", route: pyRoute{path: "/semantic-models/{model_id}/ask-as", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/ask\-as$`}},
	{after: "/semantic-models/{model_id}/ask-as", route: pyRoute{path: "/semantic-models/{model_id}/rule-writers", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/rule\-writers$`}},
	// who reads a model, and what publishing the draft would change for them (api/semantic_models_consumers.go)
	{after: "/semantic-models/{model_id}/rule-writers", route: pyRoute{path: "/semantic-models/{model_id}/used-by", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/used\-by$`}},
	{after: "/semantic-models/{model_id}/used-by", route: pyRoute{path: "/semantic-models/{model_id}/publish-impact", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/publish\-impact$`}},
	// a model as a JSON file, and back (api/semantic_models_portable.go)
	{after: "/semantic-models/{model_id}/publish-impact", route: pyRoute{path: "/semantic-models/{model_id}/export", methods: []string{"GET"}, regex: `^/semantic\-models/(?P<model_id>[^/]+)/export$`}},
	{after: "/semantic-models/{model_id}/export", route: pyRoute{path: "/projects/{project_id}/semantic-models/import/plan", methods: []string{"POST"}, regex: `^/projects/(?P<project_id>[^/]+)/semantic\-models/import/plan$`}},
	{after: "/projects/{project_id}/semantic-models/import/plan", route: pyRoute{path: "/projects/{project_id}/semantic-models/import", methods: []string{"POST"}, regex: `^/projects/(?P<project_id>[^/]+)/semantic\-models/import$`}},
}

// mainRoutes is the main application's table: FastAPI's, with the Go-only routes in place.
func mainRoutes() []pyRoute {
	out := make([]pyRoute, 0, len(fastAPIRoutes)+len(goOnlyRoutes))
	placed := make([]bool, len(goOnlyRoutes))
	// a Go-only route may follow another Go-only one: placed right after it, in turn
	var place func(after string)
	place = func(after string) {
		for i, g := range goOnlyRoutes {
			if !placed[i] && g.after == after {
				out = append(out, g.route)
				placed[i] = true
				place(g.route.path)
			}
		}
	}
	for _, p := range fastAPIRoutes {
		out = append(out, p)
		if !p.ws {
			place(p.path)
		}
	}
	for i, g := range goOnlyRoutes {
		if !placed[i] {
			panic("server: the Go-only route " + g.route.path + " follows " + g.after + ", which is not a route")
		}
	}
	return out
}

// GoOnlyRoutes are the routes of goOnlyRoutes, [method, path]: the ones the Go gateway
// answers without a Python twin.
func GoOnlyRoutes() [][2]string {
	var out [][2]string
	for _, g := range goOnlyRoutes {
		for _, m := range g.route.methods {
			out = append(out, [2]string{m, g.route.path})
		}
	}
	return out
}
