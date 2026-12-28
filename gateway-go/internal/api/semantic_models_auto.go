package api

// The automatic aggregates of a materialized model (docs/specs/semantic-model-paths.md, «Automatic aggregates»): what the
// gateway tells the run. The engine chooses which tables are worth writing; the gateway says what the model was asked, by
// the names alone, and which files may be written, so that a run that dies leaves none behind that nobody knows of.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/jobs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/runlaunch"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/semanticmodels"
)

const (
	semanticAutoSlots     = 8 // the automatic aggregates a run may write
	semanticAutoShapes    = 100
	semanticAutoQuestions = 5000
	semanticAutoWindow    = 30 * 24 * time.Hour
	semanticAutoWait      = 5 * time.Second
)

// semanticShape is a question by its names: what a table must hold to answer it. Who asked it and the values it
// filtered by are never part of it.
type semanticShape struct {
	Measures   []string `json:"measures"`
	Attributes []string `json:"attributes"`
	Columns    []string `json:"columns"`
	Filters    []string `json:"filters"` // the attributes filtered
	Count      int      `json:"count"`
}

// semanticShapeOf reads a question's audit record; false for one that does not say everything it asked (its lists were
// too long for the audit) or does not read.
func semanticShapeOf(detail string) (semanticShape, bool) {
	var o struct {
		Measures   []string          `json:"measures"`
		Attributes []string          `json:"attributes"`
		Columns    []string          `json:"columns"`
		Filters    []json.RawMessage `json:"filters"`
	}
	if json.Unmarshal([]byte(detail), &o) != nil {
		return semanticShape{}, false
	}
	s := semanticShape{Measures: o.Measures, Attributes: o.Attributes, Columns: o.Columns, Filters: []string{}}
	for _, raw := range o.Filters {
		var f struct {
			Attribute string `json:"attribute"`
		}
		if json.Unmarshal(raw, &f) != nil || f.Attribute == "" {
			return semanticShape{}, false
		}
		s.Filters = append(s.Filters, f.Attribute)
	}
	for _, names := range []*[]string{&s.Measures, &s.Attributes, &s.Columns, &s.Filters} {
		if *names == nil {
			*names = []string{}
		}
		slices.Sort(*names)
		*names = slices.Compact(*names)
	}
	return s, len(s.Measures)+len(s.Attributes) > 0
}

// semanticShapes counts what a model was asked in the last days, from the audit: the designer's questions, the API's, the
// dashboards' and the reports'. The most asked first.
func (d *Deps) semanticShapes(ctx context.Context, modelID int64) ([]semanticShape, error) {
	ctx, cancel := context.WithTimeout(ctx, semanticAutoWait)
	defer cancel()
	rows, err := d.DB.Query(ctx, `SELECT detail FROM audit_logs WHERE action = 'semantic_model.query' AND outcome = 'success'
		AND target_type = 'semantic_model' AND target_id = $1 AND ts > $2 AND detail IS NOT NULL ORDER BY ts DESC LIMIT $3`,
		modelID, jobs.Now().Add(-semanticAutoWindow), semanticAutoQuestions)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	at := map[string]int{}
	out := []semanticShape{}
	for rows.Next() {
		var detail string
		if err := rows.Scan(&detail); err != nil {
			return nil, err
		}
		s, ok := semanticShapeOf(detail)
		if !ok {
			continue
		}
		key, _ := json.Marshal(s)
		i, seen := at[string(key)]
		if !seen {
			i = len(out)
			at[string(key)] = i
			out = append(out, s)
		}
		out[i].Count++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out[:min(len(out), semanticAutoShapes)], nil
}

// semanticAutoAggregates is what the run's task is told to choose the automatic aggregates from, and the files it may
// write as the run's record keeps them until the run closes (closeSemanticAggregates). A history that cannot be read is
// none: the engine then goes by the model.
func (d *Deps) semanticAutoAggregates(ctx context.Context, content string, tables map[string]any, modelID int64) (any, []any, error) {
	shapes, err := d.semanticShapes(ctx, modelID)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, err
		}
		d.Log.Warn("semantic models: what the model was asked could not be read", "model", modelID, "err", err)
		shapes = []semanticShape{}
	}
	stamp := jobs.Now().Format("20060102T150405Z") + "-" + runlaunch.Hex8()
	slots, written := []string{}, []any{}
	for i := range semanticAutoSlots {
		key := fmt.Sprintf("semantic/%d/%s-auto-%d.parquet", modelID, stamp, i)
		slots = append(slots, key)
		written = append(written, pyjson.Object{{Key: "name", Value: ""}, {Key: "grain", Value: []any{}}, {Key: "key", Value: key}, {Key: "auto", Value: true}})
	}
	text, err := json.Marshal(map[string]any{"model": json.RawMessage(content), "tables": tables, "shapes": shapes, "slots": slots})
	if err != nil {
		return nil, nil, err
	}
	spec, err := pyjson.Loads(string(text))
	return spec, written, err
}

// semanticWritten puts into the record what the run answered of its files: the rows of the author's aggregates, and
// the automatic ones it chose, with the places it did not use taken out (nothing was written there).
func semanticWritten(recorded []semanticmodels.RunAggregate, result pyjson.Object) []semanticmodels.RunAggregate {
	said := map[string]pyjson.Object{}
	for _, member := range []string{"side_outputs", "auto_aggregates"} {
		list, _ := result.Value(member).([]any)
		for _, item := range list {
			if o, ok := item.(pyjson.Object); ok {
				if key, isStr := o.Value("key").(string); isStr {
					said[key] = o
				}
			}
		}
	}
	out := []semanticmodels.RunAggregate{}
	for _, a := range recorded {
		o, ok := said[a.Key]
		if ok {
			if n, isInt := o.Value("rows").(int64); isInt {
				a.Rows = &n
			}
		}
		if a.Auto {
			a.Name, _ = o.Value("name").(string)
			a.Parts, _ = o.Value("parts").(string)
			a.Grain = []string{}
			grain, _ := o.Value("grain").([]any)
			for _, g := range grain {
				if s, isStr := g.(string); isStr {
					a.Grain = append(a.Grain, s)
				}
			}
			if !ok || strings.TrimSpace(a.Name) == "" || a.Parts == "" || len(a.Grain) == 0 {
				continue
			}
		}
		out = append(out, a)
	}
	return out
}
