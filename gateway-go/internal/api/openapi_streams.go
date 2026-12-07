package api

import (
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kafkaconn"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

// The reference of the consumers of a stream, the Kafka connection's helpers, the trash and a
// scripting version's internet access (see openapi_registry.go).

// streamRefused is the answer to a batch the gateway refuses, and to a pod's other refusals: why
// and, for a batch, where the datasource stands, so that the pod can start again from there. It
// is what the handlers write.
type streamRefused struct {
	Detail  string           `json:"detail"`
	Code    string           `json:"code,omitempty"`
	Offsets *map[int32]int64 `json:"offsets,omitempty"`
}

// kafkaTopicsOut is the answer of the topics' route (what the handler writes).
type kafkaTopicsOut struct {
	Topics []kafkaconn.Topic `json:"topics" openapi:"nullable"`
}

// kafkaFailureOut is the 502 of a Kafka connection that did not do what was asked (what the
// handler writes): `detail.code` says why, `detail.message` has the words.
type kafkaFailureOut struct {
	Detail kafkaFailureDetail `json:"detail"`
}

type kafkaFailureDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

var kafkaFailure = apidocs.Resp{Code: 502, Description: "The brokers did not answer as needed: `detail.code` says why, `detail.message` has the words",
	Body: kafkaFailureOut{}}

// streamConsumerCreateIn and streamConsumerUpdateIn are the two bodies the handlers read into
// streamConsumerIn (api/stream_consumers.go), told apart for the reference: the create one has
// the datasource's name, the update one refuses it. A test keeps their fields with the real one's.
type streamConsumerCreateIn struct {
	Name           string             `json:"name"`
	Description    string             `json:"description"`
	ConnectionID   int64              `json:"connection_id"`
	Topic          string             `json:"topic"`
	Format         string             `json:"format"`
	Columns        []streams.Column   `json:"columns"`
	Settings       streams.SettingsIn `json:"settings"`
	DatasourceName string             `json:"datasource_name"`
}

type streamConsumerUpdateIn struct {
	Name         string             `json:"name"`
	Description  string             `json:"description"`
	ConnectionID int64              `json:"connection_id"`
	Topic        string             `json:"topic"`
	Format       string             `json:"format"`
	Columns      []streams.Column   `json:"columns"`
	Settings     streams.SettingsIn `json:"settings"`
}

const streamPodAuth = "Only the pod token of this very consumer is let in (the pod gets it from its Secret), never a person's session; " +
	"the token is good for nothing else. Answers 401 when the token is not this consumer's or consumers are switched off in this installation."

func init() {
	const tag = "stream-consumers"
	podRefusal := apidocs.Err(401, "Not the pod token of this consumer, or consumers are switched off in this installation")
	docRoutes(
		apidocs.Op{
			Method: "POST", Path: "/internal/stream-consumers/{consumer_id}/batches", NoPathValidation: true, Tag: tag, Summary: "Begin Stream Batch", Auth: apidocs.AuthPod,
			Description: "A consumer's pod begins a batch: it gets the link to upload its Parquet file to. " + streamPodAuth,
			Responses: []apidocs.Resp{apidocs.OK(streams.Begun{}), podRefusal,
				{Code: 409, Description: "The consumer is not on (or has no datasource to feed): `code` is `paused`, and `offsets` says where the datasource stands, when the consumer is known to be off", Body: streamRefused{}}},
		},
		apidocs.Op{
			Method: "POST", Path: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit", NoPathValidation: true, Tag: tag, Summary: "Commit Stream Batch", Auth: apidocs.AuthPod,
			Description: "The pod commits the batch it uploaded, with the rows it holds and the offsets it starts and ends at. " + streamPodAuth,
			Body:        streams.CommitInput{},
			Responses: []apidocs.Resp{apidocs.OK(streams.Committed{}), podRefusal,
				{Code: 404, Description: "No such consumer or batch", Body: streamRefused{}},
				{Code: 409, Description: "`code` says why, `offsets` where the datasource stands: `busy` (a compaction of the datasource is running: try again with the same file), `full` (the datasource holds as many parts as it may and its small parts are being merged: try again with the same file), `paused` (the consumer is not on), `expired` (the batch waited too long: begin another), `stale` (it did not start at the recorded offsets: start again from them)", Body: streamRefused{}},
				{Code: 422, Description: "The body is not a commit, or the file is not what the commit says", Body: streamRefused{}}},
		},
		apidocs.Op{
			Method: "POST", Path: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit-with-rejected", NoPathValidation: true, Tag: tag,
			Summary: "Commit Stream Batch With Rejected Messages", Auth: apidocs.AuthPod,
			Description: "The commit of a batch that set messages aside (`rejected` > 0): the same as the commit, at a route a gateway of before does not have, " +
				"so that during an upgrade it answers 404 and the pod tries again, instead of committing the rows without the messages set aside. " + streamPodAuth,
			Body: streams.CommitInput{},
			Responses: []apidocs.Resp{apidocs.OK(streams.Committed{}), podRefusal,
				{Code: 404, Description: "No such consumer or batch", Body: streamRefused{}},
				{Code: 409, Description: "As the commit's", Body: streamRefused{}},
				{Code: 422, Description: "The body is not a commit, or a file is not what the commit says", Body: streamRefused{}}},
		},
		apidocs.Op{
			Method: "GET", Path: "/internal/stream-consumers/{consumer_id}/config", NoPathValidation: true, Tag: tag, Summary: "Read Stream Consumer Configuration", Auth: apidocs.AuthPod,
			Description: "What the pod reads with: its topic, columns, batch limits, group, connection and the offsets recorded. " + streamPodAuth,
			Responses: []apidocs.Resp{apidocs.OK(streams.PodConfig{}), podRefusal,
				{Code: 404, Description: "The consumer was deleted meanwhile", Body: streamRefused{}},
				{Code: 409, Description: "The consumer cannot be read with: its connection is not a Kafka one, or its columns are not valid", Body: streamRefused{}}},
		},
		apidocs.Op{
			Method: "POST", Path: "/internal/stream-consumers/{consumer_id}/report", NoPathValidation: true, Tag: tag, Summary: "Report Stream Consumer", Auth: apidocs.AuthPod,
			Description: "The pod says what it is doing. The answer is its poll: the consumer's state and revision now. " + streamPodAuth,
			Body:        streams.Report{}, BodyRequired: []string{"doing"},
			Responses: []apidocs.Resp{apidocs.OK(streams.Polled{}), podRefusal,
				apidocs.Err(404, "The consumer was deleted meanwhile"),
				apidocs.Err(413, "A report is larger than the limit"), apidocs.Err(422, "Not a report: `doing` is one of starting, reading, committing, waiting, stopped, paused, or a text or a list is too long")},
		},
		apidocs.Op{
			Method: "GET", Path: "/stream-consumers", Tag: tag, Summary: "List Stream Consumers",
			Description: "Every consumer of a stream in the folders the person may read (all of them for an administrator).",
			Responses:   []apidocs.Resp{apidocs.OK([]streamConsumerOut{})},
		},
		apidocs.Op{
			Method: "GET", Path: "/projects/{project_id}/stream-consumers", Tag: tag, Summary: "List Folder Stream Consumers",
			Description: "The consumers of a stream in one folder; the folders the person may not read give an empty list.",
			Responses:   []apidocs.Resp{apidocs.OK([]streamConsumerOut{})},
		},
		apidocs.Op{
			Method: "POST", Path: "/projects/{project_id}/stream-consumers", Tag: tag, Summary: "Create Stream Consumer",
			Description: "Makes a consumer, a draft, the datasource it feeds and the datasource of the messages it sets aside (`<the datasource's name> – rejected`). Needs EDIT on the folder and CONNECT on the Kafka connection. " +
				"`name`, `connection_id`, `topic` and `columns` are needed; the format is `json`, the description empty and the datasource named as the consumer unless said. " +
				"A field that is not one of these is refused.",
			Body: streamConsumerCreateIn{}, BodyRequired: []string{"name", "connection_id", "topic", "columns"},
			Responses: []apidocs.Resp{{Code: 201, Description: "Created", Body: streamConsumerOut{}},
				apidocs.Err(403, "No EDIT on the folder or no CONNECT on the connection"), apidocs.Err(404, "No such folder"),
				apidocs.Err(409, "A consumer or a datasource of this name exists in the folder, or the folder or connection is gone"),
				apidocs.Err(422, "The body is not valid (a missing field, an unknown one, a name, topic, column or setting that is not valid), the connection does not exist or is not a Kafka one")},
		},
		apidocs.Op{
			Method: "GET", Path: "/stream-consumers/{consumer_id}", Tag: tag, Summary: "Get Stream Consumer",
			Description: "A consumer with its status, its report and the offsets recorded.",
			Responses:   []apidocs.Resp{apidocs.OK(streamConsumerOut{}), apidocs.Err(404, "No such consumer, or one the person may not see")},
		},
		apidocs.Op{
			Method: "PATCH", Path: "/stream-consumers/{consumer_id}", Tag: tag, Summary: "Update Stream Consumer",
			Description: "Changes what is sent. Needs EDIT on the folder (and CONNECT on the new connection, when `connection_id` changes). " +
				"The topic, format, connection and columns change only while the consumer is off and has not read from its topic. " +
				"The datasource is renamed on its own page, so `datasource_name` is refused.",
			Body: streamConsumerUpdateIn{},
			Responses: []apidocs.Resp{apidocs.OK(streamConsumerOut{}),
				apidocs.Err(403, "No EDIT on the folder, or no CONNECT on the new connection"),
				apidocs.Err(404, "No such consumer"),
				apidocs.Err(409, "The name is taken, the connection is gone, or the topic, connection or columns change while the consumer is on or after it has read from its topic"),
				apidocs.Err(422, "The body is not valid, has a field that is not one of these (`datasource_name` among them), or the new connection does not exist or is not a Kafka one")},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/stream-consumers/{consumer_id}", Tag: tag, Summary: "Delete Stream Consumer",
			Description: "Puts the consumer, its offsets, its status and its events in the trash. The datasource it fed stays.",
			Responses:   []apidocs.Resp{apidocs.NoContent(), apidocs.Err(403, "No EDIT on the folder"), apidocs.Err(404, "No such consumer")},
		},
		apidocs.Op{
			Method: "POST", Path: "/stream-consumers/{consumer_id}/start", Tag: tag, Summary: "Start Stream Consumer",
			Description: "Turns the consumer on (its pod is started). Needs RUN on the folder. A consumer already on is answered as it is.",
			Responses: []apidocs.Resp{apidocs.OK(streamConsumerOut{}), apidocs.Err(403, "No RUN on the folder"), apidocs.Err(404, "No such consumer"),
				apidocs.Err(409, "Not on Kubernetes with streams switched on, the columns are not valid, or the connection is not a Kafka one")},
		},
		apidocs.Op{
			Method: "POST", Path: "/stream-consumers/{consumer_id}/stop", Tag: tag, Summary: "Stop Stream Consumer",
			Description: "Turns a consumer that is on off (paused). Needs RUN on the folder.",
			Responses: []apidocs.Resp{apidocs.OK(streamConsumerOut{}), apidocs.Err(403, "No RUN on the folder"), apidocs.Err(404, "No such consumer"),
				apidocs.Err(409, "The consumer is not on")},
		},
		apidocs.Op{
			Method: "GET", Path: "/stream-consumers/{consumer_id}/events", Tag: tag, Summary: "List Stream Consumer Events",
			Description: "A consumer's starts and stops (with who), and its failures and recoveries (seen in its pod's report or in the cluster), the newest first. " +
				"A failure is written when the pod or the cluster turns from well to failing, a recovery when it is at work again. Kept 90 days.",
			Query:     []apidocs.Param{{Name: "limit", Type: "integer", Description: "1 to 200 (default 50)"}},
			Responses: []apidocs.Resp{apidocs.OK([]StreamEventOut{}), apidocs.Err(404, "No such consumer, or one the person may not see")},
		},
		apidocs.Op{
			Method: "GET", Path: "/stream-events", Tag: tag, Summary: "Search Stream Events",
			Description: "The events of the consumers in the folders the person may read (all of them for an administrator), the newest first: the Runs page's. " +
				"Not their batches: a batch is not a run.",
			Query: []apidocs.Param{
				{Name: "kind", Description: "one kind of event; all when left out", Enum: []any{"start", "stop", "failure", "recovery"}},
				{Name: "q", Description: "searched in the failures' reasons and the consumers' names and topics"},
				{Name: "limit", Type: "integer", Description: "1 to 200 (default 50)"}, {Name: "offset", Type: "integer", Description: "from 0 (default)"}},
			Responses: []apidocs.Resp{apidocs.OK(StreamEventsPage{}), apidocs.Invalid()},
		},

		apidocs.Op{
			Method: "POST", Path: "/connections/{conn_id}/kafka/topics", Tag: "connections", Summary: "List Kafka Topics",
			Description: "The topics of a Kafka connection, read by the gateway. Needs CONNECT on the connection's folder. The cluster's own topics only when `internal` is true. " +
				"It only reads, but a read-only API token is refused all the same.",
			Body: kafkaTopicsIn{}, BodyOptional: true,
			Responses: []apidocs.Resp{apidocs.OK(kafkaTopicsOut{}), apidocs.Err(403, "No CONNECT on the connection"),
				apidocs.Err(404, "No such connection"), apidocs.Err(422, "Not a Kafka connection, or the body is not JSON"), kafkaFailure},
		},
		apidocs.Op{
			Method: "POST", Path: "/connections/{conn_id}/kafka/sample", Tag: "connections", Summary: "Sample Kafka Topic",
			Description: "A few messages of a topic and the columns they propose. No consumer group is used and nothing is committed. " +
				"`topic` is needed (at most 249 characters); `from` is `oldest` (default) or `newest`; `count` is 1 to 50 (default 20). " +
				"It only reads, but a read-only API token is refused all the same.",
			Body: kafkaSampleIn{}, BodyRequired: []string{"topic"},
			Responses: []apidocs.Resp{apidocs.OK(kafkaconn.Sampled{}), apidocs.Err(403, "No CONNECT on the connection"),
				apidocs.Err(404, "No such connection"), apidocs.Err(422, "Not a Kafka connection, the topic is missing, or `from` or `count` is not valid"), kafkaFailure},
		},

		apidocs.Op{
			Method: "GET", Path: "/trash", Tag: "trash", Summary: "List Trash", Auth: apidocs.AuthSession,
			Description: "What was deleted and can still be restored, the newest first. For administrators and observers.",
			Query: []apidocs.Param{
				{Name: "project_id", Type: "integer", Description: "Only what was in this folder"},
				{Name: "top", Type: "boolean", Description: "`true`: only what was at the top, in no folder"},
				{Name: "kind", Description: "Only this kind of object"}},
			Responses: []apidocs.Resp{apidocs.OK(trashListOut{}), apidocs.Err(403, "Not an administrator or an observer"),
				apidocs.Err(422, "`project_id` is not a number, or `kind` is not one the trash keeps")},
		},
		apidocs.Op{
			Method: "GET", Path: "/trash/days", Tag: "trash", Summary: "Get Trash Days",
			Description: "For how long a deletion can be taken back: what the dialog of a deletion tells everybody.",
			Responses:   []apidocs.Resp{apidocs.OK(trashDaysOut{})},
		},
		apidocs.Op{
			Method: "POST", Path: "/trash/{item_id}/restore", NoPathValidation: true, Tag: "trash", Summary: "Restore From Trash", Auth: apidocs.AuthAdmin,
			Description: "Puts the object back as it was. `name` gives it another name (1 to 200 characters), when its own is taken. " +
				"Only the object comes back, not what it reads: a report or dashboard whose dataset reads an object that is itself in the trash is restored all the same, " +
				"and `missing` names what it still lacks.",
			Body: trashRestoreIn{}, BodyOptional: true,
			Responses: []apidocs.Resp{apidocs.OK(trashRestoredOut{}), apidocs.Err(404, "Not in the trash"),
				apidocs.Err(409, "The name is taken, something it needs is gone or is in the trash (a folder, a connection it notifies through), "+
					"its file was already deleted from the storage, or a data API would pass the installation's most data APIs or most pods together"),
				apidocs.Err(422, "The name is not 1 to 200 characters, or the body is not JSON")},
		},
		apidocs.Op{
			Method: "DELETE", Path: "/trash/{item_id}", NoPathValidation: true, Tag: "trash", Summary: "Purge From Trash", Auth: apidocs.AuthAdmin,
			Description: "Deletes the item for good now, before its days end.",
			Responses:   []apidocs.Resp{apidocs.NoContent(), apidocs.Err(404, "Not in the trash")},
		},

		apidocs.Op{
			Method: "PATCH", Path: "/admin/scripting/environments/{environment_id}/versions/{version_id}", Tag: "scripting",
			Summary: "Change Environment Version", Auth: apidocs.AuthAdmin,
			Description: "Whether the version's scripts and notebooks may reach the internet. It holds from their next run: a pod already running keeps the network it started with. " +
				"A version that is already as asked changes nothing. Refused to an API token. The answer is the whole environment, each version with its `internet_access`.",
			Body: versionChangeIn{}, BodyRequired: []string{"internet_access"},
			Responses: []apidocs.Resp{
				{Code: 200, Description: "The environment, as it is now", Body: apidocs.Raw{"$ref": "#/components/schemas/EnvironmentOut"}},
				apidocs.Err(404, "No such environment or version"),
				apidocs.Err(409, "Scripting environments are off: they need Kubernetes (SCRIPTS__ENABLED), or SCRIPTS__NAMESPACE and SCRIPTS__REGISTRY are not set")},
		},
	)
	// the scripting environments the Python gateway documents: the Go gateway also says whether a
	// version may reach the internet, and how the egress proxy of those that may not is reached
	docAlias(scVersion{}, "app__routes__scripting__VersionOut")
	docAlias(scVariable{}, "app__routes__scripting__VariableOut")
	docAlias(environmentSummary{}, "EnvironmentSummary")
	docAlias(environmentOut{}, "EnvironmentOut")
	docAlias(editorVariable{}, "app__routes__scripting__EditorVariable")
	docAlias(editorEnvironment{}, "EditorEnvironment")
	docAlias(storageOut{}, "StorageOut")
	docAlias(scriptingOut{}, "ScriptingOut")
}

// trashListOut is the answer of the trash's list.
type trashListOut struct {
	Days  int64      `json:"days"`
	Items []trashOut `json:"items"`
}

// trashDaysOut is the answer of the days' route.
type trashDaysOut struct {
	Days int64 `json:"days"`
}

// trashRestoredOut is what a restore answers: the object that is back and what it still misses.
type trashRestoredOut struct {
	Kind      string         `json:"kind"`
	ObjectID  int64          `json:"object_id"`
	Name      string         `json:"name"`
	ProjectID *int64         `json:"project_id"`
	Missing   []trashMissing `json:"missing"`
}

// versionChangeIn is the body of a version's change (the Python model VersionChange).
type versionChangeIn struct {
	InternetAccess bool `json:"internet_access"`
}
