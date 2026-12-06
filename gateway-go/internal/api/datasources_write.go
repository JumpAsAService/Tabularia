package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/audit"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/openlineage"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd/gatewaymodels"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

const (
	maxColumnDescription     = 2000 // MAX_COLUMN_DESCRIPTION
	maxDatasourceDescription = 4000 // MAX_DATASOURCE_DESCRIPTION
	maxSortKey               = 255  // MAX_SORT_KEY
)

func init() {
	register("datasources_write", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodPatch, Pattern: "/datasources/{ds_id}", Handler: withBody(server.Authed(d.Auth, "/datasources/{ds_id}", updateDatasource(d)))},
			{Method: http.MethodDelete, Pattern: "/datasources/{ds_id}", Handler: server.Authed(d.Auth, "/datasources/{ds_id}", deleteDatasource(d))},
		}
	})
}

func unprocessable(detail string) *auth.Refusal {
	return &auth.Refusal{Status: http.StatusUnprocessableEntity, Detail: detail}
}

// cleanColumnDescriptions is clean_column_descriptions: trimmed, empty ones dropped.
func cleanColumnDescriptions(value *pyd.Object) (pyjson.Object, *auth.Refusal) {
	out := pyjson.Object{}
	for _, k := range value.Keys() {
		v, _ := value.Get(k)
		col := pyd.Strip(k)
		text := ""
		if pyd.Truthy(v) {
			text = pyd.Strip(pyd.PyStr(v))
		}
		if col == "" || text == "" {
			continue
		}
		if pyd.Len(text) > maxColumnDescription {
			return nil, unprocessable(fmt.Sprintf("The description of field '%s' is longer than %d characters", col, maxColumnDescription))
		}
		out = out.Set(col, text)
	}
	return out, nil
}

// noSortKeys is _checked_sort_keys's refusal per kind of source.
var noSortKeys = map[string]string{
	"sharepoint": "SharePoint imports keep the rows in file order: no sort keys",
	"sftp":       "SFTP imports keep the rows in file order: no sort keys",
	"api":        "API imports keep the rows in the order of the responses: no sort keys",
	"s3":         "S3 imports keep the rows in file order: no sort keys",
	"gsheets":    "Google Sheets imports keep the rows in the sheet's order: no sort keys",
}

// cursorTypes are the types (the engine's names, by their beginning) a cursor column may have:
// a whole number, a decimal, a date or a timestamp; a floating-point column is taken by the
// engine only while it holds whole numbers. Never text: a database orders it by its collation.
var cursorTypes = []string{"Int", "UInt", "Float", "Decimal", "Date"}

// maxKeyColumns is the most columns a key has (docs/specs/delete-insert.md).
const maxKeyColumns = 20

// checkedRefreshMode is how a datasource's next refreshes read its source, checked: "snapshot"
// (no cursor, no key), "append" with a cursor that is one of the datasource's columns and of a
// type that may be one, or "delete_insert" with such a cursor and a key of 1 to 20 of its
// columns, none floating-point, a list, a struct or a map. Only a datasource read from a table
// or a query of a database. The key is returned as the JSON text the row keeps.
func checkedRefreshMode(ds *datasourceRow, mode, cursor string, keys []string) (string, *string, string, *auth.Refusal) {
	if !runlaunch.Incremental(mode) {
		return "snapshot", nil, "[]", nil
	}
	checked, keysText, ref := checkedKeyColumns(ds, mode, keys)
	if ref != nil {
		return "", nil, "", ref
	}
	m, c, ref := checkedCursor(ds, checked, cursor)
	return m, c, keysText, ref
}

