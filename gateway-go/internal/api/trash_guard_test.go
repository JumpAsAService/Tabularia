package api

import (
	"fmt"
	"net/http"
	"testing"
)

// What every deletion leaves in the catalog today (docs/specs/trash-guard.md), a kind at a
// time: the rows it removes, the links it cuts, what it adds, and that nothing else moved in
// any table. Each object has a twin beside it with the same rows, which must stay whole. These
// tests were written before the trash touched a handler, and hold with it.

func TestDeletingASavedViewLeavesOnlyItsRowGone(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		ds := w.mk("datasources", row{"name": "sales", "project_id": w.folder})
		view := w.mk("saved_views", row{"name": "by region", "project_id": w.folder, "datasource_id": ds, "owner_id": w.editor.ID})
		w.mk("saved_views", row{"name": "by month", "project_id": w.folder, "datasource_id": ds})
		w.mk("user_favourites", row{"user_id": w.editor.ID, "kind": "view", "object_id": view})

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/saved-views/%d", view), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"saved_views": 1},
			added:   map[string]int{"audit_logs": 1},
		})
		if n := w.count(`SELECT count(*) FROM audit_logs WHERE action = 'saved_view.delete' AND target_id = $1 AND target_label = 'by region'`, view); n != 1 {
			w.t.Fatalf("the audit of the deletion: %d", n)
		}
		w.restored("saved_view", view, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestDeletingAConnectionLeavesOnlyItsRowGone(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		conn := w.mk("connections", row{"name": "warehouse", "project_id": w.folder, "db_type": "postgresql"})
		w.mk("connections", row{"name": "other", "project_id": w.folder, "db_type": "postgresql"})

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"connections": 1},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("connection", conn, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestAConnectionInUseIsNotDeleted(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		conn := w.mk("connections", row{"name": "warehouse", "project_id": w.folder, "db_type": "postgresql"})
		ds := w.mk("datasources", row{"name": "orders", "project_id": w.folder, "connection_id": conn})
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil)
		w.refused(rec, got, http.StatusConflict, "The connection is used by one or more datasources")

		if _, err := w.db.Exec(w.ctx, `DELETE FROM datasources WHERE id = $1`, ds); err != nil {
			w.t.Fatal(err)
		}
		w.mk("flows", row{"name": "nightly", "project_id": w.folder, "definition": "{}", "notify_connection_id": conn})
		rec, got = w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil)
		w.refused(rec, got, http.StatusConflict, "The connection sends the failure notices of flows ('nightly')")

		// and a data contract's notices (held since the trash: before, the connection went and
		// the notices stopped with no word said)
		w.exec(`DELETE FROM flows WHERE notify_connection_id = $1`, conn)
		orders := w.mk("datasources", row{"name": "orders", "project_id": w.folder})
		w.mk("data_contracts", row{"datasource_id": orders, "notify_connection_id": conn})
		rec, got = w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/connections/%d", conn), nil)
		w.refused(rec, got, http.StatusConflict, "The connection sends the notices of the data contracts of datasources ('orders'): change them first")
	})
}

// trashReads is a report's or dashboard's content with one dataset that reads an object.
func trashReads(kind, key string, id int64) string {
	return fmt.Sprintf(`{"v": 1, "datasets": [{"name": "d", "source": {"kind": %q, %q: %d}}]}`, kind, key, id)
}

