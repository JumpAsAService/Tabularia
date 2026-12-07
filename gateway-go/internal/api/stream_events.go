package api

// The events of the consumers of a stream (docs/specs/stream-consumers.md, «Piece 6»): their
// starts, stops, failures and recoveries, for the Runs page and a consumer's own page. Routes
// of the Go gateway only.

import (
	"fmt"
	"net/http"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

func init() {
	register("stream_events", func(d *Deps) []server.Route {
		route := func(pattern string, h func(*Deps, http.ResponseWriter, *http.Request, *auth.Principal)) server.Route {
			return server.Route{Method: http.MethodGet, Pattern: pattern, Handler: server.Authed(d.Auth, pattern,
				func(w http.ResponseWriter, r *http.Request, p *auth.Principal) { h(d, w, r, p) })}
		}
		return []server.Route{
			route("/stream-events", searchStreamEvents),
			route("/stream-consumers/{consumer_id}/events", listStreamConsumerEvents),
		}
	})
}

// StreamEventOut is an event as the pages read it.
type StreamEventOut struct {
	ID     int64     `json:"id"`
	Kind   string    `json:"kind" doc:"start, stop, failure or recovery"`
	Source string    `json:"source" doc:"where a failure or a recovery was seen: pod (its report) or cluster; empty for a start or a stop"`
	Detail string    `json:"detail" doc:"a failure's reason"`
	At     time.Time `json:"at"`
	// who started or stopped it; null for the rest, and for a person deleted since
	Actor    *string             `json:"actor"`
	Consumer streamEventConsumer `json:"consumer"`
}

type streamEventConsumer struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ProjectID int64  `json:"project_id"`
}

// StreamEventsPage is a page of events and how many there are.
type StreamEventsPage struct {
	Items []StreamEventOut `json:"items"`
	Total int64            `json:"total"`
}

const streamEventSelect = `SELECT e.id, e.kind, e.source, e.detail, e.at,
	CASE WHEN u.id IS NULL THEN NULL ELSE coalesce(nullif(u.full_name, ''), u.email) END, c.id, c.name, c.project_id
	FROM stream_events e JOIN stream_consumers c ON c.id = e.consumer_id LEFT JOIN users u ON u.id = e.actor_id`

func scanStreamEvents(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close()
}) ([]StreamEventOut, error) {
	defer rows.Close()
	out := []StreamEventOut{}
	for rows.Next() {
		var e StreamEventOut
		if err := rows.Scan(&e.ID, &e.Kind, &e.Source, &e.Detail, &e.At, &e.Actor, &e.Consumer.ID, &e.Consumer.Name,
			&e.Consumer.ProjectID); err != nil {
			return nil, err
		}
		e.At = e.At.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// GET /stream-events: the events of the consumers the person sees, the newest first; `kind`
// filters (failure, …), `q` searches the reasons and the consumers' names.
func searchStreamEvents(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	var ps pyd.Params
	qs := pyd.ParseQuery(r.URL.RawQuery)
	kind := ps.Query(qs, "kind", pyd.Optional(pyd.Literal(streams.EventStart, streams.EventStop, streams.EventFailure, streams.EventRecovery)), nil)
	text := ps.Query(qs, "q", pyd.Optional(pyd.Str()), nil)
	limit := ps.Query(qs, "limit", pyd.Int().Ge(1).Le(200), int64(50))
	offset := ps.Query(qs, "offset", pyd.Int().Ge(0), int64(0))
	if resp := ps.Response(); resp != nil {
		resp.Write(w)
		return
	}
	ctx := r.Context()
	c := perm.For(d.DB, &p.User)
	admin, err := c.IsAdmin(ctx)
	if err != nil {
		fail(d, w, "stream events: the rights", err)
		return
	}
	var args []any
	where := ` WHERE true`
	if !admin {
		readable, err := c.Readable(ctx)
		if err != nil {
			fail(d, w, "stream events: the rights", err)
			return
		}
		args = append(args, perm.Sorted(readable))
		where += fmt.Sprintf(` AND c.project_id = ANY($%d)`, len(args))
	}
	if k, _ := kind.(string); k != "" {
		args = append(args, k)
		where += fmt.Sprintf(` AND e.kind = $%d`, len(args))
	}
	if s, _ := text.(string); s != "" {
		args = append(args, likePattern(s))
		where += fmt.Sprintf(` AND (e.detail ILIKE $%[1]d OR c.name ILIKE $%[1]d OR c.topic ILIKE $%[1]d)`, len(args))
	}
	from := ` FROM stream_events e JOIN stream_consumers c ON c.id = e.consumer_id`
	var total int64
	if err := d.DB.QueryRow(ctx, `SELECT count(*)`+from+where, args...).Scan(&total); err != nil {
		fail(d, w, "stream events: counting them", err)
		return
	}
	rows, err := d.DB.Query(ctx, streamEventSelect+where+
		fmt.Sprintf(` ORDER BY e.at DESC, e.id DESC LIMIT %d OFFSET %d`, limit.(int64), offset.(int64)), args...)
	if err != nil {
		fail(d, w, "stream events: reading them", err)
		return
	}
	items, err := scanStreamEvents(rows)
	if err != nil {
		fail(d, w, "stream events: reading them", err)
		return
	}
	server.JSON(w, http.StatusOK, StreamEventsPage{Items: items, Total: total})
}

// GET /stream-consumers/{consumer_id}/events: a consumer's events, the newest first.
func listStreamConsumerEvents(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) {
	var ps pyd.Params
	limit := ps.Query(pyd.ParseQuery(r.URL.RawQuery), "limit", pyd.Int().Ge(1).Le(200), int64(50))
	if resp := ps.Response(); resp != nil {
		resp.Write(w)
		return
	}
	s, _, ok := streamVisible(d, w, r, p)
	if !ok {
		return
	}
	rows, err := d.DB.Query(r.Context(), streamEventSelect+fmt.Sprintf(` WHERE e.consumer_id = $1 ORDER BY e.at DESC, e.id DESC LIMIT %d`,
		limit.(int64)), s.ID)
	if err != nil {
		fail(d, w, "stream events: reading them", err)
		return
	}
	items, err := scanStreamEvents(rows)
	if err != nil {
		fail(d, w, "stream events: reading them", err)
		return
	}
	server.JSON(w, http.StatusOK, items)
}
