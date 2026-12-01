package api

// The pods of the consumers of a stream talking to the gateway (docs/specs/stream-consumers.md,
// «A batch»): a pod begins a batch, uploads its Parquet file with the link it gets, and commits
// it with the offsets it covers. Both routes take only the pod token of that very consumer
// (streams.RotatePodToken: random, in the pod's Secret, its sha-256 in stream_consumers), never
// a person's session; the token is good for nothing else.

import (
	"encoding/json"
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
	body := map[string]any{"detail": ref.Detail}
	if ref.Code != "" {
		body["code"] = ref.Code
	}
	if ref.Offsets != nil {
		body["offsets"] = ref.Offsets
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
