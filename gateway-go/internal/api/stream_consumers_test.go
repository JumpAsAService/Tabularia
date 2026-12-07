package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// The consumers of a stream as objects of a folder, through the routes as the server mounts
// them, on a database of the test alone (the trash's world). What is defended: a consumer is
// made with the datasource it feeds, in one go; its checks and its rights; what it has read
// fixes its topic, connection and columns; it is started and stopped; it goes into the trash
// with its offsets and its status, and comes back stopped, its datasource left as it was; what
// it holds (its datasource, its connection, its folder) cannot be deleted under it.

func (w *trashWorld) kafka(name string, folder int64) int64 {
	return w.mk("connections", row{"name": name, "project_id": folder, "db_type": "kafka", "host": "broker:9092",
		"extra": `{"security": "plaintext"}`})
}

func streamBody(conn int64, more map[string]any) map[string]any {
	body := map[string]any{"name": "Orders", "connection_id": conn, "topic": "orders",
		"columns": []map[string]string{{"name": "id", "type": "integer", "path": "id"}, {"name": "country", "type": "text", "path": "customer.country"}}}
	for k, v := range more {
		body[k] = v
	}
	return body
}

func streamOut(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return out
}

func TestAConsumerIsMadeWithTheDatasourceItFeeds(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.kafka("Kafka", w.folder)
	rec, got := w.doing(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder),
		streamBody(conn, map[string]any{"datasource_name": "Orders stream", "settings": map[string]any{"batch_rows": 500, "batch_seconds": 10, "start": "latest"}}))
	w.leaves(rec, got, http.StatusCreated, left{added: map[string]int{"stream_consumers": 1, "datasources": 2, "audit_logs": 1}})
	out := streamOut(t, rec.Body.Bytes())
	id := int64(out["id"].(float64))
	ds := out["datasource"].(map[string]any)
	if rj, _ := out["rejects_datasource"].(map[string]any); rj == nil || rj["name"] != "Orders stream – rejected" {
		t.Fatalf("the rejected messages' datasource: %v", out["rejects_datasource"])
	}
	if out["state"] != "draft" || ds["name"] != "Orders stream" || out["has_read"] != false || out["can_edit"] != true ||
		out["on_kubernetes"] != true || out["format"] != "json" {
		t.Fatalf("%s", rec.Body)
	}
	if s := out["settings"].(map[string]any); s["batch_rows"] != 500.0 || s["batch_seconds"] != 10.0 || s["start"] != "latest" {
		t.Fatalf("%v", s)
	}
	if n := w.count(`SELECT count(*) FROM datasources WHERE id = $1 AND kind = 'stream' AND key = '' AND owner_id = $2 AND project_id = $3`,
		int64(ds["id"].(float64)), w.editor.ID, w.folder); n != 1 {
		t.Fatal("the datasource is not a stream's, empty, the person's, in the folder")
	}
	// read back, in the folder's list and in the whole list
	if rec := w.call(w.editor, http.MethodGet, fmt.Sprintf("/stream-consumers/%d", id), nil); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"offsets":{}`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{fmt.Sprintf("/projects/%d/stream-consumers", w.folder), "/stream-consumers"} {
		rec := w.call(w.editor, http.MethodGet, path, nil)
		var list []map[string]any
		if json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list) != 1 || list[0]["name"] != "Orders" {
			t.Fatalf("%s: %s", path, rec.Body)
		}
	}
	// a name taken: the consumer's, then the datasource's (defaulting to the consumer's own)
	rec, got = w.doing(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
	w.refused(rec, got, http.StatusConflict, "There is already a consumer 'Orders'")
	rec, got = w.doing(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder),
		streamBody(conn, map[string]any{"name": "Payments", "datasource_name": "Orders stream"}))
	w.refused(rec, got, http.StatusConflict, "There is already a datasource 'Orders stream'")
}

func TestAConsumersDefinitionIsChecked(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.kafka("Kafka", w.folder)
	pg := w.mk("connections", row{"name": "Postgres", "project_id": w.folder, "db_type": "postgresql"})
	path := fmt.Sprintf("/projects/%d/stream-consumers", w.folder)
	for body, sentence := range map[string]map[string]any{
		"A topic's name has only letters":              streamBody(conn, map[string]any{"topic": "orders and more"}),
		"come with the schema registry":                streamBody(conn, map[string]any{"format": "avro"}),
		"kept for the message's own columns":           streamBody(conn, map[string]any{"columns": []map[string]string{{"name": "_id", "type": "integer"}}}),
		"is declared twice (the case aside)":           streamBody(conn, map[string]any{"columns": []map[string]string{{"name": "id", "type": "text"}, {"name": "ID", "type": "json"}}}),
		"the path a..b has an empty key":               streamBody(conn, map[string]any{"columns": []map[string]string{{"name": "a..b", "type": "text"}}}),
		"is not a type (text, integer":                 streamBody(conn, map[string]any{"columns": []map[string]string{{"name": "a", "type": "money"}}}),
		"A consumer declares 1 to 500 columns":         streamBody(conn, map[string]any{"columns": []map[string]string{}}),
		"has an empty key":                             streamBody(conn, map[string]any{"columns": []map[string]string{{"name": "a", "type": "text", "path": "x..y"}}}),
		"A batch closes after 5 to 3600 seconds":       streamBody(conn, map[string]any{"settings": map[string]any{"batch_rows": 10, "batch_seconds": 1, "start": "earliest"}}),
		"needs the moment":                             streamBody(conn, map[string]any{"settings": map[string]any{"batch_rows": 10, "batch_seconds": 60, "start": "time"}}),
		"A consumer reads through a Kafka connection":  streamBody(pg, nil),
		"needs a name, a connection, a topic":          {"name": "Orders"},
		"not valid JSON, or not of the expected shape": streamBody(conn, map[string]any{"replicas": 3}),
	} {
		rec, got := w.doing(w.editor, http.MethodPost, path, sentence)
		w.refused(rec, got, http.StatusUnprocessableEntity, body)
	}
}

func TestWhoMayDoWhatWithAConsumer(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.kafka("Kafka", w.folder)
	viewer := w.user("viewer", false)
	w.mk("permissions", row{"project_id": w.folder, "user_id": viewer.ID, "capability": "view"})
	_ = w.call(viewer, http.MethodGet, "/projects", nil) // the session's first request, made apart
	outsider := w.user("outsider", false)
	_ = w.call(outsider, http.MethodGet, "/projects", nil)
	path := fmt.Sprintf("/projects/%d/stream-consumers", w.folder)
	rec, got := w.doing(viewer, http.MethodPost, path, streamBody(conn, nil))
	w.refused(rec, got, http.StatusForbidden, "Missing 'edit' permission")
	// a connection in a folder the person may not connect with
	other := w.mk("projects", row{"name": "Elsewhere"})
	w.mk("permissions", row{"project_id": other, "user_id": w.editor.ID, "capability": "view"})
	hidden := w.kafka("Kafka elsewhere", other)
	rec, got = w.doing(w.editor, http.MethodPost, path, streamBody(hidden, nil))
	w.refused(rec, got, http.StatusForbidden, "Missing 'connect' permission")
	rec = w.call(w.editor, http.MethodPost, path, streamBody(conn, nil))
	id := int64(streamOut(t, rec.Body.Bytes())["id"].(float64))
	one := fmt.Sprintf("/stream-consumers/%d", id)
	// the viewer sees it, and may do nothing with it; the outsider does not see it
	if rec := w.call(viewer, http.MethodGet, one, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"can_edit":false`) ||
		!strings.Contains(rec.Body.String(), `"can_run":false`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	for _, m := range []struct{ method, path string }{{http.MethodPatch, one}, {http.MethodDelete, one}, {http.MethodPost, one + "/start"}} {
		rec, got := w.doing(viewer, m.method, m.path, map[string]any{"name": "Mine"})
		if m.method == http.MethodDelete || strings.HasSuffix(m.path, "start") {
			rec, got = w.doing(viewer, m.method, m.path, nil)
		}
		w.refused(rec, got, http.StatusForbidden, "Missing")
	}
	if rec := w.call(outsider, http.MethodGet, one, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("%d", rec.Code)
	}
	if rec := w.call(outsider, http.MethodGet, "/stream-consumers", nil); rec.Body.String() != "[]" {
		t.Fatalf("%s", rec.Body)
	}
}

