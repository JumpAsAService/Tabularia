// Package objects is services/objects.py: who may read which storage object. The requests the
// gateway forwards to the engine name storage keys; every managed key must be readable by the
// person (their own uploads, the datasources of folders they read, the runs they launched or
// whose flow they read, the keys of the flows they read), and every source of a person who is
// not an administrator must be in the engine's bucket and under a managed prefix.
package objects

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/perm"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/protected"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// ManagedPrefixes are MANAGED_PREFIXES: everything else cannot be addressed by the clients.
var ManagedPrefixes = []string{"datasets/", "out/", "raw/", "cache/"}

// aggregate is a file with the aggregates of a semantic model (`semantic/<model>/…`): never addressed by anybody, only by
// the gateway for a question of the model.
var aggregate = regexp.MustCompile(`^semantic/[0-9]+/`)

func managed(s string) bool {
	for _, p := range ManagedPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// CollectReadRefs is collect_read_refs: the buckets and the READ keys in a structural position
// (`key`, `input_key`, `bucket` fields) anywhere in a decoded JSON payload.
func CollectReadRefs(payload any) (buckets, keys map[string]bool) {
	buckets, keys = map[string]bool{}, map[string]bool{}
	var walk func(any)
	walk = func(n any) {
		switch x := n.(type) {
		case map[string]any:
			for k, v := range x {
				if s, ok := v.(string); ok {
					if k == "key" || k == "input_key" {
						keys[s] = true
					} else if k == "bucket" {
						buckets[s] = true
					}
				}
				walk(v)
			}
		case pyjson.Object: // pyjson.Loads
			for _, kv := range x {
				if s, ok := kv.Value.(string); ok {
					if kv.Key == "key" || kv.Key == "input_key" {
						keys[s] = true
					} else if kv.Key == "bucket" {
						buckets[s] = true
					}
				}
				walk(kv.Value)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(payload)
	return
}

// EnsureReadsPinned is ensure_reads_pinned.
func EnsureReadsPinned(ctx context.Context, c *perm.Checker, payload any, engineBucket string) (*auth.Refusal, error) {
	if admin, err := c.IsAdmin(ctx); err != nil || admin {
		return nil, err
	}
	buckets, keys := CollectReadRefs(payload)
	// the Python sets are iterated in no fixed order; the first refused is reported: sorted
	// here so the answer is stable (the comparison runs one bad reference at a time)
	for _, b := range sortedKeys(buckets) {
		if b != "" && b != engineBucket {
			return &auth.Refusal{Status: http.StatusForbidden, Detail: fmt.Sprintf("bucket not allowed: '%s'", b)}, nil
		}
	}
	for _, k := range sortedKeys(keys) {
		if k != "" && !managed(k) {
			return &auth.Refusal{Status: http.StatusForbidden, Detail: fmt.Sprintf("source outside the managed areas: '%s'", k)}, nil
		}
	}
	return nil, nil
}

// CollectStorageKeys is collect_storage_keys: every string that looks like a managed key, or like a file of a model's
// aggregates (which no check lets through).
func CollectStorageKeys(payload any) map[string]bool {
	found := map[string]bool{}
	var walk func(any)
	walk = func(n any) {
		switch x := n.(type) {
		case string:
			if managed(x) || aggregate.MatchString(x) {
				found[x] = true
			}
		case map[string]any:
			for _, v := range x {
				walk(v)
			}
		case pyjson.Object: // pyjson.Loads
			for _, kv := range x {
				walk(kv.Value)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(payload)
	return found
}

// canReadKey is _can_read_key over the folders `allowed`.
func canReadKey(ctx context.Context, q perm.Querier, user *auth.User, key string, allowed []int64) (bool, error) {
	var one int
	exists := func(sql string, args ...any) (bool, error) {
		err := q.QueryRow(ctx, sql, args...).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}
	if ok, err := exists(`SELECT 1 FROM uploads WHERE parquet_key = $1 AND owner_id = $2 LIMIT 1`, key, user.ID); err != nil || ok {
		return ok, err
	}
	if len(allowed) > 0 {
		if ok, err := exists(`SELECT 1 FROM datasources WHERE key = $1 AND project_id = ANY($2) LIMIT 1`, key, allowed); err != nil || ok {
			return ok, err
		}
	}
	// the file of a datasource that is in the trash waits there for its days: nobody reads it
	// by its key meanwhile, as nobody will once it is deleted (docs/specs/trash-datasources.md)
	// (its file, or, for a datasource in parts, anything under its own prefix: a part is not the
	// key the datasource pointed at)
	if ok, err := exists(`SELECT 1 FROM trash_items i WHERE i.kind = 'datasource' AND (
			EXISTS (SELECT 1 FROM pending_blob_deletions p WHERE p.key = $1 AND p.reason = 'datasource ' || i.object_id || ' deleted')
			OR starts_with($1, 'datasets/' || i.object_id || '/')) LIMIT 1`, key); err != nil || ok {
		return false, err
	}
	// a run: whoever launched it, or VIEW (RUN) on its flow's folder
	if ok, err := exists(`SELECT 1 FROM runs r WHERE (r.output_key = $1 OR r.input_key = $1) AND (r.launched_by = $2
			OR (cardinality($3::bigint[]) > 0 AND EXISTS (SELECT 1 FROM flows f WHERE f.id = r.flow_id AND f.project_id = ANY($3)))) LIMIT 1`,
		key, user.ID, allowed); err != nil || ok {
		return ok, err
	}
	// a flow's test rows: whoever may see the flow reads them, as its editor's Tests panel does
	// (docs/specs/flow-tests.md)
	if len(allowed) > 0 && strings.HasPrefix(key, "out/flow-tests/") {
		if ok, err := exists(`SELECT 1 FROM flow_tests t JOIN flows f ON f.id = t.flow_id WHERE f.project_id = ANY($1)
				AND strpos(t.sources, $2) > 0 LIMIT 1`, allowed, key); err != nil || ok {
			return ok, err
		}
	}
	// `Flow.definition.contains(key)`: a LIKE without escaping, as SQLAlchemy writes it
	if len(allowed) > 0 {
		return exists(`SELECT 1 FROM flows WHERE project_id = ANY($1) AND (definition LIKE '%' || $2 || '%'
			OR published_definition LIKE '%' || $2 || '%') LIMIT 1`, allowed, key)
	}
	return false, nil
}

func ensureKeys(ctx context.Context, c *perm.Checker, q perm.Querier, user *auth.User, keys map[string]bool, needed perm.Capability,
	refuse func(key string) string) (*auth.Refusal, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	// the files of a model's aggregates hold its values over every row: a question reads them, with its rules, and nobody else
	// does, an administrator included
	for _, k := range sortedKeys(keys) {
		if aggregate.MatchString(k) {
			return &auth.Refusal{Status: http.StatusForbidden, Detail: refuse(k)}, nil
		}
	}
	// the table of a model with row rules is read directly only by whoever has «*» in them: an administrator is no exception
	// (a barrier against accidents more than a boundary: they can change the model). It is asked after the rights on the key
	// for everybody else, so that nobody learns the name of a table of a folder they do not see
	protect := func() (*auth.Refusal, error) {
		why, err := protected.Check(ctx, q, user, nil, sortedKeys(keys))
		if err != nil || why == "" {
			return nil, err
		}
		return &auth.Refusal{Status: http.StatusForbidden, Detail: why}, nil
	}
	if admin, err := c.IsAdmin(ctx); err != nil {
		return nil, err
	} else if admin {
		return protect()
	}
	allowed, err := c.Projects(ctx, needed)
	if err != nil {
		return nil, err
	}
	ids := perm.Sorted(allowed)
	for _, k := range sortedKeys(keys) {
		ok, err := canReadKey(ctx, q, user, k, ids)
		if err != nil {
			return nil, err
		}
		if !ok {
			return &auth.Refusal{Status: http.StatusForbidden, Detail: refuse(k)}, nil
		}
	}
	return protect()
}

// EnsureCanReadKeys is ensure_can_read_keys: a 403 at the first key (in order) not readable.
func EnsureCanReadKeys(ctx context.Context, c *perm.Checker, q perm.Querier, user *auth.User, keys map[string]bool) (*auth.Refusal, error) {
	return ensureKeys(ctx, c, q, user, keys, perm.View, func(k string) string {
		return fmt.Sprintf("You do not have access to the object '%s'", k)
	})
}

// EnsureCanRunKeys is ensure_can_run_keys: RUN instead of VIEW.
func EnsureCanRunKeys(ctx context.Context, c *perm.Checker, q perm.Querier, user *auth.User, keys map[string]bool) (*auth.Refusal, error) {
	return ensureKeys(ctx, c, q, user, keys, perm.Run, func(k string) string {
		return fmt.Sprintf("Missing 'run' permission to run on '%s': RUN on the folder is required", k)
	})
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