// checkedKeyColumns is the key of a delete_insert, checked against the datasource's columns;
// none for the append. The mode is returned as it is.
func checkedKeyColumns(ds *datasourceRow, mode string, keys []string) (string, string, *auth.Refusal) {
	if mode != "delete_insert" {
		return mode, "[]", nil
	}
	picked := []string{}
	for _, k := range keys {
		if k = pyd.Strip(k); k != "" {
			if slices.Contains(picked, k) {
				return "", "", unprocessable("The key names " + k + " more than once")
			}
			picked = append(picked, k)
		}
	}
	if len(picked) == 0 {
		return "", "", unprocessable("A refresh by delete and insert needs the key's columns: the rows past the cursor replace the rows held with the same key")
	}
	if len(picked) > maxKeyColumns {
		return "", "", unprocessable(fmt.Sprintf("A key has at most %d columns, this one has %d", maxKeyColumns, len(picked)))
	}
	dtypes := map[string]string{}
	cols, _ := loadOr(ds.Columns, "[]", []any{}).([]any)
	for _, c := range cols {
		if o, ok := c.(*pyd.Object); ok {
			name, _ := o.Get("name")
			dtype, _ := o.Get("dtype")
			if n, ok := name.(string); ok {
				dtypes[n], _ = dtype.(string)
			}
		}
	}
	for _, k := range picked {
		dtype, ok := dtypes[k]
		if !ok {
			return "", "", unprocessable("Not a column of this datasource: " + k)
		}
		for _, unfit := range []string{"Float", "List", "Array", "Struct", "Object"} {
			if strings.HasPrefix(dtype, unfit) {
				return "", "", unprocessable(fmt.Sprintf("The column %s (%s) cannot be part of a key: a floating-point number, a list or a struct is never compared exactly", k, dtype))
			}
		}
	}
	text, _ := pyjson.Dumps(anyList(picked), pyjson.Options{EnsureASCII: true})
	return mode, text, nil
}

// checkedCursor is the cursor of an incremental mode, checked.
func checkedCursor(ds *datasourceRow, mode, cursor string) (string, *string, *auth.Refusal) {
	if ds.Kind != "database" || ds.SourceType == nil || (*ds.SourceType != "table" && *ds.SourceType != "sql") {
		return "", nil, unprocessable("Only a datasource read from a table or a query of a database is refreshed incrementally")
	}
	cols, _ := loadOr(ds.Columns, "[]", []any{}).([]any)
	if len(cols) == 0 {
		return "", nil, unprocessable("This datasource has no columns yet: wait for its first import, then choose the cursor among them")
	}
	if cursor == "" {
		return "", nil, unprocessable("An incremental refresh needs a cursor column: one that only grows, as a sequence or a creation time")
	}
	for _, c := range cols {
		o, ok := c.(*pyd.Object)
		if !ok {
			continue
		}
		if name, _ := o.Get("name"); !pyEqual(name, cursor) {
			continue
		}
		dtypeV, _ := o.Get("dtype")
		dtype, _ := dtypeV.(string)
		for _, t := range cursorTypes {
			if strings.HasPrefix(dtype, t) {
				return mode, &cursor, nil
			}
		}
		return "", nil, unprocessable(fmt.Sprintf("The column %s (%s) cannot be the cursor: choose a number, a date or a timestamp", cursor, dtype))
	}
	return "", nil, unprocessable("Not a column of this datasource: " + cursor)
}

// checkedSortKeys is _checked_sort_keys: against the columns of the last import.
func checkedSortKeys(ds *datasourceRow, keys []any) ([]any, *auth.Refusal) {
	if ds.Kind == "flow" {
		return nil, unprocessable("This datasource is published by a flow: set its sort keys on the flow's Output node")
	}
	if ds.SourceType != nil {
		if msg, ok := noSortKeys[*ds.SourceType]; ok {
			return nil, unprocessable(msg)
		}
	}
	cleaned := []any{}
	seen := map[string]bool{}
	for _, k := range keys {
		key := pyd.Strip(k.(string))
		if key == "" || seen[key] {
			continue
		}
		if pyd.Len(key) > maxSortKey {
			return nil, unprocessable(fmt.Sprintf("Sort key longer than %d characters", maxSortKey))
		}
		seen[key] = true
		cleaned = append(cleaned, key)
	}
	var known []any
	if cols, ok := loadOr(ds.Columns, "[]", []any{}).([]any); ok {
		for _, c := range cols {
			if o, ok := c.(*pyd.Object); ok {
				name, _ := o.Get("name")
				known = append(known, name)
			}
		}
	}
	var unknown []string
	for _, k := range cleaned {
		if len(known) == 0 {
			break
		}
		in := false
		for _, n := range known {
			if pyEqual(n, k) {
				in = true
				break
			}
		}
		if !in {
			unknown = append(unknown, k.(string))
		}
	}
	if len(unknown) > 0 {
		return nil, unprocessable("Not columns of this datasource: " + strings.Join(unknown, ", "))
	}
	return cleaned, nil
}

