package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/auth"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/connpayload"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kafkaconn"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyd"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/server"
)

// The `kafka` kind of connection (docs/specs/stream-connection.md): the bootstrap servers in
// host, SASL's user and password, extra = {security, mechanism, verify_tls, ca_cert}. The gateway
// tests it itself (package kafkaconn), lists its topics and reads a sample of one; nothing of it
// reaches the engine.

func init() {
	register("connections_kafka", func(d *Deps) []server.Route {
		authed := func(pattern string, fn authedFunc) server.Route {
			return server.Route{Method: http.MethodPost, Pattern: pattern, Handler: server.Authed(d.Auth, pattern, fn)}
		}
		return []server.Route{
			authed("/connections/{conn_id}/kafka/topics", kafkaTopics(d)),
			authed("/connections/{conn_id}/kafka/sample", kafkaSample(d)),
		}
	})
}

// kafkaOptionError is validExtra's check of the kind's options.
func kafkaOptionError(data pyjson.Object) string { return kafkaconn.OptionError(data) }

// checkKafka is the check of a connection's fields: its servers; with SASL, its user and its
// secret.
func checkKafka(host, username, extra string, hasSecret bool) *auth.Refusal {
	if _, e := kafkaconn.Servers(host); e != "" {
		return unprocessable("Kafka: " + e)
	}
	if o := kafkaconn.ParseOptions(host, extra); o.SASL() {
		if strings.TrimSpace(username) == "" {
			return unprocessable("Kafka: SASL needs the user")
		}
		if !hasSecret {
			return unprocessable("Kafka: SASL needs the password")
		}
	}
	return nil
}

// kafkaHost is the servers as they are stored: one host:port after the other, a comma between.
func kafkaHost(host string) string {
	list, _ := kafkaconn.Servers(host)
	return strings.Join(list, ",")
}

// kafkaMoved says whether an edit points the stored password somewhere it was not given for:
// other servers, another user, another mechanism. It then has to be typed again.
func kafkaMoved(before *connpayload.Conn, host, username, extra string) bool {
	b, a := kafkaconn.ParseOptions(before.Host, before.Extra), kafkaconn.ParseOptions(host, extra)
	return strings.Join(b.Servers, ",") != strings.Join(a.Servers, ",") || strings.TrimSpace(before.Username) != strings.TrimSpace(username) ||
		b.Mechanism != a.Mechanism
}

// kafkaAuditDetail says in the audit what weakens a connection: TLS not verified, SASL in clear.
func kafkaAuditDetail(d pyjson.Object, host, extra string) pyjson.Object {
	o := kafkaconn.ParseOptions(host, extra)
	d = append(d, pyjson.KV{Key: "security", Value: o.Security})
	if o.TLS() && !o.VerifyTLS {
		d = append(d, pyjson.KV{Key: "tls_verification", Value: "off"})
	}
	return d
}

// kafkaTested is a test's answer: 200 whether the brokers answered or not (the code is what the
// interface words in the person's language).
func kafkaTested(got *kafkaconn.Tested, f *kafkaconn.Failure) pyjson.Object {
	if f != nil {
		return pyjson.Object{{Key: "ok", Value: false}, {Key: "code", Value: f.Code}, {Key: "detail", Value: f.Detail}}
	}
	return pyjson.Object{{Key: "ok", Value: true}, {Key: "brokers", Value: int64(got.Brokers)}, {Key: "cluster_id", Value: got.ClusterID},
		{Key: "topics", Value: int64(got.Topics)}}
}

// answerKafkaTest tests a connection's options with its user and its password in clear.
func answerKafkaTest(w http.ResponseWriter, r *http.Request, host, username, password, extra string) {
	o := kafkaconn.ParseOptions(host, extra)
	if !o.SASL() {
		username, password = "", ""
	}
	server.JSON(w, http.StatusOK, kafkaTested(kafkaconn.Test(r.Context(), o, username, password)))
}

// kafkaSecret is a saved connection's password in clear ("" when it has none).
func kafkaSecret(d *Deps, conn *connpayload.Conn) (string, error) {
	if conn.PasswordEncrypted == "" {
		return "", nil
	}
	if d.Fernet == nil {
		return "", errEncrypt
	}
	return d.Fernet.Decrypt(conn.PasswordEncrypted)
}