func TestWhatAConsumerHasReadFixesItsTopicAndColumns(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.kafka("Kafka", w.folder)
	conn2 := w.kafka("Kafka 2", w.folder)
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
	id := int64(streamOut(t, rec.Body.Bytes())["id"].(float64))
	one := fmt.Sprintf("/stream-consumers/%d", id)
	// before it reads: everything may change
	rec, got := w.doing(w.editor, http.MethodPatch, one, map[string]any{"topic": "payments", "connection_id": conn2,
		"columns": []map[string]string{{"name": "amount", "type": "number", "path": "amount"}}})
	w.leaves(rec, got, http.StatusOK, left{changed: map[string]int{"stream_consumers.columns": 1, "stream_consumers.connection_id": 1,
		"stream_consumers.topic": 1, "stream_consumers.updated_at": 1}, added: map[string]int{"audit_logs": 1}})
	// on: its topic, connection and columns wait for it to be stopped (a batch may be in flight)
	w.exec(`UPDATE stream_consumers SET state = 'active' WHERE id = $1`, id)
	rec, got = w.doing(w.editor, http.MethodPatch, one, map[string]any{"topic": "orders"})
	w.refused(rec, got, http.StatusConflict, "Stop the consumer before changing its topic, connection or columns")
	w.exec(`UPDATE stream_consumers SET state = 'paused' WHERE id = $1`, id)
	// the datasource is renamed on its own page
	rec, got = w.doing(w.editor, http.MethodPatch, one, map[string]any{"datasource_name": "Other"})
	w.refused(rec, got, http.StatusUnprocessableEntity, "renamed on its own page")
	// an offset recorded: the topic, the connection and the columns stay; the rest changes
	w.mk("stream_offsets", row{"consumer_id": id, "partition": 0, "next_offset": 12})
	for _, body := range []map[string]any{{"topic": "orders"}, {"connection_id": conn},
		{"columns": []map[string]string{{"name": "amount", "type": "text", "path": "amount"}}}} {
		rec, got := w.doing(w.editor, http.MethodPatch, one, body)
		w.refused(rec, got, http.StatusConflict, "its topic, connection and columns stay as they are")
	}
	rec, got = w.doing(w.editor, http.MethodPatch, one, map[string]any{"name": "Payments", "description": "every payment",
		"settings": map[string]any{"batch_rows": 50, "batch_seconds": 30, "start": "earliest"}})
	w.leaves(rec, got, http.StatusOK, left{changed: map[string]int{"stream_consumers.name": 1, "stream_consumers.description": 1,
		"stream_consumers.settings": 1, "stream_consumers.updated_at": 1}, added: map[string]int{"audit_logs": 1}})
	if out := streamOut(t, rec.Body.Bytes()); out["name"] != "Payments" || out["has_read"] != true || out["topic"] != "payments" {
		t.Fatalf("%s", rec.Body)
	}
	// nothing changed: nothing written
	rec, got = w.doing(w.editor, http.MethodPatch, one, map[string]any{"name": "Payments", "topic": "payments"})
	w.leaves(rec, got, http.StatusOK, left{})
}