// datasourceOf is _get_ds after the parameters: the 404, then the capability.
func datasourceOf(d *Deps, w http.ResponseWriter, r *http.Request, c *perm.Checker, v any, needed perm.Capability) (*datasourceRow, bool) {
	id, ok := rowID(v)
	var ds datasourceRow
	var err error
	if ok {
		ds, err = scanDatasource(d.DB.QueryRow(r.Context(), `SELECT `+datasourceColumns+` FROM datasources WHERE id = $1`, id))
	}
	if !ok || errors.Is(err, pgx.ErrNoRows) {
		server.Refuse(w, notFound("Datasource not found"))
		return nil, true
	}
	if err != nil {
		fail500(d, w, "datasources", err)
		return nil, true
	}
	if ref, err := c.Ensure(r.Context(), ds.ProjectID, needed); refuse(d, w, ref, err) {
		return nil, true
	}
	return &ds, false
}

// updateDatasource is PATCH /datasources/{ds_id} (update_datasource): rename, describe, move;
// a move drops a refresh schedule someone else set.
func updateDatasource(d *Deps) func(http.ResponseWriter, *http.Request, *auth.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		var ps pyd.Params
		dsV := ps.Path("ds_id", r.PathValue("ds_id"), pyd.Int())
		body := ps.Body(bodyOf(r), gatewaymodels.DatasourceUpdate)
		if resp := ps.Response(); resp != nil {
			resp.Write(w)
			return
		}
		ctx := r.Context()
		c := perm.For(d.DB, &p.User)
		ds, done := datasourceOf(d, w, r, c, dsV, perm.Edit)
		if done {
			return
		}
		var scheduledBy *int64
		if err := d.DB.QueryRow(ctx, `SELECT refresh_scheduled_by FROM datasources WHERE id = $1`, ds.ID).Scan(&scheduledBy); err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		fromFolder, fromName, scheduleBefore := ds.ProjectID, ds.Name, ds.RefreshSchedule
		// the folder path is part of the datasource's name in an external lineage catalog
		var lineageNames openlineage.Names
		if body.Get("name") != nil || body.Get("project_id") != nil {
			var err error
			if lineageNames, err = d.Lineage.CatalogNames(ctx, d.DB, openlineage.Ref{Kind: openlineage.KindDatasource, ID: ds.ID,
				ProjectID: ds.ProjectID, Name: ds.Name}); err != nil {
				fail500(d, w, "datasources", err)
				return
			}
		}
		target, clearSchedule := ds.ProjectID, false
		if pv := body.Get("project_id"); pv != nil {
			dest, ok := rowID(pv)
			if !ok || dest != ds.ProjectID {
				found := false
				var err error
				if ok {
					if found, err = exists(ctx, d.DB, "projects", dest); err != nil {
						fail500(d, w, "datasources", err)
						return
					}
				}
				if !found {
					server.Refuse(w, notFound("Destination folder not found"))
					return
				}
				if ref, err := c.Ensure(ctx, dest, perm.Edit); refuse(d, w, ref, err) {
					return
				}
				target = dest
				if pyd.Truthy(strOrNil(ds.RefreshSchedule)) && (scheduledBy == nil || *scheduledBy != p.User.ID) {
					clearSchedule = true
				}
			}
		}
		name := ds.Name
		if s := pyStr(body.Get("name")); s != nil {
			name = pyd.Strip(*s)
		}
		if name == "" {
			server.Refuse(w, unprocessable("The datasource needs a name"))
			return
		}
		var one int
		switch err := d.DB.QueryRow(ctx, `SELECT 1 FROM datasources WHERE project_id = $1 AND name = $2 AND id <> $3 LIMIT 1`,
			target, name, ds.ID).Scan(&one); {
		case err == nil:
			server.Refuse(w, &auth.Refusal{Status: http.StatusConflict, Detail: fmt.Sprintf("There is already a datasource '%s' in this folder", name)})
			return
		case !errors.Is(err, pgx.ErrNoRows):
			fail500(d, w, "datasources", err)
			return
		}
		description := ds.Description
		if s := pyStr(body.Get("description")); s != nil {
			description = pyd.Strip(*s)
			if pyd.Len(description) > maxDatasourceDescription {
				server.Refuse(w, unprocessable(fmt.Sprintf("The description is longer than %d characters", maxDatasourceDescription)))
				return
			}
		}
		descriptions := ds.ColumnDescriptions
		if cd, ok := body.Get("column_descriptions").(*pyd.Object); ok {
			cleaned, ref := cleanColumnDescriptions(cd)
			if ref != nil {
				server.Refuse(w, ref)
				return
			}
			descriptions, _ = pyjson.Dumps(cleaned, pyjson.Options{})
		}
		sortKeys := ds.SortKeys
		if keys, ok := body.Get("sort_keys").([]any); ok {
			checked, ref := checkedSortKeys(ds, keys)
			if ref != nil {
				server.Refuse(w, ref)
				return
			}
			sortKeys, _ = pyjson.Dumps(checked, pyjson.Options{EnsureASCII: true})
		}
		refreshMode, cursorColumn, keyColumnsText := ds.RefreshMode, ds.CursorColumn, ds.KeyColumns
		modeSet, cursorSet := pyStr(body.Get("refresh_mode")), pyStr(body.Get("cursor_column"))
		keysSet, keysGiven := body.Get("key_columns").([]any)
		if modeSet != nil || cursorSet != nil || keysGiven {
			mode, cursor, keys := ds.RefreshMode, "", keyColumns(ds.KeyColumns)
			if ds.CursorColumn != nil {
				cursor = *ds.CursorColumn
			}
			if modeSet != nil {
				mode = *modeSet
			}
			if cursorSet != nil {
				cursor = pyd.Strip(*cursorSet)
			}
			if keysGiven {
				keys = keys[:0]
				for _, k := range keysSet {
					if s, ok := k.(string); ok {
						keys = append(keys, s)
					}
				}
			}
			var ref *auth.Refusal
			if refreshMode, cursorColumn, keyColumnsText, ref = checkedRefreshMode(ds, mode, cursor, keys); ref != nil {
				server.Refuse(w, ref)
				return
			}
		}
		_, err := d.DB.Exec(ctx, `UPDATE datasources SET name = $1, project_id = $2, description = $3, column_descriptions = $4, sort_keys = $5,
			updated_at = $6, refresh_schedule = CASE WHEN $7 THEN NULL ELSE refresh_schedule END,
			refresh_scheduled_by = CASE WHEN $7 THEN NULL ELSE refresh_scheduled_by END,
			next_refresh_at = CASE WHEN $7 THEN NULL ELSE next_refresh_at END, refresh_mode = $9, cursor_column = $10,
			key_columns = $11 WHERE id = $8`,
			name, target, description, descriptions, sortKeys, time.Now().UTC(), clearSchedule, ds.ID, refreshMode, cursorColumn, keyColumnsText)
		if err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		d.Lineage.Renamed(ctx, d.DB, lineageNames)
		detail := pyjson.Object{}
		if target != fromFolder {
			cleared := pyd.Truthy(strOrNil(scheduleBefore)) && clearSchedule
			detail = append(detail, pyjson.KV{Key: "moved_to", Value: target}, pyjson.KV{Key: "from_project", Value: fromFolder},
				pyjson.KV{Key: "schedule_cleared", Value: cleared})
		}
		if name != fromName {
			detail = append(detail, pyjson.KV{Key: "name", Value: pyjson.Object{{Key: "from", Value: fromName}, {Key: "to", Value: name}}})
		}
		if refreshMode != ds.RefreshMode || !sameText(cursorColumn, ds.CursorColumn) || keyColumnsText != ds.KeyColumns {
			detail = append(detail, pyjson.KV{Key: "refresh_mode", Value: refreshMode}, pyjson.KV{Key: "cursor_column", Value: textOrNil(cursorColumn)})
			if refreshMode == "delete_insert" {
				detail = append(detail, pyjson.KV{Key: "key_columns", Value: anyList(keyColumns(keyColumnsText))})
			}
		}
		if len(detail) > 0 {
			kind := "datasource"
			audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "datasource.update", TargetType: &kind, TargetID: &ds.ID,
				TargetLabel: &name, Detail: detail})
		}
		row, err := scanDatasource(d.DB.QueryRow(ctx, `SELECT `+datasourceColumns+` FROM datasources WHERE id = $1`, ds.ID))
		if err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		out, err := datasourceOut(row, false, nil)
		if err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		server.JSON(w, http.StatusOK, out)
	}
}

