package api

// The pods of the consumers of a stream talking to the gateway (docs/specs/stream-consumers.md,
// «A batch» and «Piece 3»): a pod reads its configuration, begins a batch, uploads its Parquet
// file with the link it gets, commits it with the offsets it covers, and reports what it is
// doing (the report's answer is its poll). Both routes take only the pod token of that very consumer
// (streams.RotatePodToken: random, in the pod's Secret, its sha-256 in stream_consumers), never
// a person's session; the token is good for nothing else.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

// the most a commit may weigh: its offsets, one a partition
const streamCommitMaxBytes = 1 << 20

func init() {
	register("stream_pods", func(d *Deps) []server.Route {
		return []server.Route{
			{Method: http.MethodPost, Pattern: "/internal/stream-consumers/{consumer_id}/batches", Handler: streamPod(d, streamBegin)},
			{Method: http.MethodPost, Pattern: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit", Handler: streamPod(d, streamCommit)},
			// a batch with messages set aside (docs/specs/stream-rejects.md): a route a gateway of
			// before does not have, so that it never commits the rows without them
			{Method: http.MethodPost, Pattern: "/internal/stream-consumers/{consumer_id}/batches/{batch}/commit-with-rejected", Handler: streamPod(d, streamCommit)},
			{Method: http.MethodGet, Pattern: "/internal/stream-consumers/{consumer_id}/config", Handler: streamPod(d, streamConfig)},
			{Method: http.MethodPost, Pattern: "/internal/stream-consumers/{consumer_id}/report", Handler: streamPod(d, streamReport)},
		}
	})
}

type streamPodHandler func(d *Deps, w http.ResponseWriter, r *http.Request, c *streams.Consumer)

// streamPod lets in only the pod token of the consumer in the path.
func streamPod(d *Deps, h streamPodHandler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse := func() {
			w.Header().Set("WWW-Authenticate", "Bearer")
			detail(w, http.StatusUnauthorized, "Not the pod token of this consumer")
		}
		id, err := strconv.ParseInt(r.PathValue("consumer_id"), 10, 64)
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if err != nil || !strings.EqualFold(scheme, "bearer") {
			refuse()
			return
		}
		// consumers switched off here (STREAM__IMAGE gone): a pod left over is not let in, so that
		// it cannot go on writing while the loop removes it
		if !streamsOnKube(d) {
			refuse()
			return
		}
		c, err := streams.ByPodToken(r.Context(), d.DB, id, strings.TrimSpace(token))
		if err != nil {
			fail(d, w, "stream consumers: the pod token", err)
			return
		}
		if c == nil {
			refuse()
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(d, w, r, c)
	})
}

// streamEnv is what a batch is begun and committed with: the catalog, the engine, its bucket,
// and the grace after which a replaced list of parts is deleted (the gateway's own, as for
// every replaced object).
func streamEnv(d *Deps) streams.Env {
	return streams.Env{DB: d.DB, Engine: d.Engine, Bucket: d.Config.EngineBucket,
		Grace: time.Duration(d.Panel.RunStaleTimeout()+600) * time.Second}
}

// streamRefusal answers a batch refused: its status, why (for a 409), the sentence, and the
// offsets recorded for the consumer, so that the pod always knows where its datasource is.
func streamRefusal(w http.ResponseWriter, ref *streams.Refusal) {
	body := streamRefused{Detail: ref.Detail, Code: ref.Code}
	if ref.Offsets != nil {
		body.Offsets = &ref.Offsets // an empty list is still said: the datasource has no offsets yet
	}
	server.JSON(w, ref.Status, body)
}

// POST /internal/stream-consumers/{consumer_id}/batches
func streamBegin(d *Deps, w http.ResponseWriter, r *http.Request, c *streams.Consumer) {
	begun, ref, err := streams.Begin(r.Context(), streamEnv(d), c)
	switch {
	case err != nil:
		fail(d, w, "stream consumers: a batch begun", err)
	case ref != nil:
		streamRefusal(w, ref)
	default:
		server.JSON(w, http.StatusOK, begun)
	}
}

// POST /internal/stream-consumers/{consumer_id}/batches/{batch}/commit
func streamCommit(d *Deps, w http.ResponseWriter, r *http.Request, c *streams.Consumer) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, streamCommitMaxBytes+1))
	var in streams.CommitInput
	if err != nil || len(raw) > streamCommitMaxBytes || json.Unmarshal(raw, &in) != nil {
		detail(w, http.StatusUnprocessableEntity, "A commit is a JSON object: its rows, the offsets it starts at and the ones after it")
		return
	}
	done, ref, err := streams.Commit(r.Context(), streamEnv(d), c.ID, r.PathValue("batch"), in)
	switch {
	case err != nil:
		fail(d, w, "stream consumers: a batch committed", err)
	case ref != nil:
		streamRefusal(w, ref)
	default:
		server.JSON(w, http.StatusOK, done)
	}
}

// GET /internal/stream-consumers/{consumer_id}/config
func streamConfig(d *Deps, w http.ResponseWriter, r *http.Request, c *streams.Consumer) {
	cfg, err := streams.ConfigOf(r.Context(), d.DB, c.ID)
	switch {
	case errors.Is(err, streams.ErrNotKafka), errors.Is(err, streams.ErrColumns):
		server.JSON(w, http.StatusConflict, streamRefused{Detail: err.Error()})
	case err != nil:
		fail(d, w, "stream consumers: the configuration", err)
	case cfg == nil:
		detail(w, http.StatusNotFound, "No such consumer")
	default:
		server.JSON(w, http.StatusOK, cfg)
	}
}

// POST /internal/stream-consumers/{consumer_id}/report
func streamReport(d *Deps, w http.ResponseWriter, r *http.Request, c *streams.Consumer) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, streams.ReportMaxBytes+1))
	if err == nil && len(raw) > streams.ReportMaxBytes {
		detail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("A report is at most %d bytes", streams.ReportMaxBytes))
		return
	}
	var in streams.Report
	if err != nil || json.Unmarshal(raw, &in) != nil {
		detail(w, http.StatusUnprocessableEntity, "A report is a JSON object: what the pod is doing, its lag, its last error")
		return
	}
	if wrong := in.Check(); wrong != "" {
		detail(w, http.StatusUnprocessableEntity, "Not a report: "+wrong)
		return
	}
	polled, err := streams.SaveReport(r.Context(), d.DB, c.ID, in, time.Now())
	switch {
	case err != nil:
		fail(d, w, "stream consumers: a report", err)
	case polled == nil:
		detail(w, http.StatusNotFound, "No such consumer")
	default:
		server.JSON(w, http.StatusOK, polled)
	}
}