func TestAConsumerIsStartedAndStopped(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.kafka("Kafka", w.folder)
	runner := w.user("runner", false)
	for _, c := range []string{"view", "run"} {
		w.mk("permissions", row{"project_id": w.folder, "user_id": runner.ID, "capability": c})
	}
	_ = w.call(runner, http.MethodGet, "/projects", nil)
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
	id := int64(streamOut(t, rec.Body.Bytes())["id"].(float64))
	one := fmt.Sprintf("/stream-consumers/%d", id)
	w.exec(`UPDATE stream_consumers SET pod_token_hash = 'a token of before' WHERE id = $1`, id)
	rec, got := w.doing(runner, http.MethodPost, one+"/stop", nil)
	w.refused(rec, got, http.StatusConflict, "Only a consumer that is on can be stopped")
	rec, got = w.doing(runner, http.MethodPost, one+"/start", nil)
	w.leaves(rec, got, http.StatusOK, left{changed: map[string]int{"stream_consumers.state": 1, "stream_consumers.updated_at": 1},
		cut: map[string]int{"stream_consumers.pod_token_hash": 1}, added: map[string]int{"audit_logs": 1, "stream_events": 1}})
	if n := w.count(`SELECT count(*) FROM stream_consumers WHERE id = $1 AND state = 'active' AND pod_token_hash IS NULL`, id); n != 1 {
		t.Fatal("started, its pod's token not forgotten")
	}
	// started again: nothing
	rec, got = w.doing(runner, http.MethodPost, one+"/start", nil)
	w.leaves(rec, got, http.StatusOK, left{})
	rec, got = w.doing(runner, http.MethodPost, one+"/stop", nil)
	w.leaves(rec, got, http.StatusOK, left{changed: map[string]int{"stream_consumers.state": 1, "stream_consumers.updated_at": 1},
		added: map[string]int{"audit_logs": 1, "stream_events": 1}})
	if n := w.count(`SELECT count(*) FROM stream_events WHERE consumer_id = $1 AND actor_id = $2 AND kind IN ('start', 'stop')`, id, runner.ID); n != 2 {
		t.Fatalf("the start and the stop, with who: %d", n)
	}
	// columns broken by hand, or a connection no longer Kafka: said, not started
	w.exec(`UPDATE stream_consumers SET columns = '[]' WHERE id = $1`, id)
	rec, got = w.doing(runner, http.MethodPost, one+"/start", nil)
	w.refused(rec, got, http.StatusConflict, "The consumer cannot start: a consumer declares 1 to 500 columns")
	w.exec(`UPDATE stream_consumers SET columns = '[{"name": "id", "type": "integer", "path": "id"}]' WHERE id = $1`, id)
	w.exec(`UPDATE connections SET db_type = 'postgresql' WHERE id = $1`, conn)
	rec, got = w.doing(runner, http.MethodPost, one+"/start", nil)
	w.refused(rec, got, http.StatusConflict, "its connection is not a Kafka connection")
	// without Kubernetes: made and edited, never started
	w.exec(`UPDATE connections SET db_type = 'kafka' WHERE id = $1`, conn)
	w.d.Config.ScriptsEnabled = false
	rec, got = w.doing(runner, http.MethodPost, one+"/start", nil)
	w.refused(rec, got, http.StatusConflict, "Consumers of a stream need Kubernetes")
	if rec := w.call(runner, http.MethodGet, one, nil); !strings.Contains(rec.Body.String(), `"on_kubernetes":false`) {
		t.Fatalf("%s", rec.Body)
	}
}

