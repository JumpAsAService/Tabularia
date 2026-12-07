package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// A body past the router's limit is a 413 where a route is reached without the router too,
// and a body of the limit's size still goes through.
func TestWithBodyStopsABodyPastTheLimit(t *testing.T) {
	reached := false
	h := withBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = len(rawOf(r)) == server.MaxBody
	}))
	big := io.MultiReader(strings.NewReader(`{"a":"`), strings.NewReader(strings.Repeat("x", server.MaxBody)))
	req := httptest.NewRequest(http.MethodPost, "/share/x/render", big)
	req.ContentLength = -1 // chunked: the length is not declared
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "too large") || reached {
		t.Fatalf("a body past the limit: %d %s", rec.Code, rec.Body)
	}
	exact := `{"a":"` + strings.Repeat("x", server.MaxBody-8) + `"}`
	if len(exact) != server.MaxBody {
		t.Fatalf("the test's body is %d bytes", len(exact))
	}
	req = httptest.NewRequest(http.MethodPost, "/share/x/render", strings.NewReader(exact))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if !reached {
		t.Fatalf("a body of the limit's size: %d %s", rec.Code, rec.Body)
	}
}
