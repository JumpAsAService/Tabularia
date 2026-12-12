package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapis"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapiwire"
)

// Two renewals of one key at once make one new key: the second finds the first's work after
// the lock.
func TestDataAPIKeyRenewedTwiceAtOnce(t *testing.T) {
	f := newDapiFixture(t)
	a, _ := f.create(f.creator, f.folder, map[string]any{"name": "CRM", "slug": f.slug("crm"),
		"resources": []any{f.resource("customers", f.customers)}}, http.StatusCreated)
	expires := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	k := decode[dapiKeyAnswer](t, f.call(f.creator, createDataAPIKey, http.MethodPost, map[string]any{"name": "CRM", "expires_at": expires},
		map[string]string{"api_id": dapiID(a.ID)})).Key
	kp := map[string]string{"api_id": dapiID(a.ID), "key_id": dapiID(k.ID)}
	codes := make([]int, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			codes[i] = f.call(f.creator, renewDataAPIKey, http.MethodPost, map[string]any{"expires_at": expires, "grace_hours": 24}, kp).Code
		}()
	}
	close(start)
	wg.Wait()
	var n int
	_ = f.db.QueryRow(f.ctx, `SELECT count(*) FROM data_api_keys WHERE data_api_id = $1`, a.ID).Scan(&n)
	if n != 2 || !(codes[0] == http.StatusCreated && codes[1] == http.StatusConflict || codes[1] == http.StatusCreated && codes[0] == http.StatusConflict) {
		t.Errorf("%d keys, answers %v", n, codes)
	}
}

// A renewal and a save of the definition at once: both take the data API before its keys, so
// neither is a deadlock victim (40P01).
func TestDataAPIKeyRenewedWhileTheDefinitionIsSaved(t *testing.T) {
	f := newDapiFixture(t)
	a, _ := f.create(f.creator, f.folder, map[string]any{"name": "CRM", "slug": f.slug("crm"),
		"resources": []any{f.resource("customers", f.customers)}}, http.StatusCreated)
	expires := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	ap := map[string]string{"api_id": dapiID(a.ID)}
	for i := 0; i < 15; i++ {
		k := decode[dapiKeyAnswer](t, f.call(f.creator, createDataAPIKey, http.MethodPost,
			map[string]any{"name": "CRM", "expires_at": expires, "resources": []string{"customers"}}, ap)).Key
		kp := map[string]string{"api_id": dapiID(a.ID), "key_id": dapiID(k.ID)}
		codes := make([]int, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for j := range codes {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if j == 0 {
					codes[j] = f.call(f.creator, renewDataAPIKey, http.MethodPost, map[string]any{"expires_at": expires}, kp).Code
				} else {
					r := f.resource("customers", f.customers)
					r["max_page"] = 10 + i
					codes[j] = f.call(f.creator, updateDataAPI, http.MethodPatch, map[string]any{"resources": []any{r}}, ap).Code
				}
			}()
		}
		close(start)
		wg.Wait()
		if codes[0] != http.StatusCreated || codes[1] != http.StatusOK {
			t.Fatalf("round %d: renewal %d, save %d", i, codes[0], codes[1])
		}
	}
}