// sameText says whether two optional texts are the same.
func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// textOrNil is an optional text as a JSON value.
func textOrNil(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// deleteDatasource is DELETE /datasources/{ds_id}: refused while saved views, reports or
// dashboards read it; the runs keep their history without the reference; the contract goes
// with it, and the blob is deleted after the grace.
func deleteDatasource(d *Deps) func(http.ResponseWriter, *http.Request, *auth.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		var ps pyd.Params
		dsV := ps.Path("ds_id", r.PathValue("ds_id"), pyd.Int())
		if resp := ps.Response(); resp != nil {
			resp.Write(w)
			return
		}
		ctx := r.Context()
		c := perm.For(d.DB, &p.User)
		ds, done := datasourceOf(d, w, r, c, dsV, perm.Edit)
		if done {
			return
		}
		rows, err := d.DB.Query(ctx, `SELECT name FROM saved_views WHERE datasource_id = $1 ORDER BY name LIMIT 6`, ds.ID)
		if err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		var views []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				rows.Close()
				fail500(d, w, "datasources", err)
				return
			}
			views = append(views, n)
		}
		rows.Close()
		if len(views) > 0 {
			shown := views
			if len(shown) > 5 {
				shown = shown[:5]
			}
			quoted := make([]string, len(shown))
			for i, n := range shown {
				quoted[i] = "'" + n + "'"
			}
			names := strings.Join(quoted, ", ")
			if len(views) > 5 {
				names += ", …"
			}
			server.Refuse(w, &auth.Refusal{Status: http.StatusConflict, Detail: fmt.Sprintf("The datasource is used by saved views (%s): delete them first", names)})
			return
		}
		if refuseReadBy(d, w, ctx, c, "datasource", ds.ID, "The datasource") {
			return
		}
		// a resource of a data API keeps it (the foreign key is RESTRICT): named, as the views above
		if refuseDataAPIPublished(ctx, d, w, ds.ID) {
			return
		}
		// a consumer of a stream keeps the datasource it feeds (RESTRICT): named
		if refuseStreamFed(ctx, d, w, c, ds.ID) {
			return
		}
		tx, err := d.DB.Begin(ctx)
		if err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		defer tx.Rollback(ctx)
		// the version it is on NOW, the row locked: a refresh or a compaction that ended since
		// the row was read above moved it, and queued the version read there itself
		if err := tx.QueryRow(ctx, `SELECT bucket, key FROM datasources WHERE id = $1 FOR UPDATE`, ds.ID).Scan(&ds.Bucket, &ds.Key); err != nil &&
			!errors.Is(err, pgx.ErrNoRows) {
			fail500(d, w, "datasources", err)
			return
		}
		keep, err := d.trashOpen(ctx, tx, &p.User, "datasource", ds.ID, ds.Name, &ds.ProjectID)
		if err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		if _, err := keep.Cut(ctx, "runs", "datasource_id", `datasource_id = $1`, ds.ID); err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		// what notebooks read of it left by its key: said here, so that it is kept. Then the
		// datasource, then its contract and the contract's history (which no key ties to it).
		for _, del := range [][2]string{{"notebook_reads", `datasource_id = $1`}, {"datasources", `id = $1`},
			{"data_contracts", `datasource_id = $1`}, {"data_contract_versions", `datasource_id = $1`},
			{"data_contract_results", `datasource_id = $1`}} {
			if _, err := keep.Delete(ctx, del[0], del[1], ds.ID); err != nil {
				fail500(d, w, "datasources", err)
				return
			}
		}
		if err := keep.Close(ctx); err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		if ds.Key != "" { // schedule_blob_deletion, after blob_deletion_grace_seconds
			now := time.Now().UTC()
			// in the trash the file stays for the item's days, and then for the grace of always
			// (docs/specs/trash-datasources.md); a restore takes it out of this queue
			grace := d.blobGrace()
			if keep.On() {
				grace += time.Duration(d.trashDays()) * 24 * time.Hour
			}
			// its version, whole: a datasource kept in parts leaves its list and every part
			if _, err := tx.Exec(ctx, `INSERT INTO pending_blob_deletions (bucket, key, delete_after, reason, created_at, with_parts)
				VALUES ($1, $2, $3, $4, $5, $6)`, ds.Bucket, ds.Key, now.Add(grace), trashFileReason(ds.ID), now,
				runlaunch.InParts(ds.Key)); err != nil {
				fail500(d, w, "datasources", err)
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			fail500(d, w, "datasources", err)
			return
		}
		kind := "datasource"
		audit.Record(ctx, d.DB, d.Log, audit.Event{Actor: &p.User, Action: "datasource.delete", TargetType: &kind, TargetID: &ds.ID,
			TargetLabel: &ds.Name, Detail: pyjson.Object{{Key: "kind", Value: ds.Kind}}})
		returnsNone(w)
	}
}
