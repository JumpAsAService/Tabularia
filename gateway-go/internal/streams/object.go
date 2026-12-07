package streams

// The consumer as an object of a folder (docs/specs/stream-consumers.md, «Piece 4»): its
// checks, the catalog's rows read and written. The routes are api/stream_consumers.go.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Column is a declared column: its name in the datasource, its type, and where its value is in
// a message (keys joined by dots; empty: the name).
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Path string `json:"path"`
}

// Types are the types a column may have: the pod's (gateway-go/stream/internal/rows).
var Types = []string{"text", "integer", "number", "boolean", "timestamp", "timestamp_ms", "date", "json"}

// The bounds of a consumer's definition.
const (
	MaxName        = 200
	MaxDescription = 2000
	MaxTopic       = 249
	MaxColumns     = 500
	MaxColumnName  = 128
	MaxPathKeys    = 10
)

// SettingsIn are a consumer's settings as a person sends them: checked strictly.
type SettingsIn struct {
	BatchRows    int64   `json:"batch_rows"`
	BatchSeconds int64   `json:"batch_seconds"`
	Start        string  `json:"start"`
	StartAt      *string `json:"start_at"`
	// docs/specs/stream-compaction.md; 0 (or left out) is the default
	MergeParts   int64 `json:"merge_parts" doc:"the newest small parts are merged when there are this many (2 to 60, default 12)"`
	MergeBelowMB int64 `json:"merge_below_mb" doc:"a part under this many MB is small (1 to 1024, default 128)"`
}

// SettingsOf are the stored settings as the page shows them, every value filled.
func SettingsOf(raw string) SettingsIn {
	s := ParseSettings(raw)
	out := SettingsIn{BatchRows: s.BatchRows, BatchSeconds: s.BatchSeconds, Start: s.Start, MergeParts: s.MergeParts,
		MergeBelowMB: s.MergeBelowMB}
	if s.StartAt != nil {
		at := s.StartAt.Format(time.RFC3339Nano) // as CheckSettings stores it: the same sent back is the same
		out.StartAt = &at
	}
	return out
}

// CheckSettings says what is wrong with settings sent by a person ("" when nothing) and returns
// them as they are stored.
func CheckSettings(in SettingsIn) (string, string) {
	if in.BatchRows < 1 || in.BatchRows > MaxBatchRows {
		return "", fmt.Sprintf("A batch holds from 1 to %d rows", MaxBatchRows)
	}
	if in.BatchSeconds < MinBatchSeconds || in.BatchSeconds > MaxBatchSeconds {
		return "", fmt.Sprintf("A batch closes after %d to %d seconds", MinBatchSeconds, MaxBatchSeconds)
	}
	if in.MergeParts == 0 {
		in.MergeParts = DefaultMergeParts
	}
	if in.MergeBelowMB == 0 {
		in.MergeBelowMB = DefaultMergeBelowMB
	}
	if in.MergeParts < MinMergeParts || in.MergeParts > MaxMergeParts {
		return "", fmt.Sprintf("The newest small parts are merged when there are %d to %d of them", MinMergeParts, MaxMergeParts)
	}
	if in.MergeBelowMB < 1 || in.MergeBelowMB > MaxMergeBelowMB {
		return "", fmt.Sprintf("A small part is under 1 to %d MB", MaxMergeBelowMB)
	}
	stored := map[string]any{"batch_rows": in.BatchRows, "batch_seconds": in.BatchSeconds, "start": in.Start,
		"merge_parts": in.MergeParts, "merge_below_mb": in.MergeBelowMB}
	switch in.Start {
	case StartEarliest, StartLatest:
	case StartTime:
		if in.StartAt == nil {
			return "", "Starting from a moment needs the moment (start_at)"
		}
		t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*in.StartAt))
		if err != nil {
			return "", "The moment to start from is a date and time with its zone (RFC 3339)"
		}
		stored["start_at"] = t.UTC().Format(time.RFC3339Nano)
	default:
		return "", "A new partition starts from the oldest message (earliest), from now (latest) or from a moment (time)"
	}
	raw, _ := json.Marshal(stored)
	return string(raw), ""
}

