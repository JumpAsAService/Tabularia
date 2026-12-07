package api

import (
	"sort"
	"testing"
)

// Every key to users is handled when a user is deleted: emptied (userEmptied), or its rows
// deleted with the user (removeUser's deletions), or the database does it (ON DELETE). A column
// added by a migration and forgotten here made the deletion of such a user fail.
func TestEveryKeyToUsersIsHandledWhenAUserIsDeleted(t *testing.T) {
	w := newTrashWorld(t)
	rows, err := w.db.Query(w.ctx, `SELECT c.conrelid::regclass::text, a.attname FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY(c.conkey)
		WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass AND c.confdeltype NOT IN ('c', 'n', 'd')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	handled := map[string]bool{}
	for _, ref := range userEmptied {
		handled[ref] = true
	}
	// removeUser's deletions, by the column they delete on
	for _, ref := range []string{"ai_chats.user_id", "agent_drafts.user_id", "agent_plans.user_id", "permissions.user_id",
		"container_registry_access.user_id", "user_groups.user_id", "user_sessions.user_id", "api_tokens.user_id",
		"uploads.owner_id", "notebook_sessions.user_id", "notebook_visitors.user_id", "notebook_tickets.user_id",
		"report_views.user_id", "dashboard_views.user_id", "audit_logs.actor_id"} {
		handled[ref] = true
	}
	var missing []string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		if !handled[table+"."+column] {
			missing = append(missing, table+"."+column)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("keys to users not handled by removeUser: %v", missing)
	}
}