// testSavedKafka tests a saved connection: its password decrypted here, the options of the form
// (a change not saved yet) when sent.
func testSavedKafka(d *Deps, w http.ResponseWriter, r *http.Request, conn *connpayload.Conn, extra *string) {
	use := conn.Extra
	if extra != nil {
		raw, ref := validExtra(extra, "kafka")
		if ref != nil {
			server.Refuse(w, ref)
			return
		}
		use = raw
	}
	secret, err := kafkaSecret(d, conn)
	if err != nil {
		fail500(d, w, "connections", err)
		return
	}
	answerKafkaTest(w, r, conn.Host, conn.Username, secret, use)
}

// kafkaConnection is the connection of the path, a Kafka one, used with CONNECT, and its
// options and password.
func kafkaConnection(d *Deps, w http.ResponseWriter, r *http.Request, p *auth.Principal) (*connpayload.Conn, kafkaconn.Options, string, bool) {
	var ps pyd.Params
	v := ps.Path("conn_id", r.PathValue("conn_id"), pyd.Int())
	if !validated(w, &ps) {
		return nil, kafkaconn.Options{}, "", false
	}
	conn, done := usedConnection(d, w, r, p, v)
	if done {
		return nil, kafkaconn.Options{}, "", false
	}
	if conn.DBType != "kafka" {
		server.Refuse(w, unprocessable("This is not a Kafka connection"))
		return nil, kafkaconn.Options{}, "", false
	}
	secret, err := kafkaSecret(d, conn)
	if err != nil {
		fail500(d, w, "connections", err)
		return nil, kafkaconn.Options{}, "", false
	}
	o := kafkaconn.ParseOptions(conn.Host, conn.Extra)
	if !o.SASL() {
		secret = ""
	}
	return conn, o, secret, true
}

// kafkaFailed answers what the brokers did not do: 502, with the code the interface words.
func kafkaFailed(w http.ResponseWriter, f *kafkaconn.Failure) {
	server.JSON(w, http.StatusBadGateway, kafkaFailureOut{Detail: kafkaFailureDetail{Code: f.Code, Message: f.Detail}})
}

// kafkaBody reads a JSON body into v; an empty body leaves v as it is.
func kafkaBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := decodeJSON(r, v); err != nil && !errors.Is(err, io.EOF) {
		detail(w, http.StatusUnprocessableEntity, "The request is not valid JSON")
		return false
	}
	return true
}

// kafkaTopicsIn and kafkaSampleIn are the bodies of the two routes (named so that the reference
// draws its schemas from them).
type kafkaTopicsIn struct {
	Internal bool `json:"internal"`
}

type kafkaSampleIn struct {
	Topic string `json:"topic"`
	From  string `json:"from"`
	Count int    `json:"count"`
}

// POST /connections/{conn_id}/kafka/topics, {"internal": false}: the topics, by name.
func kafkaTopics(d *Deps) authedFunc {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		var in kafkaTopicsIn
		if !kafkaBody(w, r, &in) {
			return
		}
		conn, o, secret, ok := kafkaConnection(d, w, r, p)
		if !ok {
			return
		}
		list, f := kafkaconn.Topics(r.Context(), o, conn.Username, secret, in.Internal)
		if f != nil {
			kafkaFailed(w, f)
			return
		}
		server.JSON(w, http.StatusOK, kafkaTopicsOut{Topics: list})
	}
}

// POST /connections/{conn_id}/kafka/sample, {"topic", "from": "oldest"|"newest", "count"}: a few
// messages of a topic, and the columns they propose. No group, nothing committed.
func kafkaSample(d *Deps) authedFunc {
	return func(w http.ResponseWriter, r *http.Request, p *auth.Principal) {
		in := kafkaSampleIn{From: "oldest", Count: 20}
		if !kafkaBody(w, r, &in) {
			return
		}
		in.Topic = strings.TrimSpace(in.Topic)
		switch {
		case in.Topic == "" || len(in.Topic) > 249:
			detail(w, http.StatusUnprocessableEntity, "Name the topic (at most 249 characters)")
			return
		case in.From != "oldest" && in.From != "newest":
			detail(w, http.StatusUnprocessableEntity, "from must be oldest or newest")
			return
		case in.Count < 1 || in.Count > kafkaconn.MaxSample:
			detail(w, http.StatusUnprocessableEntity, "count must be from 1 to 50")
			return
		}
		conn, o, secret, ok := kafkaConnection(d, w, r, p)
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), kafkaconn.TestTimeout+kafkaconn.SampleTimeout)
		defer cancel()
		got, f := kafkaconn.Sample(ctx, o, conn.Username, secret, in.Topic, in.From, in.Count)
		if f != nil {
			kafkaFailed(w, f)
			return
		}
		server.JSON(w, http.StatusOK, got)
	}
}