// CheckName says what is wrong with a consumer's name.
func CheckName(name string) string {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxName {
		return fmt.Sprintf("A name has 1 to %d characters", MaxName)
	}
	return ""
}

// CheckDescription says what is wrong with a description.
func CheckDescription(text string) string {
	if utf8.RuneCountInString(text) > MaxDescription {
		return fmt.Sprintf("A description has at most %d characters", MaxDescription)
	}
	return ""
}

// CheckTopic says what is wrong with a topic's name (Kafka's own rule).
func CheckTopic(topic string) string {
	if topic == "" || len(topic) > MaxTopic {
		return fmt.Sprintf("A topic's name has 1 to %d characters", MaxTopic)
	}
	for _, r := range topic {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return "A topic's name has only letters, digits, «.», «_» and «-»"
		}
	}
	if topic == "." || topic == ".." {
		return "A topic's name is not «.» or «..»"
	}
	return ""
}

// CheckFormat says what is wrong with a format.
func CheckFormat(format string) string {
	switch format {
	case "json":
		return ""
	case "avro":
		return "Messages in Avro come with the schema registry: not yet"
	}
	return "The format of the messages is json"
}

// CheckColumns says what is wrong with declared columns, and trims their paths: the pod's rules,
// said before a pod meets them. A name differs from the others with its case aside (the engines
// do not tell «id» from «ID»); the path the pod follows (the path, or the name when it has none)
// has no empty key and at most MaxPathKeys.
func CheckColumns(cols []Column) string {
	if len(cols) == 0 || len(cols) > MaxColumns {
		return fmt.Sprintf("A consumer declares 1 to %d columns", MaxColumns)
	}
	seen := map[string]bool{}
	for i, c := range cols {
		name := c.Name
		switch {
		case strings.TrimSpace(name) == "" || name != strings.TrimSpace(name):
			return fmt.Sprintf("Column %d has no name, or one with spaces around it", i+1)
		case utf8.RuneCountInString(name) > MaxColumnName:
			return fmt.Sprintf("The column %s: a name has at most %d characters", name, MaxColumnName)
		case strings.HasPrefix(name, "_"):
			return fmt.Sprintf("The column %s: a name that begins with _ is kept for the message's own columns", name)
		case seen[strings.ToLower(name)]:
			return fmt.Sprintf("The column %s is declared twice (the case aside)", name)
		}
		seen[strings.ToLower(name)] = true
		known := false
		for _, t := range Types {
			known = known || c.Type == t
		}
		if !known {
			return fmt.Sprintf("The column %s: %q is not a type (%s)", name, c.Type, strings.Join(Types, ", "))
		}
		cols[i].Path = strings.TrimSpace(c.Path)
		p := cols[i].Path
		if p == "" {
			p = name
		}
		keys := strings.Split(p, ".")
		if len(keys) > MaxPathKeys {
			return fmt.Sprintf("The column %s: a path has at most %d keys", name, MaxPathKeys)
		}
		for _, k := range keys {
			if k == "" {
				return fmt.Sprintf("The column %s: the path %s has an empty key", name, p)
			}
		}
	}
	return ""
}

// Object is a row of stream_consumers, as its routes read it.
type Object struct {
	ID, ProjectID, CreatorID, ConnectionID int64
	DatasourceID                           *int64
	RejectsDatasourceID                    *int64 // docs/specs/stream-rejects.md
	Name, Description, Topic, Format       string
	State                                  string
	Columns                                []Column
	Settings                               string
	CreatedAt, UpdatedAt                   time.Time
}

const objectColumns = `id, project_id, creator_id, connection_id, datasource_id, rejects_datasource_id, name, description, topic,
	format, state, columns, settings, created_at, updated_at`

