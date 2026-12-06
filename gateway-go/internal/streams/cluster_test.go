package streams

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/config"
)

// The objects of a consumer that is on, without a cluster. What is defended: one pod, never two
// at once; its token and its password only in the Secret; a change of either restarts it; the
// policy lets nothing in and only what is listed out.

func streamPodsConfig() config.StreamPods {
	return config.StreamPods{Namespace: "scripts", Release: "tabularia", Image: "registry/tabularia-stream:1.5.3",
		ImagePullPolicy: "IfNotPresent", ImagePullSecrets: []string{"pull"}, GatewayURL: "http://gw:8000", NetworkPolicy: true,
		Egress: []any{map[string]any{"ports": []any{map[string]any{"port": 9092}}}}}
}

func TestTheNamesAndLabelsOfAConsumersObjects(t *testing.T) {
	if got := Name("tabularia", 12); got != "tabularia-stream-12" {
		t.Fatal(got)
	}
	if got := Name(strings.Repeat("r", 70), 12); len(got) != 63 || !strings.HasSuffix(got, "-stream-12") {
		t.Fatalf("%q", got)
	}
	labels := Labels("tabularia", 12)
	if ParseID(labels) != 12 || ParseID(map[string]any{LabelID: "x"}) != 0 || ParseID(nil) != 0 {
		t.Fatal("the id from the labels")
	}
	if Selector("tabularia") != "app.kubernetes.io/instance=tabularia,app.kubernetes.io/component=stream-consumer" {
		t.Fatal(Selector("tabularia"))
	}
}

func TestARuntimeTakesItsDefaultsForWhatIsNotAQuantity(t *testing.T) {
	if rt := ParseRuntime(""); rt != (Runtime{DefaultCPU, DefaultMemory, DefaultDisk}) {
		t.Fatalf("%+v", rt)
	}
	if rt := ParseRuntime(`{"cpu": "2", "memory": "1Gi", "disk": "10Gi"}`); rt != (Runtime{"2", "1Gi", "10Gi"}) {
		t.Fatalf("%+v", rt)
	}
	if rt := ParseRuntime(`{"cpu": "lots", "memory": "-1", "disk": "5 Gi"}`); rt != (Runtime{DefaultCPU, DefaultMemory, DefaultDisk}) {
		t.Fatalf("%+v", rt)
	}
}

func TestAConsumersPodIsOneAndHoldsNoSecretOutsideItsSecret(t *testing.T) {
	c := streamPodsConfig()
	w := PodWant{ID: 7, Token: "tsp_the-token", Password: "the-password", Runtime: ParseRuntime("")}
	dep := Deployment(c, w)
	raw, _ := json.Marshal(dep)
	text := string(raw)
	for _, secret := range []string{"tsp_the-token", "the-password"} {
		if strings.Contains(text, secret) {
			t.Fatalf("the Deployment holds a secret: %s", text)
		}
	}
	spec := dep["spec"].(map[string]any)
	if spec["replicas"] != 1 || spec["strategy"].(map[string]any)["type"] != "Recreate" {
		t.Fatalf("%v", spec)
	}
	for _, want := range []string{`"STREAM__CONSUMER_ID","value":"7"`, `"STREAM__GATEWAY_URL","value":"http://gw:8000"`,
		`"secretKeyRef":{"key":"pod-token","name":"tabularia-stream-7"}`, `"secretKeyRef":{"key":"password","name":"tabularia-stream-7"}`,
		`"readOnlyRootFilesystem":true`, `"automountServiceAccountToken":false`, `"terminationGracePeriodSeconds":90`,
		`"imagePullSecrets":[{"name":"pull"}]`, `"image":"registry/tabularia-stream:1.5.3"`, `"memory":"256Mi"`,
		`"ephemeral-storage":"2Gi"`, `"ephemeral-storage":"2304Mi"`, `"sizeLimit":"2Gi"`} {
		if !strings.Contains(text, want) {
			t.Errorf("the Deployment lacks %s", want)
		}
	}
	sec, _ := json.Marshal(Secret(c, w))
	if !strings.Contains(string(sec), `"password":"the-password"`) || !strings.Contains(string(sec), `"pod-token":"tsp_the-token"`) {
		t.Fatalf("%s", sec)
	}
	// a new password, or a new token, restarts the pod
	mark := func(w PodWant) any {
		return Deployment(c, w)["spec"].(map[string]any)["template"].(map[string]any)["metadata"].(map[string]any)["annotations"].(map[string]any)[AnnotationSecret]
	}
	other := w
	other.Password = "another"
	again := w
	again.Token = "tsp_another"
	if mark(w) == mark(other) || mark(w) == mark(again) || mark(w) != mark(w) {
		t.Fatal("the pod's fingerprint does not follow its token and its password")
	}
}

func TestAConsumersPolicyLetsNothingInAndOnlyWhatIsListedOut(t *testing.T) {
	c := streamPodsConfig()
	np := NetworkPolicy(c, 7)
	raw, _ := json.Marshal(np)
	text := string(raw)
	if !strings.Contains(text, `"ingress":[]`) || !strings.Contains(text, `"port":53`) || !strings.Contains(text, `"port":9092`) {
		t.Fatalf("%s", text)
	}
	c.NetworkPolicy = false
	if NetworkPolicy(c, 7) != nil {
		t.Fatal("a policy with the policies off")
	}
}
