package kafkaconn

import (
	"context"
	"os"
	"testing"
)

// Against a real broker, when one is named (the CI has none and skips these):
//
//	KAFKA_TEST_BROKERS        host:port of a plain listener, with a topic «orders» holding JSON objects
//	KAFKA_TEST_SASL_BROKERS   host:port of a SASL PLAIN listener of the same cluster
//	KAFKA_TEST_SASL_USER, KAFKA_TEST_SASL_PASSWORD   its credentials
func TestAgainstARealBroker(t *testing.T) {
	plainSeeds := os.Getenv("KAFKA_TEST_BROKERS")
	if plainSeeds == "" {
		t.Skip("KAFKA_TEST_BROKERS not set")
	}
	ctx := context.Background()
	plain := ParseOptions(plainSeeds, `{"security": "plaintext"}`)
	if got, f := Test(ctx, plain, "", ""); f != nil || got.Brokers < 1 || got.ClusterID == "" {
		t.Fatalf("plain: %+v %v", got, f)
	}
	topics, f := Topics(ctx, plain, "", "", false)
	found := false
	for _, x := range topics {
		found = found || x.Name == "orders"
		if Internal(x.Name) {
			t.Errorf("an internal topic listed: %s", x.Name)
		}
	}
	if f != nil || !found {
		t.Fatalf("topics: %+v %v", topics, f)
	}
	s, f := Sample(ctx, plain, "", "", "orders", "newest", 10)
	if f != nil || len(s.Messages) != 10 || !s.AnyJSON || len(s.Columns) == 0 {
		t.Fatalf("a sample: %+v %v", s, f)
	}
	if _, f := Test(ctx, ParseOptions(plainSeeds, `{"security": "tls"}`), "", ""); f == nil || f.Code != "tls" {
		t.Fatalf("TLS to a plain listener: %v", f)
	}

	saslSeeds := os.Getenv("KAFKA_TEST_SASL_BROKERS")
	if saslSeeds == "" {
		return
	}
	user, password := os.Getenv("KAFKA_TEST_SASL_USER"), os.Getenv("KAFKA_TEST_SASL_PASSWORD")
	sasl := ParseOptions(saslSeeds, `{"security": "sasl_plaintext", "mechanism": "PLAIN"}`)
	if got, f := Test(ctx, sasl, user, password); f != nil || got.Brokers < 1 {
		t.Fatalf("SASL, the right password: %+v %v", got, f)
	}
	if _, f := Test(ctx, sasl, user, "not the password"); f == nil || f.Code != "auth" {
		t.Fatalf("SASL, a wrong password: %v", f)
	}
	if _, f := Test(ctx, ParseOptions(saslSeeds, `{"security": "plaintext"}`), "", ""); f == nil || f.Code != "auth" {
		t.Fatalf("no SASL to a SASL listener: %v", f)
	}
	if s, f := Sample(ctx, sasl, user, password, "orders", "oldest", 5); f != nil || len(s.Messages) != 5 {
		t.Fatalf("a sample over SASL: %+v %v", s, f)
	}
}
