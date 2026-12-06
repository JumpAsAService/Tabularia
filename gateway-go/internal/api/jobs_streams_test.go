package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dataapiwire"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kube"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/secret"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/streams"
)

// The consumers' reconcile loop on a database of its own, against a namespace kept in memory:
// the objects a start makes, the token, the password, a stop, a deletion, the orphans, the
// image gone, and what the page reads of the cluster.

func streamLoopWorld(t *testing.T) (*trashWorld, *fakeNamespace, *streamReconciler, int64) {
	w := newTrashWorld(t)
	f, err := secret.NewFernet(modelsTestFernetKey)
	if err != nil {
		t.Fatal(err)
	}
	w.d.Fernet = f
	w.d.Config.Jobs.Streams.GatewayURL = "http://gw:8000"
	w.d.Config.Jobs.Streams.NetworkPolicy = true
	enc, err := f.Encrypt("the broker's password")
	if err != nil {
		t.Fatal(err)
	}
	conn := w.mk("connections", row{"name": "Kafka", "project_id": w.folder, "db_type": "kafka", "host": "broker:9092",
		"username": "app", "password_encrypted": enc, "extra": `{"security": "sasl_plaintext"}`})
	rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/projects/%d/stream-consumers", w.folder), streamBody(conn, nil))
	if rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	id := int64(streamOut(t, rec.Body.Bytes())["id"].(float64))
	ns := newFakeNamespace()
	return w, ns, &streamReconciler{d: w.d, cluster: ns}, id
}

func (n *fakeNamespace) streamObjects(id int64) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	name := streams.Name("tabularia", id)
	out := []string{}
	for _, kind := range streamKinds {
		if n.objects[kind.Plural][name] != nil {
			out = append(out, kind.Plural)
		}
	}
	return out
}

func secretValue(obj kube.Obj, key string) string {
	b, _ := base64.StdEncoding.DecodeString(kube.Str(obj, "data", key))
	return string(b)
}

func TestAConsumerThatIsOnHasItsPodAndOneThatIsNotHasNothing(t *testing.T) {
	w, ns, r, id := streamLoopWorld(t)
	ctx := context.Background()
	name := streams.Name("tabularia", id)
	// a draft: nothing
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ns.streamObjects(id); len(got) != 0 {
		t.Fatalf("a draft has %v", got)
	}
	// started: a Secret with a token the catalog knows and the password, a Deployment, a policy
	if rec := w.call(w.editor, http.MethodPost, fmt.Sprintf("/stream-consumers/%d/start", id), nil); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ns.streamObjects(id), " "); got != "secrets networkpolicies deployments" {
		t.Fatalf("an active consumer has %s", got)
	}
	sec := ns.get("secrets", name)
	token := secretValue(sec, streams.SecretToken)
	var hash string
	if err := w.db.QueryRow(ctx, `SELECT coalesce(pod_token_hash, '') FROM stream_consumers WHERE id = $1`, id).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, streams.PodTokenPrefix) || !dataapiwire.SameHash(dataapiwire.Hash(token), hash) {
		t.Fatal("the Secret's token is not the one the catalog knows")
	}
	if secretValue(sec, streams.SecretPass) != "the broker's password" {
		t.Fatal("the Secret lacks the connection's password")
	}
	var cluster string
	if err := w.db.QueryRow(ctx, `SELECT cluster FROM stream_status WHERE consumer_id = $1 AND checked_at IS NOT NULL`, id).Scan(&cluster); err != nil ||
		!strings.Contains(cluster, `"wanted":1`) || !strings.Contains(cluster, `"ready":1`) {
		t.Fatalf("%s %v", cluster, err)
	}
	mark := kube.Str(ns.get("deployments", name), "spec", "template", "metadata", "annotations", streams.AnnotationSecret)
	// a second round: the same token, nothing rotated
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if secretValue(ns.get("secrets", name), streams.SecretToken) != token {
		t.Fatal("the token rotated without a start")
	}
	// the password changed in the connection: in the Secret, and the pod restarts
	enc, _ := w.d.Fernet.Encrypt("a new password")
	w.exec(`UPDATE connections SET password_encrypted = $1 WHERE id = (SELECT connection_id FROM stream_consumers WHERE id = $2)`, enc, id)
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if secretValue(ns.get("secrets", name), streams.SecretPass) != "a new password" || secretValue(ns.get("secrets", name), streams.SecretToken) != token {
		t.Fatal("the new password is not in the Secret, or the token changed with it")
	}
	if kube.Str(ns.get("deployments", name), "spec", "template", "metadata", "annotations", streams.AnnotationSecret) == mark {
		t.Fatal("the pod is not restarted with the new password")
	}
	// stopped and started again: a new token, the one before refused
	w.call(w.editor, http.MethodPost, fmt.Sprintf("/stream-consumers/%d/stop", id), nil)
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ns.streamObjects(id); len(got) != 0 {
		t.Fatalf("a stopped consumer has %v", got)
	}
	if err := w.db.QueryRow(ctx, `SELECT cluster FROM stream_status WHERE consumer_id = $1`, id).Scan(&cluster); err != nil || cluster != "{}" {
		t.Fatalf("a stopped consumer's cluster: %s %v", cluster, err)
	}
	w.call(w.editor, http.MethodPost, fmt.Sprintf("/stream-consumers/%d/start", id), nil)
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if secretValue(ns.get("secrets", name), streams.SecretToken) == token {
		t.Fatal("started again with the token of before")
	}
	// an object of a consumer the catalog does not run: removed; the image gone: everything
	ns.Apply(ctx, kube.Secrets, streams.Name("tabularia", 999), kube.Obj{"metadata": kube.Obj{"name": streams.Name("tabularia", 999),
		"labels": streams.Labels("tabularia", 999)}})
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if ns.get("secrets", streams.Name("tabularia", 999)) != nil {
		t.Fatal("an orphan was left")
	}
	w.d.Config.Jobs.Streams.Image = ""
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ns.streamObjects(id); len(got) != 0 {
		t.Fatalf("without the image the consumer still has %v", got)
	}
}

func TestWhatTheClusterRefusesIsKeptForThePage(t *testing.T) {
	w, ns, r, id := streamLoopWorld(t)
	ctx := context.Background()
	w.call(w.editor, http.MethodPost, fmt.Sprintf("/stream-consumers/%d/start", id), nil)
	ns.refuse["deployments"] = errors.New("exceeded quota: pods")
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	var cluster string
	if err := w.db.QueryRow(ctx, `SELECT cluster FROM stream_status WHERE consumer_id = $1`, id).Scan(&cluster); err != nil {
		t.Fatal(err)
	}
	var s streams.ClusterStatus
	if json.Unmarshal([]byte(cluster), &s) != nil || !strings.Contains(s.Error, "the Deployment: exceeded quota") {
		t.Fatalf("%s", cluster)
	}
	// a password the key cannot read: said, nothing applied for it
	delete(ns.refuse, "deployments")
	w.exec(`UPDATE connections SET password_encrypted = 'not a token' WHERE id = (SELECT connection_id FROM stream_consumers WHERE id = $1)`, id)
	if err := r.round(ctx); err != nil {
		t.Fatal(err)
	}
	if err := w.db.QueryRow(ctx, `SELECT cluster FROM stream_status WHERE consumer_id = $1`, id).Scan(&cluster); err != nil ||
		!strings.Contains(cluster, "the connection's password cannot be read") {
		t.Fatalf("%s %v", cluster, err)
	}
}
