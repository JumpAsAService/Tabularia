package api

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// Helpers every module's routes share.

// isoPtr is a UtcDateTime field that may be null.
func isoPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := pyjson.Isoformat(*t)
	return &s
}

type bodyKey struct{}

// rawKey holds the body's bytes as they came (rawOf): what a route forwards to the AI service
// as it came.
type rawKey struct{}

// withBody is FastAPI's reading of a route's body, BEFORE its dependencies: a JSON that does
// not parse is a 422 (a 400 when it cannot be read) even for whoever is not signed in. The
// body read waits in the request for the validation (bodyOf), after the guards.
func withBody(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// the router's limit (server.BodyLimit) already stops a body of more than 8 MB; this is the
		// same limit where a handler is reached without it, as /share/* is by anyone with no account
		raw, err := io.ReadAll(io.LimitReader(r.Body, server.MaxBody+1))
		if err != nil {
			pyd.BadRequestBody().Write(w)
			return
		}
		if len(raw) > server.MaxBody {
			server.JSON(w, http.StatusRequestEntityTooLarge, map[string]string{"detail": "Request body too large (limit 8 MB)"})
			return
		}
		body, early := pyd.ReadBody(raw, r.Header.Get("Content-Type"))
		if early != nil {
			early.Write(w)
			return
		}
		ctx := context.WithValue(context.WithValue(r.Context(), bodyKey{}, body), rawKey{}, raw)
		h.ServeHTTP(w, r.WithContext(ctx))
	})
}

// bodyOf is the body withBody read.
func bodyOf(r *http.Request) pyd.Body {
	b, _ := r.Context().Value(bodyKey{}).(pyd.Body)
	return b
}

// rawOf is the body's bytes withBody read.
func rawOf(r *http.Request) []byte {
	b, _ := r.Context().Value(rawKey{}).([]byte)
	return b
}
