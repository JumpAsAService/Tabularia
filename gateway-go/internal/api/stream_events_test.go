package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

// The events of the consumers of a stream (docs/specs/stream-consumers.md, «Piece 6»): a pod
// failing for hours is one failure, not one a report; its recovery is written when it is at work
// again; the cluster's failures are told apart from the pod's; the Runs page reads only the
// events of the consumers one sees; the lineage draws a consumer between its connection and its
// datasource; the old events go.

func (w *trashWorld) streamConsumer(t *testing.T) (id, conn, ds int64) {
	t.Helper()
	conn = w.kafka("Kafka", w.folder)
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
	out := streamOut(t, rec.Body.Bytes())
	return int64(out["id"].(float64)), conn, int64(out["datasource"].(map[string]any)["id"].(float64))
}

func (w *trashWorld) streamEvents(id int64) []string {
	w.t.Helper()
	rows, err := w.db.Query(w.ctx, `SELECT kind || ':' || source || ':' || detail FROM stream_events WHERE consumer_id = $1 ORDER BY id`, id)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestAPodsFailuresAndRecoveriesAreEventsNotItsReports(t *testing.T) {
	w := newTrashWorld(t)
	id, _, _ := w.streamConsumer(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	report := func(r streams.Report) {
		t.Helper()
		at = at.Add(30 * time.Second)
		if _, err := streams.SaveReport(w.ctx, w.db, id, r, at); err != nil {
			t.Fatal(err)
		}
	}
	// a consumer that is not on does not fail: a draft's or a stopped one's report is said on its page
	report(streams.Report{Doing: "waiting", Error: "the broker does not answer"})
	w.exec(`UPDATE stream_consumers SET state = 'active' WHERE id = $1`, id)
	report(streams.Report{Doing: "starting"})
	report(streams.Report{Doing: "reading"})
	// the last report of a pod being stopped is no failure
	report(streams.Report{Doing: "stopped", Stopped: &streams.ReportStopped{Partition: 0, Offset: 12}})
	report(streams.Report{Doing: "waiting", Error: "the broker does not answer"})
	report(streams.Report{Doing: "waiting", Error: "the broker does not answer, still"}) // the same failure
	report(streams.Report{Doing: "starting"})                                            // not at work yet
	report(streams.Report{Doing: "reading"})
	report(streams.Report{Doing: "reading"})
	report(streams.Report{Doing: "stopped", Stopped: &streams.ReportStopped{Partition: 2, Offset: 881, Reason: "a message that is not JSON"}})
	w.exec(`UPDATE stream_consumers SET state = 'paused' WHERE id = $1`, id)
	report(streams.Report{Doing: "stopped", Error: "the broker does not answer"}) // stopped by a person meanwhile
	want := []string{"failure:pod:the broker does not answer", "recovery:pod:", "failure:pod:a message that is not JSON"}
	if got := w.streamEvents(id); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("events %q, want %q", got, want)
	}
	// a stop closes a failure, and a start begins afresh: the same failure after a restart is
	// written again, and a pod well after a restart is no recovery
	w.exec(`UPDATE stream_consumers SET state = 'active' WHERE id = $1`, id)
	w.exec(`INSERT INTO stream_events (consumer_id, kind, at) VALUES ($1, 'stop', now()), ($1, 'start', now())`, id)
	report(streams.Report{Doing: "reading"})
	report(streams.Report{Doing: "waiting", Error: "the broker does not answer"})
	got := w.streamEvents(id)
	if len(got) != 6 || got[5] != "failure:pod:the broker does not answer" {
		t.Fatalf("after a restart: %q", got)
	}
	w.exec(`DELETE FROM stream_events WHERE consumer_id = $1 AND kind IN ('start', 'stop')`, id)
	w.exec(`DELETE FROM stream_events WHERE consumer_id = $1 AND id = (SELECT max(id) FROM stream_events WHERE consumer_id = $1)`, id)
	// the cluster's health is its own: the pod failing does not hide a pod that cannot start
	for _, c := range []struct {
		failing string
		ready   bool
	}{{"", false}, {"tabularia-stream-1: ImagePullBackOff", false}, {"tabularia-stream-1: ImagePullBackOff", false}, {"", false}, {"", true}} {
		if err := streams.NoteHealth(w.ctx, w.db, id, streams.SourceCluster, c.failing, c.ready, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	got = w.streamEvents(id)
	if strings.Join(got[3:], "|") != "failure:cluster:tabularia-stream-1: ImagePullBackOff|recovery:cluster:" {
		t.Fatalf("the cluster's events: %q", got)
	}
}

func TestTheRunsPageReadsTheEventsOfTheConsumersOneSees(t *testing.T) {
	w := newTrashWorld(t)
	id, _, _ := w.streamConsumer(t)
	outsider := w.user("outsider", false)
	_ = w.call(outsider, http.MethodGet, "/projects", nil)
	w.exec(`INSERT INTO stream_events (consumer_id, kind, source, actor_id, detail, at) VALUES
		($1, 'start', '', $2, '', now() - interval '3 minutes'),
		($1, 'failure', 'pod', NULL, 'the broker does not answer', now() - interval '2 minutes'),
		($1, 'recovery', 'pod', NULL, '', now() - interval '1 minute')`, id, w.editor.ID)
	page := func(u any, query string) StreamEventsPage {
		t.Helper()
		rec := w.call(w.editor, http.MethodGet, "/stream-events"+query, nil)
		if u != nil {
			rec = w.call(outsider, http.MethodGet, "/stream-events"+query, nil)
		}
		var p StreamEventsPage
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &p) != nil {
			t.Fatalf("%s: %d %s", query, rec.Code, rec.Body)
		}
		return p
	}
	all := page(nil, "")
	if all.Total != 3 || all.Items[0].Kind != "recovery" || all.Items[2].Kind != "start" || all.Items[2].Actor == nil ||
		all.Items[0].Consumer.ID != id || all.Items[0].Consumer.Name != "Orders" {
		t.Fatalf("%+v", all)
	}
	if p := page(nil, "?kind=failure"); p.Total != 1 || p.Items[0].Detail != "the broker does not answer" || p.Items[0].Source != "pod" {
		t.Fatalf("failures: %+v", p)
	}
	if p := page(nil, "?q=BROKER"); p.Total != 1 {
		t.Fatalf("searched: %+v", p)
	}
	if p := page(nil, "?q=100%25"); p.Total != 0 {
		t.Fatalf("a %% is a character: %+v", p)
	}
	if p := page(nil, "?limit=1&offset=1"); p.Total != 3 || len(p.Items) != 1 || p.Items[0].Kind != "failure" {
		t.Fatalf("a page: %+v", p)
	}
	if rec := w.call(w.editor, http.MethodGet, "/stream-events?kind=batch", nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a kind that is not one: %d", rec.Code)
	}
	if p := page(outsider, ""); p.Total != 0 || len(p.Items) != 0 {
		t.Fatalf("the outsider: %+v", p)
	}
	one := fmt.Sprintf("/stream-consumers/%d/events", id)
	if rec := w.call(outsider, http.MethodGet, one, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("the outsider, one consumer: %d", rec.Code)
	}
	rec := w.call(w.editor, http.MethodGet, one+"?limit=2", nil)
	var list []StreamEventOut
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list) != 2 || list[0].Kind != "recovery" {
		t.Fatalf("one consumer: %d %s", rec.Code, rec.Body)
	}
	// the person who started it deleted: the event stays, nameless
	w.exec(`UPDATE stream_events SET actor_id = NULL WHERE consumer_id = $1`, id)
	if p := page(nil, "?kind=start"); p.Items[0].Actor != nil {
		t.Fatalf("%+v", p)
	}
}

func TestTheOldEventsGo(t *testing.T) {
	w := newTrashWorld(t)
	id, _, _ := w.streamConsumer(t)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	w.exec(`INSERT INTO stream_events (consumer_id, kind, source, detail, at) VALUES ($1, 'failure', 'pod', 'old', $2), ($1, 'recovery', 'pod', '', $3)`,
		id, now.AddDate(0, 0, -streams.EventDays-1), now.AddDate(0, 0, -streams.EventDays+1))
	n, err := streams.PruneEvents(w.ctx, w.db, now)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	if got := w.streamEvents(id); len(got) != 1 || got[0] != "recovery:pod:" {
		t.Fatalf("%q", got)
	}
}

func TestTheLineageDrawsAConsumerBetweenItsConnectionAndItsDatasource(t *testing.T) {
	w := newTrashWorld(t)
	id, conn, ds := w.streamConsumer(t)
	rec := w.call(w.editor, http.MethodGet, "/lineage", nil)
	var g struct {
		Nodes []map[string]any `json:"nodes"`
		Edges []map[string]any `json:"edges"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &g) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	sid := fmt.Sprintf("stream:%d", id)
	var node map[string]any
	for _, n := range g.Nodes {
		if n["id"] == sid {
			node = n
		}
	}
	if node == nil || node["type"] != "stream_consumer" || node["label"] != "Orders" ||
		node["meta"].(map[string]any)["topic"] != "orders" || node["meta"].(map[string]any)["state"] != "draft" {
		t.Fatalf("the consumer's node: %v", node)
	}
	has := func(source, target, kind string) bool {
		for _, e := range g.Edges {
			if e["source"] == source && e["target"] == target && e["kind"] == kind {
				return true
			}
		}
		return false
	}
	if !has(fmt.Sprintf("conn:%d", conn), sid, "read") || !has(sid, fmt.Sprintf("ds:%d", ds), "ingest") {
		t.Fatalf("the edges: %v", g.Edges)
	}
}