func TestDeletingAConsumerTakesItsOffsetsAndStatusAndLeavesItsDatasource(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		conn := w.kafka("Kafka", w.folder)
		rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
		out := streamOut(t, rec.Body.Bytes())
		id := int64(out["id"].(float64))
		ds := int64(out["datasource"].(map[string]any)["id"].(float64))
		w.exec(`UPDATE stream_consumers SET state = 'active', pod_token_hash = 'the pod''s' WHERE id = $1`, id)
		w.mk("stream_offsets", row{"consumer_id": id, "partition": 0, "next_offset": 40})
		w.mk("stream_offsets", row{"consumer_id": id, "partition": 1, "next_offset": 38})
		w.mk("stream_status", row{"consumer_id": id, "batches": 3, "rows": 78, "report": `{"doing": "reading"}`, "last_batch": "{}", "cluster": "{}"})
		w.mk("stream_events", row{"consumer_id": id, "kind": "failure", "source": "pod", "detail": "the broker is gone"})
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/stream-consumers/%d", id), nil)
		w.leaves(rec, got, http.StatusNoContent, left{removed: map[string]int{"stream_consumers": 1, "stream_offsets": 2, "stream_status": 1, "stream_events": 1},
			added: map[string]int{"audit_logs": 1}})
		if n := w.count(`SELECT count(*) FROM datasources WHERE id = $1`, ds); n != 1 {
			t.Fatal("the datasource left with its consumer")
		}
		// it comes back stopped, with no token, its offsets and totals as they were
		w.restored("stream_consumer", id, left{changed: map[string]int{"stream_consumers.state": 1},
			cut: map[string]int{"stream_consumers.pod_token_hash": 1}, added: map[string]int{"audit_logs": 2}})
		if w.on() {
			if n := w.count(`SELECT (SELECT count(*) FROM stream_consumers WHERE id = $1 AND state = 'paused' AND pod_token_hash IS NULL)
				+ (SELECT count(*) FROM stream_offsets WHERE consumer_id = $1) + (SELECT count(*) FROM stream_status WHERE consumer_id = $1 AND rows = 78)
				+ (SELECT count(*) FROM stream_events WHERE consumer_id = $1)`, id); n != 5 {
				t.Fatalf("restored: %d", n)
			}
		}
	})
}