// trashFlow is a flow with everything a flow's deletion touches: versions, runs (one started
// by another, one that started a run of something else), dbt texts, a chat, a datasource it
// published, a favourite, somebody in its editor.
func (w *trashWorld) trashFlow(name string) (flow, published int64) {
	flow = w.mk("flows", row{"name": name, "project_id": w.folder, "owner_id": w.editor.ID, "definition": `{"nodes": []}`,
		"run_schedule": "0 5 * * *", "run_scheduled_by": w.editor.ID, "next_run_at": "2030-01-01T05:00:00"})
	for v := 1; v <= 3; v++ {
		w.mk("flow_versions", row{"flow_id": flow, "version": v, "created_by": w.editor.ID})
	}
	published = w.mk("datasources", row{"name": name + " out", "project_id": w.folder, "flow_id": flow})
	first := w.mk("runs", row{"flow_id": flow, "status": "SUCCESS", "launched_by": w.editor.ID})
	w.mk("runs", row{"flow_id": flow, "status": "FAILURE", "parent_run_id": first, "error_detail": "Trace\n  \"line\"\t\\"})
	w.mk("runs", row{"datasource_id": published, "status": "SUCCESS", "parent_run_id": first})
	w.mk("dbt_ai_texts", row{"flow_id": flow})
	chat := w.mk("ai_chats", row{"kind": "flow", "flow_id": flow, "user_id": w.editor.ID})
	for i := 1; i <= 4; i++ {
		w.mk("ai_chat_turns", row{"chat_id": chat, "seq": i})
	}
	w.mk("user_favourites", row{"user_id": w.editor.ID, "kind": "flow", "object_id": flow})
	w.mk("flow_presence", row{"flow_id": flow, "user_id": w.editor.ID, "instance": name})
	return flow, published
}

