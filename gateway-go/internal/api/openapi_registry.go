package api

// The reference of the routes only this gateway has (GET /openapi.json). The Python gateway
// is no longer extended, so its schema (apidocs/openapi.json) knows nothing of them: each
// openapi_*.go declares its area's routes here as apidocs.Op, with the Go types of their
// bodies and answers, and apidocs draws the schemas from those types. The server's tests
// (go_only_docs_test.go) see to it that every route in goOnlyRoutes has its entry.

import (
	"sort"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/apidocs"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

var (
	docOps     []apidocs.Op
	docTypes   []any
	docAliases []apidocs.Alias
	docPatches []apidocs.Patch
)

// docRoutes adds routes to the reference.
func docRoutes(ops ...apidocs.Op) { docOps = append(docOps, ops...) }

// docSchemas adds answers of the Python routes this gateway also serves: where openapi.json has
// a component of the same name, it gets the properties the Go type has and it lacks.
func docSchemas(types ...any) { docTypes = append(docTypes, types...) }

// docAlias says that the Go type is the answer of a Python route whose component has another name:
// the component gets the properties the type has and it lacks.
func docAlias(t any, component string) {
	docAliases = append(docAliases, apidocs.Alias{Type: t, Component: component})
}

// docPatch changes a Python route this gateway serves differently.
func docPatch(p ...apidocs.Patch) { docPatches = append(docPatches, p...) }

// OpenAPIExtra is what the Go gateway adds to the Python schema, the routes in the order of
// goOnlyRoutes (so the order of the reference does not depend on the files' initialisation).
func OpenAPIExtra() apidocs.Extra {
	rank := map[[2]string]int{}
	for i, r := range server.GoOnlyRoutes() {
		rank[r] = i
	}
	ops := append([]apidocs.Op(nil), docOps...)
	for i := range ops {
		ops[i].ReadOnlyOK = ops[i].Method == "POST" && auth.ReadingPost(ops[i].Path)
		ops[i].Responses = semanticPreviewDocs(ops[i])
	}
	at := func(op apidocs.Op) int {
		if i, ok := rank[[2]string{op.Method, op.Path}]; ok {
			return i
		}
		return len(rank) // not a Go-only route: the test says so
	}
	sort.SliceStable(ops, func(i, j int) bool { return at(ops[i]) < at(ops[j]) })
	return apidocs.Extra{Ops: ops, Types: append([]any(nil), docTypes...),
		Aliases: append([]apidocs.Alias(nil), docAliases...), Patches: append([]apidocs.Patch(nil), docPatches...)}
}