func TestWhatAConsumerHoldsIsNotDeletedUnderIt(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		conn := w.kafka("Kafka", w.folder)
		rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
		out := streamOut(t, rec.Body.Bytes())
		ds := int64(out["datasource"].(map[string]any)["id"].(float64))
		rejects := int64(out["rejects_datasource"].(map[string]any)["id"].(float64))
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/datasources/%d", ds), nil)
		w.refused(rec, got, http.StatusConflict, "The datasource is fed by the consumer 'Orders': delete it first")
		rec, got = w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/datasources/%d", rejects), nil)
		w.refused(rec, got, http.StatusConflict, "The datasource is fed by the consumer 'Orders': delete it first")
		rec, got = w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil)
		w.refused(rec, got, http.StatusConflict, "Consumers of a stream read through the connection ('Orders')")
		// its datasource and its connection elsewhere: the consumer alone keeps the folder
		elsewhere := w.mk("projects", row{"name": "Elsewhere"})
		w.exec(`UPDATE datasources SET project_id = $1 WHERE id IN ($2, $3)`, elsewhere, ds, rejects)
		w.exec(`UPDATE connections SET project_id = $1 WHERE id = $2`, elsewhere, conn)
		rec, got = w.doing(w.admin, http.MethodDelete, fmt.Sprintf("/projects/%d", w.folder), nil)
		w.refused(rec, got, http.StatusConflict, "The folder contains consumers of a stream")
	})
}

func TestWhatAPersonMayNotReadIsNotNamed(t *testing.T) {
	w := newTrashWorld(t)
	// the connection in a folder where the editor may connect but not read
	other := w.mk("projects", row{"name": "Brokers"})
	w.mk("permissions", row{"project_id": other, "user_id": w.editor.ID, "capability": "connect"})
	conn := w.kafka("The brokers", other)
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, map[string]any{"columns": []map[string]string{{"name": "id", "type": "integer", "path": " id "}}}))
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	out := streamOut(t, rec.Body.Bytes())
	if c := out["connection"].(map[string]any); c["name"] != nil {
		t.Fatalf("the connection named to who may not read it: %v", c)
	}
	if cols := out["columns"].([]any); cols[0].(map[string]any)["path"] != "id" {
		t.Fatalf("the path kept untrimmed: %v", cols)
	}
	if rec := w.call(w.admin, http.MethodGet, fmt.Sprintf("/stream-consumers/%d", int64(out["id"].(float64))), nil); !strings.Contains(rec.Body.String(), `"name":"The brokers"`) {
		t.Fatalf("%s", rec.Body)
	}
	// a consumer in a folder the person cannot see is counted, not named
	hidden := w.mk("projects", row{"name": "Hidden"})
	w.mk("stream_consumers", row{"name": "Secret", "project_id": hidden, "creator_id": w.admin.ID, "connection_id": conn, "columns": "[]", "settings": "{}"})
	w.mk("permissions", row{"project_id": other, "user_id": w.editor.ID, "capability": "manage"})
	rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil)
	w.refused(rec, got, http.StatusConflict, "Consumers of a stream read through the connection ('Orders' and 1 you cannot see)")
}

// docs/specs/stream-rejects.md: a consumer made before the messages set aside gets their
// datasource at its next start, named as it would have been, or with a number when taken.
func TestAConsumerMadeBeforeGetsItsRejectedMessagesAtItsStart(t *testing.T) {
	w := newTrashWorld(t)
	conn := w.kafka("Kafka", w.folder)
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
	out := streamOut(t, rec.Body.Bytes())
	id := int64(out["id"].(float64))
	rejects := int64(out["rejects_datasource"].(map[string]any)["id"].(float64))
	// as before the migration: no datasource of its own, and its name taken by another one
	w.exec(`UPDATE stream_consumers SET rejects_datasource_id = NULL WHERE id = $1`, id)
	rec = w.call(w.editor, http.MethodGet, fmt.Sprintf("/stream-consumers/%d", id), nil)
	if !strings.Contains(rec.Body.String(), `"rejects_datasource":null`) {
		t.Fatalf("%s", rec.Body)
	}
	rec, got := w.doing(w.editor, http.MethodPost, fmt.Sprintf("/stream-consumers/%d/start", id), nil)
	w.leaves(rec, got, http.StatusOK, left{changed: map[string]int{"stream_consumers.state": 1, "stream_consumers.updated_at": 1,
		"stream_consumers.rejects_datasource_id": 1}, added: map[string]int{"audit_logs": 1, "stream_events": 1, "datasources": 1}})
	made := streamOut(t, rec.Body.Bytes())["rejects_datasource"].(map[string]any)
	if int64(made["id"].(float64)) == rejects || made["name"] != "Orders – rejected (2)" {
		t.Fatalf("%v", made)
	}
}