func TestDeletingAFlowTakesItsHistoryAndCutsWhatPointedAtIt(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		flow, _ := w.trashFlow("nightly")
		w.trashFlow("weekly")

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/flows/%d", flow), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"flows": 1, "flow_versions": 3, "runs": 2, "dbt_ai_texts": 1, "ai_chats": 1, "ai_chat_turns": 4},
			cut:     map[string]int{"datasources.flow_id": 1, "runs.parent_run_id": 1},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("flow", flow, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestDeletingAFlowGroupTakesItsRuns(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		group := func(name string) int64 {
			g := w.mk("flow_groups", row{"name": name, "project_id": w.folder, "definition": `{"rows": []}`, "run_schedule": "0 6 * * *",
				"run_scheduled_by": w.editor.ID, "next_run_at": "2030-01-01T06:00:00"})
			flow := w.mk("flows", row{"name": name + " flow", "project_id": w.folder, "definition": "{}"})
			for i := 0; i < 2; i++ {
				run := w.mk("runs", row{"flow_group_id": g, "status": "SUCCESS", "group_cells": "[]"})
				w.mk("runs", row{"flow_id": flow, "status": "SUCCESS", "parent_run_id": run})
			}
			return g
		}
		g := group("morning")
		group("evening")

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/flow-groups/%d", g), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"flow_groups": 1, "runs": 2},
			cut:     map[string]int{"runs.parent_run_id": 2},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("flow_group", g, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestAFlowGroupThatRunsIsNotDeleted(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		g := w.mk("flow_groups", row{"name": "morning", "project_id": w.folder, "definition": `{"rows": []}`})
		w.mk("runs", row{"flow_group_id": g, "status": "RUNNING"})
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/flow-groups/%d", g), nil)
		w.refused(rec, got, http.StatusConflict, "The flow group is queued or running")
	})
}

// trashDatasource is a datasource with a contract and its history, runs, and a notebook that
// read it.
func (w *trashWorld) trashDatasource(name, key string) int64 {
	ds := w.mk("datasources", row{"name": name, "project_id": w.folder, "owner_id": w.editor.ID, "bucket": "data-prep", "key": key,
		"kind": "database", "columns": "[]", "refresh_schedule": "0 4 * * *", "refresh_scheduled_by": w.editor.ID,
		"next_refresh_at": "2030-01-01T04:00:00"})
	w.mk("data_contracts", row{"datasource_id": ds})
	for v := 1; v <= 2; v++ {
		w.mk("data_contract_versions", row{"datasource_id": ds, "version": v})
	}
	for i := 0; i < 3; i++ {
		w.mk("data_contract_results", row{"datasource_id": ds})
	}
	for i := 0; i < 2; i++ {
		w.mk("runs", row{"datasource_id": ds, "status": "SUCCESS", "output_key": key})
	}
	env := w.mk("script_environments", row{"name": name + " env"})
	nb := w.mk("notebooks", row{"name": name + " notebook", "project_id": w.folder, "environment_id": env})
	w.mk("notebook_reads", row{"notebook_id": nb, "datasource_id": ds, "mode": "edit"})
	w.mk("user_favourites", row{"user_id": w.editor.ID, "kind": "datasource", "object_id": ds})
	return ds
}

func TestDeletingADatasourceTakesItsContractAndQueuesItsFile(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		ds := w.trashDatasource("orders", "datasets/1/20261201T020000Z-0000000a.parquet")
		w.trashDatasource("customers", "datasets/2/20261201T020000Z-0000000b.parquet")

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/datasources/%d", ds), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"datasources": 1, "data_contracts": 1, "data_contract_versions": 2, "data_contract_results": 3,
				"notebook_reads": 1},
			cut:   map[string]int{"runs.datasource_id": 2},
			added: map[string]int{"audit_logs": 1, "pending_blob_deletions": 1},
		})
		// the file: its bucket and key, whole and not in parts, due after the grace of a version
		// (ten minutes here) and, in the trash, after the item's seven days too
		due := `delete_after BETWEEN (now() AT TIME ZONE 'utc') + interval '5 minutes' AND (now() AT TIME ZONE 'utc') + interval '15 minutes'`
		if w.on() {
			due = `delete_after BETWEEN (now() AT TIME ZONE 'utc') + interval '7 days 5 minutes' AND (now() AT TIME ZONE 'utc') + interval '7 days 15 minutes'
				AND delete_after > (SELECT purge_at FROM trash_items WHERE kind = 'datasource') + interval '9 minutes'`
		}
		if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE bucket = 'data-prep'
		AND key = 'datasets/1/20261201T020000Z-0000000a.parquet' AND NOT with_parts AND reason = $1 AND `+due,
			fmt.Sprintf("datasource %d deleted", ds)); n != 1 {
			w.t.Fatalf("the file queued for deletion: %d", n)
		}
		// back as it was, and nothing queued to delete its file
		w.restored("datasource", ds, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestDeletingADatasourceInPartsQueuesItsListWithItsParts(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		ds := w.mk("datasources", row{"name": "events", "project_id": w.folder, "bucket": "data-prep",
			"key": "datasets/3/20261201T020000Z-0000000c.parts.json", "kind": "database", "columns": "[]"})
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/datasources/%d", ds), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"datasources": 1},
			added:   map[string]int{"audit_logs": 1, "pending_blob_deletions": 1},
		})
		if n := w.count(`SELECT count(*) FROM pending_blob_deletions WHERE key LIKE '%.parts.json' AND with_parts`); n != 1 {
			w.t.Fatalf("the list queued with its parts: %d", n)
		}
		w.restored("datasource", ds, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestDeletingADatasourceWithNoFileQueuesNothing(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		ds := w.mk("datasources", row{"name": "empty", "project_id": w.folder, "bucket": "data-prep", "key": "", "kind": "database",
			"columns": "[]"})
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/datasources/%d", ds), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"datasources": 1},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("datasource", ds, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestADatasourceThatIsReadIsNotDeleted(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		ds := w.mk("datasources", row{"name": "orders", "project_id": w.folder, "bucket": "data-prep", "key": "k.parquet",
			"kind": "database", "columns": "[]"})
		path := fmt.Sprintf("/datasources/%d", ds)

		view := w.mk("saved_views", row{"name": "by region", "project_id": w.folder, "datasource_id": ds})
		rec, got := w.doing(w.editor, http.MethodDelete, path, nil)
		w.refused(rec, got, http.StatusConflict, "The datasource is used by saved views ('by region'): delete them first")
		if _, err := w.db.Exec(w.ctx, `DELETE FROM saved_views WHERE id = $1`, view); err != nil {
			w.t.Fatal(err)
		}

		report := w.mk("reports", row{"name": "Sales", "project_id": w.folder, "current_version": 1})
		w.mk("report_versions", row{"report_id": report, "version": 1, "content": trashReads("datasource", "datasource_id", ds)})
		rec, got = w.doing(w.editor, http.MethodDelete, path, nil)
		w.refused(rec, got, http.StatusConflict, "The datasource is read by the reports «Sales»")
		if _, err := w.db.Exec(w.ctx, `DELETE FROM report_versions WHERE report_id = $1`, report); err != nil {
			w.t.Fatal(err)
		}

		board := w.mk("dashboards", row{"name": "Board", "project_id": w.folder, "current_version": 1})
		w.mk("dashboard_versions", row{"dashboard_id": board, "version": 1, "content": trashReads("datasource", "datasource_id", ds)})
		rec, got = w.doing(w.editor, http.MethodDelete, path, nil)
		w.refused(rec, got, http.StatusConflict, "The datasource is read by the dashboards «Board»")
		if _, err := w.db.Exec(w.ctx, `DELETE FROM dashboard_versions WHERE dashboard_id = $1`, board); err != nil {
			w.t.Fatal(err)
		}

		api := w.mk("data_apis", row{"name": "Public", "slug": "public", "project_id": w.folder, "creator_id": w.editor.ID})
		w.mk("data_api_resources", row{"data_api_id": api, "datasource_id": ds, "name": "orders"})
		rec, got = w.doing(w.editor, http.MethodDelete, path, nil)
		w.refused(rec, got, http.StatusConflict, "The datasource is published by data APIs ('Public')")
	})
}

func TestASavedViewThatIsReadIsNotDeleted(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		ds := w.mk("datasources", row{"name": "sales", "project_id": w.folder})
		view := w.mk("saved_views", row{"name": "by region", "project_id": w.folder, "datasource_id": ds})
		report := w.mk("reports", row{"name": "Sales", "project_id": w.folder, "current_version": 1})
		w.mk("report_versions", row{"report_id": report, "version": 1, "content": trashReads("view", "view_id", view)})
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/saved-views/%d", view), nil)
		w.refused(rec, got, http.StatusConflict, "The saved view is read by the reports «Sales»")
	})
}

// trashVersioned is a report or a dashboard with versions, openings, a share link with a
// session, and a favourite.
func (w *trashWorld) trashVersioned(table, versions, views, fk, kind, name string) int64 {
	id := w.mk(table, row{"name": name, "project_id": w.folder, "owner_id": w.editor.ID, "current_version": 2})
	for v := 1; v <= 2; v++ {
		w.mk(versions, row{fk: id, "version": v, "content": "{}", "created_by": w.editor.ID})
	}
	w.mk(views, row{fk: id, "user_id": w.editor.ID})
	w.mk(views, row{fk: id, "user_id": w.admin.ID})
	link := w.mk("share_links", row{"kind": kind, "object_id": id, "creator_id": w.editor.ID, "token_hash": kind + " " + name,
		"expires_at": "2030-01-01T00:00:00"})
	w.mk("share_link_sessions", row{"id": kind + " " + name, "link_id": link, "expires_at": "2030-01-01T00:00:00"})
	w.mk("user_favourites", row{"user_id": w.editor.ID, "kind": kind, "object_id": id})
	return id
}

func TestDeletingAReportTakesItsVersionsAndOpenings(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		report := w.trashVersioned("reports", "report_versions", "report_views", "report_id", "report", "Sales")
		w.trashVersioned("reports", "report_versions", "report_views", "report_id", "report", "Costs")
		w.trashVersioned("dashboards", "dashboard_versions", "dashboard_views", "dashboard_id", "dashboard", "Sales")

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/reports/%d", report), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			// its share link leaves with it, in its transaction (docs/specs/trash-versioned.md):
			// before the trash the scheduler removed it at its next round
			removed: map[string]int{"reports": 1, "report_versions": 2, "report_views": 2, "share_links": 1, "share_link_sessions": 1},
			added:   map[string]int{"audit_logs": 1},
		})
		// back with its link; the link's session was of the moment
		w.restored("report", report, left{added: map[string]int{"audit_logs": 2}, removed: map[string]int{"share_link_sessions": 1}})
	})
}

func TestDeletingADashboardTakesItsVersionsAndOpenings(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		board := w.trashVersioned("dashboards", "dashboard_versions", "dashboard_views", "dashboard_id", "dashboard", "Sales")
		w.trashVersioned("dashboards", "dashboard_versions", "dashboard_views", "dashboard_id", "dashboard", "Costs")
		w.trashVersioned("reports", "report_versions", "report_views", "report_id", "report", "Sales")

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/dashboards/%d", board), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"dashboards": 1, "dashboard_versions": 2, "dashboard_views": 2, "share_links": 1, "share_link_sessions": 1},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("dashboard", board, left{added: map[string]int{"audit_logs": 2}, removed: map[string]int{"share_link_sessions": 1}})
	})
}

func TestDeletingASavedScriptTakesItsVersionsAndLeavesItsRuns(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		env := w.mk("script_environments", row{"name": "python"})
		script := func(name string) int64 {
			s := w.mk("saved_scripts", row{"name": name, "project_id": w.folder, "environment_id": env, "owner_id": w.editor.ID,
				"run_schedule": "0 3 * * *", "run_scheduled_by": w.editor.ID, "next_run_at": "2030-01-01T03:00:00"})
			for v := 1; v <= 2; v++ {
				w.mk("saved_script_versions", row{"script_id": s, "version": v, "created_by": w.editor.ID})
			}
			for i := 0; i < 3; i++ {
				w.mk("runs", row{"saved_script_id": s, "status": "SUCCESS"})
			}
			return s
		}
		s := script("clean")
		script("load")

		rec, got := w.doing(w.admin, http.MethodDelete, fmt.Sprintf("/scripts/%d", s), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"saved_scripts": 1, "saved_script_versions": 2},
			cut:     map[string]int{"runs.saved_script_id": 3},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("saved_script", s, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestASavedScriptThatRunsIsNotDeleted(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		env := w.mk("script_environments", row{"name": "python"})
		s := w.mk("saved_scripts", row{"name": "clean", "project_id": w.folder, "environment_id": env})
		w.mk("runs", row{"saved_script_id": s, "status": "RUNNING"})
		rec, got := w.doing(w.admin, http.MethodDelete, fmt.Sprintf("/scripts/%d", s), nil)
		w.refused(rec, got, http.StatusConflict, "The script is queued or running")
	})
}

func TestDeletingAnSQLScriptTakesItsVersionsAndLeavesItsRunsAndItsDatasource(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		script := func(name string) int64 {
			s := w.mk("sql_scripts", row{"name": name, "project_id": w.folder, "owner_id": w.editor.ID, "run_schedule": "0 2 * * *",
				"run_scheduled_by": w.editor.ID, "next_run_at": "2030-01-01T02:00:00"})
			for v := 1; v <= 2; v++ {
				w.mk("sql_script_versions", row{"script_id": s, "version": v, "created_by": w.editor.ID})
			}
			for i := 0; i < 3; i++ {
				w.mk("runs", row{"sql_script_id": s, "status": "SUCCESS"})
			}
			w.mk("datasources", row{"name": name + " table", "project_id": w.folder, "kind": "sql_script"})
			return s
		}
		s := script("totals")
		script("margins")

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/sql-scripts/%d", s), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"sql_scripts": 1, "sql_script_versions": 2},
			cut:     map[string]int{"runs.sql_script_id": 3},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("sql_script", s, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestDeletingANotebookTakesItsVersionsAndWhatIsOfTheMoment(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		env := w.mk("script_environments", row{"name": "python"})
		ds := w.mk("datasources", row{"name": "sales", "project_id": w.folder})
		notebook := func(name string) int64 {
			n := w.mk("notebooks", row{"name": name, "project_id": w.folder, "environment_id": env, "owner_id": w.editor.ID})
			for v := 1; v <= 2; v++ {
				w.mk("notebook_versions", row{"notebook_id": n, "version": v, "created_by": w.editor.ID})
			}
			w.mk("notebook_sessions", row{"notebook_id": n, "mode": "edit", "status": "failed", "user_id": w.editor.ID, "token_fp": name})
			w.mk("notebook_visitors", row{"notebook_id": n, "user_id": w.editor.ID})
			w.mk("notebook_tickets", row{"notebook_id": n, "user_id": w.editor.ID, "mode": "edit", "token_fp": name})
			w.mk("notebook_reads", row{"notebook_id": n, "datasource_id": ds, "mode": "edit"})
			return n
		}
		n := notebook("explore")
		notebook("monthly")

		rec, got := w.doing(w.admin, http.MethodDelete, fmt.Sprintf("/notebooks/%d", n), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"notebooks": 1, "notebook_versions": 2, "notebook_sessions": 1, "notebook_visitors": 1,
				"notebook_tickets": 1, "notebook_reads": 1},
			added: map[string]int{"audit_logs": 1},
		})
		// back with its versions and what it read; its session, visitor and ticket were of the moment
		w.restored("notebook", n, left{added: map[string]int{"audit_logs": 2},
			removed: map[string]int{"notebook_sessions": 1, "notebook_visitors": 1, "notebook_tickets": 1}})
	})
}

// trashDataAPI is a data API with everything under it.
func (w *trashWorld) trashDataAPI(name string, ds int64) int64 {
	api := w.mk("data_apis", row{"name": name, "slug": name, "project_id": w.folder, "creator_id": w.editor.ID, "state": "active"})
	for v := 1; v <= 2; v++ {
		w.mk("data_api_versions", row{"data_api_id": api, "version": v, "created_by": w.editor.ID})
	}
	w.mk("data_api_resources", row{"data_api_id": api, "datasource_id": ds, "name": "orders"})
	key := w.mk("data_api_keys", row{"data_api_id": api, "name": "partner", "hash": name + " hash", "created_by": w.editor.ID})
	w.mk("data_api_usage", row{"data_api_id": api, "key_id": key})
	w.mk("data_api_status", row{"data_api_id": api})
	w.mk("data_api_pods", row{"data_api_id": api, "pod": name + "-0"})
	return api
}

func TestDeletingADataAPITakesEverythingUnderIt(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		ds := w.mk("datasources", row{"name": "orders", "project_id": w.folder})
		api := w.trashDataAPI("public", ds)
		w.trashDataAPI("partners", ds)
		want := left{
			removed: map[string]int{"data_apis": 1, "data_api_versions": 2, "data_api_resources": 1, "data_api_keys": 1, "data_api_usage": 1,
				"data_api_status": 1, "data_api_pods": 1},
			added: map[string]int{"audit_logs": 1},
		}
		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/data-apis/%d", api), nil)
		w.leaves(rec, got, http.StatusNoContent, want)
		// back with its keys and its usage; what the orchestrator saw of its pods was of the moment
		back := left{added: map[string]int{"audit_logs": 2}, removed: map[string]int{"data_api_status": 1, "data_api_pods": 1}}
		w.restored("data_api", api, back)

		// and from Administration
		if w.on() {
			// (the first is back: this one is the same, deleted again, with nothing of the moment left)
			want = left{removed: map[string]int{"data_apis": 1, "data_api_versions": 2, "data_api_resources": 1, "data_api_keys": 1,
				"data_api_usage": 1}, added: map[string]int{"audit_logs": 1}}
			back = left{added: map[string]int{"audit_logs": 2}}
		} else {
			api = w.trashDataAPI("public", ds)
		}
		rec, got = w.doing(w.admin, http.MethodDelete, fmt.Sprintf("/admin/data-apis/%d", api), nil)
		w.leaves(rec, got, http.StatusNoContent, want)
		w.restored("data_api", api, back)
	})
}

func TestDeletingABayesianModelTakesItsVersionsAndLeavesItsBinaries(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		model := func(name string) int64 {
			m := w.mk("bayes_models", row{"name": name, "project_id": w.folder, "owner_id": w.editor.ID})
			for v := 1; v <= 2; v++ {
				w.mk("bayes_model_versions", row{"model_id": m, "version": v, "created_by": w.editor.ID})
			}
			w.mk("bayes_binaries", row{"model_id": m, "version": 1, "cache_key": name, "state": "ready"})
			return m
		}
		m := model("churn")
		model("demand")

		rec, got := w.doing(w.admin, http.MethodDelete, fmt.Sprintf("/bayes-models/%d", m), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"bayes_models": 1, "bayes_model_versions": 2},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("bayes_model", m, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestDeletingAFolderTakesItsPermissionsAndCutsTheRunsThatPublishedThere(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		folder := func(name string) int64 {
			f := w.mk("projects", row{"name": name, "parent_id": w.folder, "description": "kept"})
			w.mk("permissions", row{"project_id": f, "user_id": w.editor.ID, "capability": "manage"})
			w.mk("permissions", row{"project_id": f, "user_id": w.admin.ID, "capability": "view"})
			for i := 0; i < 2; i++ {
				w.mk("runs", row{"publish_project_id": f, "status": "SUCCESS"})
			}
			return f
		}
		f := folder("Sales")
		folder("Costs")

		rec, got := w.doing(w.editor, http.MethodDelete, fmt.Sprintf("/projects/%d", f), nil)
		w.leaves(rec, got, http.StatusNoContent, left{
			removed: map[string]int{"projects": 1, "permissions": 2},
			cut:     map[string]int{"runs.publish_project_id": 2},
			added:   map[string]int{"audit_logs": 1},
		})
		w.restored("folder", f, left{added: map[string]int{"audit_logs": 2}})
	})
}

func TestAFolderThatIsNotEmptyIsNotDeleted(t *testing.T) {
	trashOnAndOff(t, func(w *trashWorld) {
		f := w.mk("projects", row{"name": "Sales", "parent_id": w.folder})
		path := fmt.Sprintf("/projects/%d", f)

		sub := w.mk("projects", row{"name": "2026", "parent_id": f})
		rec, got := w.doing(w.admin, http.MethodDelete, path, nil)
		w.refused(rec, got, http.StatusConflict, "The folder contains subfolders: empty it first")
		if _, err := w.db.Exec(w.ctx, `DELETE FROM projects WHERE id = $1`, sub); err != nil {
			w.t.Fatal(err)
		}

		// every kind of object keeps its folder
		for _, c := range folderContents {
			cols := row{"name": "one", "project_id": f}
			switch c.table {
			case "saved_views":
				cols["datasource_id"] = w.mk("datasources", row{"name": "of the view", "project_id": w.folder})
			case "saved_scripts", "notebooks":
				cols["environment_id"] = w.mk("script_environments", row{"name": "for " + c.table})
			case "data_apis":
				cols["slug"], cols["creator_id"] = "one", w.editor.ID
			case "stream_consumers":
				cols["creator_id"], cols["connection_id"] = w.editor.ID, w.kafka("for the consumer", w.folder)
			}
			id := w.mk(c.table, cols)
			rec, got := w.doing(w.admin, http.MethodDelete, path, nil)
			w.refused(rec, got, http.StatusConflict, c.detail)
			if _, err := w.db.Exec(w.ctx, `DELETE FROM `+c.table+` WHERE id = $1`, id); err != nil {
				w.t.Fatal(err)
			}
		}

		w.mk("webhooks", row{"name": "to the chat", "project_id": f})
		rec, got = w.doing(w.admin, http.MethodDelete, path, nil)
		w.refused(rec, got, http.StatusConflict, "The webhook «to the chat» is limited to this folder")
	})
}