func scanObject(row pgx.Row) (*Object, error) {
	var o Object
	var cols string
	if err := row.Scan(&o.ID, &o.ProjectID, &o.CreatorID, &o.ConnectionID, &o.DatasourceID, &o.RejectsDatasourceID, &o.Name,
		&o.Description, &o.Topic,
		&o.Format, &o.State, &cols, &o.Settings, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(cols), &o.Columns) != nil || o.Columns == nil {
		o.Columns = []Column{}
	}
	return &o, nil
}

// Load is the consumer `id`, nil when there is none.
func Load(ctx context.Context, q Querier, id int64) (*Object, error) {
	o, err := scanObject(q.QueryRow(ctx, `SELECT `+objectColumns+` FROM stream_consumers WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return o, err
}

// LoadForUpdate is Load with the row locked, inside a transaction.
func LoadForUpdate(ctx context.Context, q Querier, id int64) (*Object, error) {
	o, err := scanObject(q.QueryRow(ctx, `SELECT `+objectColumns+` FROM stream_consumers WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return o, err
}

// In are the consumers of these folders (nil: every folder), by name.
func In(ctx context.Context, q Querier, projects []int64) ([]*Object, error) {
	sql := `SELECT ` + objectColumns + ` FROM stream_consumers`
	var args []any
	if projects != nil {
		sql += ` WHERE project_id = ANY($1)`
		args = append(args, projects)
	}
	rows, err := q.Query(ctx, sql+` ORDER BY name, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Object{}
	for rows.Next() {
		o, err := scanObject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// HasRead says whether the consumer has read from its topic: an offset recorded, or data in its
// datasource. Its topic, connection and columns stay as they are from then on.
func HasRead(ctx context.Context, q Querier, o *Object) (bool, error) {
	var read bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stream_offsets WHERE consumer_id = $1)
		OR EXISTS (SELECT 1 FROM datasources WHERE id IN ($2, $3) AND key <> '')`, o.ID, o.DatasourceID, o.RejectsDatasourceID).Scan(&read)
	return read, err
}

// NewConsumer is what makes a consumer and its datasource.
type NewConsumer struct {
	Name, Description, Topic, Format string
	ConnectionID, ProjectID, Creator int64
	Columns                          []Column
	Settings                         string
	DatasourceName, Bucket           string
}

// ErrNameTaken is a name already taken in the folder, by a consumer or by a datasource.
type ErrNameTaken struct{ What, Name string }

func (e *ErrNameTaken) Error() string {
	return fmt.Sprintf("There is already a %s '%s' in this folder", e.What, e.Name)
}

// Insert makes the datasource, of kind stream and with no data, and the consumer, a draft that
// feeds it, in the transaction given.
func Insert(ctx context.Context, tx pgx.Tx, n NewConsumer, now time.Time) (*Object, error) {
	var one int
	switch err := tx.QueryRow(ctx, `SELECT 1 FROM stream_consumers WHERE project_id = $1 AND name = $2`, n.ProjectID, n.Name).Scan(&one); {
	case err == nil:
		return nil, &ErrNameTaken{What: "consumer", Name: n.Name}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	switch err := tx.QueryRow(ctx, `SELECT 1 FROM datasources WHERE project_id = $1 AND name = $2 LIMIT 1`, n.ProjectID, n.DatasourceName).Scan(&one); {
	case err == nil:
		return nil, &ErrNameTaken{What: "datasource", Name: n.DatasourceName}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	rejectsName := RejectsName(n.DatasourceName)
	switch err := tx.QueryRow(ctx, `SELECT 1 FROM datasources WHERE project_id = $1 AND name = $2 LIMIT 1`, n.ProjectID, rejectsName).Scan(&one); {
	case err == nil:
		return nil, &ErrNameTaken{What: "datasource", Name: rejectsName}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	dsID, err := insertStreamDatasource(ctx, tx, n.DatasourceName, "Fed by the consumer of a stream «"+n.Name+"»", n.ProjectID, n.Creator, n.Bucket, now)
	if err != nil {
		return nil, err
	}
	rejectsID, err := insertStreamDatasource(ctx, tx, rejectsName, "The messages the consumer of a stream «"+n.Name+"» set aside",
		n.ProjectID, n.Creator, n.Bucket, now)
	if err != nil {
		return nil, err
	}
	cols, err := json.Marshal(n.Columns)
	if err != nil {
		return nil, err
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO stream_consumers (name, description, project_id, creator_id, connection_id, topic, format,
		columns, settings, runtime, state, datasource_id, rejects_datasource_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, '{}', $10, $11, $12, $13, $13) RETURNING id`,
		n.Name, n.Description, n.ProjectID, n.Creator, n.ConnectionID, n.Topic, n.Format, string(cols), n.Settings, Draft, dsID,
		rejectsID, now).Scan(&id); err != nil {
		return nil, err
	}
	return Load(ctx, tx, id)
}

// RejectsName is the name of the datasource of the messages a consumer sets aside.
func RejectsName(datasource string) string {
	name := datasource + " – rejected"
	if r := []rune(name); len(r) > MaxName {
		name = string([]rune(datasource)[:MaxName-len([]rune(" – rejected"))]) + " – rejected"
	}
	return name
}

func insertStreamDatasource(ctx context.Context, tx pgx.Tx, name, description string, project, owner int64, bucket string,
	now time.Time) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO datasources (name, description, project_id, owner_id, bucket, key, columns, sort_keys,
		column_descriptions, kind, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, '', '[]', '[]', '{}', 'stream', $6, $6) RETURNING id`,
		name, description, project, owner, bucket, now).Scan(&id)
	return id, err
}

// EnsureRejects makes the datasource of the rejected messages of a consumer made before them
// (docs/specs/stream-rejects.md), at its start, in the transaction given: named as it would have
// been, or with a number when the name is taken. Nothing when it has one.
func EnsureRejects(ctx context.Context, tx pgx.Tx, o *Object, bucket string, now time.Time) error {
	if o.RejectsDatasourceID != nil || o.DatasourceID == nil {
		return nil
	}
	var dsName string
	var owner int64
	if err := tx.QueryRow(ctx, `SELECT name, owner_id FROM datasources WHERE id = $1`, *o.DatasourceID).Scan(&dsName, &owner); err != nil {
		return err
	}
	base := RejectsName(dsName)
	name := base
	for i := 2; ; i++ {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM datasources WHERE project_id = $1 AND name = $2 LIMIT 1`, o.ProjectID, name).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		name = fmt.Sprintf("%s (%d)", base, i)
	}
	id, err := insertStreamDatasource(ctx, tx, name, "The messages the consumer of a stream «"+o.Name+"» set aside", o.ProjectID, owner, bucket, now)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE stream_consumers SET rejects_datasource_id = $2 WHERE id = $1`, o.ID, id)
	o.RejectsDatasourceID = &id
	return err
}

// Change is what an edit sets: nil leaves a field as it is.
type Change struct {
	Name, Description, Topic, Format, Settings *string
	ConnectionID                               *int64
	Columns                                    []Column
}

// Update writes an edit.
func Update(ctx context.Context, q Querier, id int64, c Change, now time.Time) error {
	sets := []string{"updated_at = $2"}
	args := []any{id, now}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s = $%d", col, len(args)))
	}
	if c.Name != nil {
		add("name", *c.Name)
	}
	if c.Description != nil {
		add("description", *c.Description)
	}
	if c.Topic != nil {
		add("topic", *c.Topic)
	}
	if c.Format != nil {
		add("format", *c.Format)
	}
	if c.Settings != nil {
		add("settings", *c.Settings)
	}
	if c.ConnectionID != nil {
		add("connection_id", *c.ConnectionID)
	}
	if c.Columns != nil {
		raw, err := json.Marshal(c.Columns)
		if err != nil {
			return err
		}
		add("columns", string(raw))
	}
	_, err := q.Exec(ctx, `UPDATE stream_consumers SET `+strings.Join(sets, ", ")+` WHERE id = $1`, args...)
	return err
}

// SetState turns a consumer on or off, from the state it is not in: false when nothing changed
// (it is gone, or another request did it first). Turned on, its pod's token is forgotten: the
// orchestrator makes a new one with the pod, and the one before stops now.
func SetState(ctx context.Context, q Querier, id int64, state string, now time.Time) (bool, error) {
	sql := `UPDATE stream_consumers SET state = $2, updated_at = $3 WHERE id = $1 AND state <> $2`
	if state == Active {
		sql = `UPDATE stream_consumers SET state = $2, updated_at = $3, pod_token_hash = NULL WHERE id = $1 AND state <> $2`
	}
	tag, err := q.Exec(ctx, sql, id, state, now)
	return err == nil && tag.RowsAffected() == 1, err
}

// Status is what is known of a consumer now: the commits' totals, its pod's last report, the
// offsets recorded.
type Status struct {
	Batches     int64            `json:"batches"`
	Rows        int64            `json:"rows"`
	Rejected    int64            `json:"rejected" doc:"the messages set aside, in all"`
	LastBatchAt *time.Time       `json:"last_batch_at"`
	LastBatch   json.RawMessage  `json:"last_batch,omitempty"`
	ReportedAt  *time.Time       `json:"reported_at"`
	Report      json.RawMessage  `json:"report"`
	Offsets     *map[int32]int64 `json:"offsets,omitempty"` // the page's only: the lists leave it out
}

// StatusOf reads the status of consumers; one with no row has an empty one.
func StatusOf(ctx context.Context, q Querier, ids []int64, whole bool) (map[int64]*Status, error) {
	out := map[int64]*Status{}
	for _, id := range ids {
		out[id] = &Status{Report: json.RawMessage(`{}`)}
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT consumer_id, batches, rows, rejected, last_batch_at, last_batch, reported_at, report
		FROM stream_status WHERE consumer_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var s Status
		var last, report string
		if err := rows.Scan(&id, &s.Batches, &s.Rows, &s.Rejected, &s.LastBatchAt, &last, &s.ReportedAt, &report); err != nil {
			return nil, err
		}
		s.Report = rawOr(report, `{}`)
		if whole {
			s.LastBatch = rawOr(last, `{}`)
		}
		out[id] = &s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if whole {
		for _, id := range ids {
			offsets, err := Offsets(ctx, q, id)
			if err != nil {
				return nil, err
			}
			out[id].Offsets = &offsets
			if out[id].LastBatch == nil {
				out[id].LastBatch = json.RawMessage(`{}`)
			}
		}
	}
	return out, nil
}

func rawOr(s, empty string) json.RawMessage {
	if !json.Valid([]byte(s)) {
		return json.RawMessage(empty)
	}
	return json.RawMessage(s)
}

// Named is a consumer by its name and its folder: who may see its name is the folder's.
type Named struct {
	Name      string
	ProjectID int64
}

// FeedersOf are the consumers that feed a datasource.
func FeedersOf(ctx context.Context, q Querier, datasourceID int64) ([]Named, error) {
	return named(ctx, q, `SELECT name, project_id FROM stream_consumers WHERE datasource_id = $1 OR rejects_datasource_id = $1
		ORDER BY name`, datasourceID)
}

// ReadersOf are the consumers that read through a connection.
func ReadersOf(ctx context.Context, q Querier, connectionID int64) ([]Named, error) {
	return named(ctx, q, `SELECT name, project_id FROM stream_consumers WHERE connection_id = $1 ORDER BY name`, connectionID)
}

func named(ctx context.Context, q Querier, sql string, id int64) ([]Named, error) {
	rows, err := q.Query(ctx, sql, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Named, error) {
		var n Named
		err := r.Scan(&n.Name, &n.ProjectID)
		return n, err
	})
}