// The resources of a new key are those the definition has when the key is made: a name taken
// out meanwhile is dropped from it, and a key left with none is refused, not made for all.
func TestDataAPIKeyResourcesFollowTheDefinition(t *testing.T) {
	f := newDapiFixture(t)
	a, _ := f.create(f.creator, f.folder, map[string]any{"name": "CRM", "slug": f.slug("crm"),
		"resources": []any{f.resource("customers", f.customers)}}, http.StatusCreated)
	lock := func(names ...string) (string, []string) {
		n := dataapis.NewKeyRow{Resources: names}
		refused := ""
		err := inTx(f.ctx, &Deps{DB: f.db}, func(tx pgx.Tx) error {
			var err error
			refused, err = lockDataAPIResources(f.ctx, tx, a.ID, &n)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return refused, n.Resources
	}
	if refused, got := lock("customers", "gone"); refused != "" || strings.Join(got, ",") != "customers" {
		t.Errorf("one left: %q %v", refused, got)
	}
	if refused, _ := lock("gone"); refused == "" {
		t.Error("none left: a key on every resource")
	}
	if refused, got := lock(); refused != "" || len(got) != 0 {
		t.Errorf("a key on all: %q %v", refused, got)
	}
}

// A usage minute already at the limit of its column is capped, not an error that makes the pod
// send the same report for ever.
func TestDataAPIUsageSaturates(t *testing.T) {
	f := newDapiFixture(t)
	dapiFakeEngine(t, f)
	a, _ := f.create(f.creator, f.folder, map[string]any{"name": "CRM", "slug": f.slug("crm"),
		"resources": []any{f.resource("customers", f.customers)}}, http.StatusCreated)
	token, _ := dataapis.RotatePodToken(f.ctx, f.db, a.ID)
	expires := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	key := decode[dapiKeyAnswer](t, f.call(f.creator, createDataAPIKey, http.MethodPost, map[string]any{"name": "CRM", "expires_at": expires},
		map[string]string{"api_id": dapiID(a.ID)})).Key
	minute := time.Now().UTC().Truncate(time.Minute)
	raw, _ := json.Marshal(dataapiwire.Usage{Pod: "p", Minutes: []dataapiwire.UsageMinute{{KeyID: key.ID, Minute: minute, Requests: 1<<31 - 1, Rows: 5}}})
	for i := 0; i < 2; i++ {
		if w := f.pod(token, podUsage, http.MethodPost, a.ID, raw); w.Code != http.StatusOK {
			t.Fatalf("report %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	var req, rows int64
	if err := f.db.QueryRow(f.ctx, `SELECT requests, rows FROM data_api_usage WHERE key_id = $1`, key.ID).Scan(&req, &rows); err != nil ||
		req != 1<<31-1 || rows != 10 {
		t.Errorf("%d %d %v", req, rows, err)
	}
}

// A key names its resources: a name taken out or pointed at another datasource leaves the key
// (a key left with none is revoked, never widened to all), so a resource made again under that
// name is not read by a key made for the old one.
func TestDataAPIKeysForgetResourcesThatChange(t *testing.T) {
	f := newDapiFixture(t)
	a, _ := f.create(f.creator, f.folder, map[string]any{"name": "CRM", "slug": f.slug("crm"),
		"resources": []any{f.resource("customers", f.customers), f.resource("orders", f.orders)}}, http.StatusCreated)
	path := map[string]string{"api_id": dapiID(a.ID)}
	expires := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	mk := func(res ...string) int64 {
		w := f.call(f.creator, createDataAPIKey, http.MethodPost, map[string]any{"name": "k", "expires_at": expires, "resources": res}, path)
		if w.Code != http.StatusCreated {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return decode[dapiKeyAnswer](t, w).Key.ID
	}
	only, both, all := mk("orders"), mk("customers", "orders"), mk()
	state := func(id int64) (string, bool) {
		var res string
		var revoked bool
		if err := f.db.QueryRow(f.ctx, `SELECT resources, revoked_at IS NOT NULL FROM data_api_keys WHERE id = $1`, id).Scan(&res, &revoked); err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(res, " ", ""), revoked
	}
	// orders now reads another datasource
	w := f.call(f.creator, updateDataAPI, http.MethodPatch, map[string]any{"resources": []any{
		f.resource("customers", f.customers), f.resource("orders", f.customers)}}, path)
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if r, rev := state(only); !rev {
		t.Errorf("a key of the changed resource only: %s revoked=%v", r, rev)
	}
	if r, rev := state(both); rev || r != `["customers"]` {
		t.Errorf("a key of two: %s revoked=%v", r, rev)
	}
	if r, rev := state(all); rev || r != `[]` {
		t.Errorf("a key of all: %s revoked=%v", r, rev)
	}
	// saved again as it is: nothing changes
	if w := f.call(f.creator, updateDataAPI, http.MethodPatch, map[string]any{"resources": []any{
		f.resource("customers", f.customers), f.resource("orders", f.customers)}}, path); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if r, rev := state(both); rev || r != `["customers"]` {
		t.Errorf("after a save as it is: %s revoked=%v", r, rev)
	}
}
