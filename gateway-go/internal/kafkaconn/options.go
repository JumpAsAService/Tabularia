// Package kafkaconn is the `kafka` kind of connection (docs/specs/stream-connection.md): how a
// connection becomes a client of its brokers (the servers, TLS, SASL), and what a person does
// with it before a consumer exists: test it, list its topics, look at a sample of a topic.
//
// host = the bootstrap servers («host:port,host:port»), username and the password = SASL's,
// extra = {security, mechanism, verify_tls, ca_cert}. The consumers' pods build their client
// from the same options (ClientOpts), so what a test says is what a pod will do.
package kafkaconn

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dbtls"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/egress"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
)

// Securities are extra.security's values: how the brokers are reached.
var Securities = []string{"plaintext", "tls", "sasl_plaintext", "sasl_tls"}

// Mechanisms are extra.mechanism's values, for a security with SASL.
var Mechanisms = []string{"PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512"}

// MaxServers is how many bootstrap servers a connection names at most.
const MaxServers = 20

// Options are a connection's: its servers and its extra.
type Options struct {
	Servers   []string
	Security  string
	Mechanism string
	VerifyTLS bool
	CACert    string
}

// TLS says whether the brokers are reached over TLS.
func (o Options) TLS() bool { return o.Security == "tls" || o.Security == "sasl_tls" }

// SASL says whether the client authenticates with SASL.
func (o Options) SASL() bool { return o.Security == "sasl_plaintext" || o.Security == "sasl_tls" }

func in(v string, list []string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

// Servers reads the bootstrap servers; the sentence says what is wrong with them, "" when nothing.
func Servers(host string) ([]string, string) {
	var out []string
	for _, s := range strings.Split(host, ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		h, p, err := net.SplitHostPort(s)
		if err != nil || strings.TrimSpace(h) == "" || strings.Contains(s, "://") {
			return nil, "each server is host:port (" + s + " is not)"
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return nil, "the port of " + s + " is not one from 1 to 65535"
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, "name at least one server, host:port"
	}
	if len(out) > MaxServers {
		return nil, "name at most " + strconv.Itoa(MaxServers) + " servers"
	}
	return out, ""
}

// ParseOptions reads what is stored, leniently: a value that is not one of its kind's takes the
// default (tls, PLAIN, verified).
func ParseOptions(host, extra string) Options {
	o := Options{Security: "tls", Mechanism: "PLAIN", VerifyTLS: true}
	o.Servers, _ = Servers(host)
	if strings.TrimSpace(extra) == "" {
		return o
	}
	var raw map[string]any
	if json.Unmarshal([]byte(extra), &raw) != nil {
		return o
	}
	if s, ok := raw["security"].(string); ok && in(s, Securities) {
		o.Security = s
	}
	if s, ok := raw["mechanism"].(string); ok && in(s, Mechanisms) {
		o.Mechanism = s
	}
	if v, ok := raw["verify_tls"].(bool); ok {
		o.VerifyTLS = v
	}
	if s, ok := raw["ca_cert"].(string); ok && o.VerifyTLS {
		o.CACert = strings.TrimSpace(s)
	}
	return o
}

// OptionError is the check of extra's values before they are stored: the sentence, "" when none.
func OptionError(data pyjson.Object) string {
	security := "tls"
	if v, has := data.Get("security"); has && v != nil && v != "" {
		s, ok := v.(string)
		if !ok || !in(s, Securities) {
			return "security must be plaintext, tls, sasl_plaintext or sasl_tls"
		}
		security = s
	}
	if v, has := data.Get("mechanism"); has && v != nil && v != "" {
		s, ok := v.(string)
		if !ok || !in(s, Mechanisms) {
			return "mechanism must be PLAIN, SCRAM-SHA-256 or SCRAM-SHA-512"
		}
	}
	verify := true
	if v, has := data.Get("verify_tls"); has && v != nil {
		b, ok := v.(bool)
		if !ok {
			return "verify_tls must be true or false"
		}
		verify = b
	}
	tlsOn := security == "tls" || security == "sasl_tls"
	if !verify && !tlsOn {
		return "verify_tls is about TLS: turn it off only with tls or sasl_tls"
	}
	if ca := data.Value("ca_cert"); ca != nil && ca != "" {
		text, ok := ca.(string)
		if !ok {
			return "The certificate authority must be text (PEM)"
		}
		if !tlsOn {
			return "The certificate authority is used only with TLS: choose tls or sasl_tls, or leave it empty"
		}
		if !verify {
			return "The certificate authority is used only to verify: turn the verification on, or leave it empty"
		}
		if e := dbtls.CAError(text); e != "" {
			return e
		}
	}
	return ""
}

// ForbiddenAddress says whether an address is one the gateway does not call: the egress proxy's
// rule (loopback, link-local, the clouds' metadata service…), as for an MLflow server. The
// private ranges stay allowed: brokers in the cluster or on the company's network are the
// ordinary case. The tests, whose broker listens on a local port, replace it.
var ForbiddenAddress = egress.Forbidden

// errForbiddenAddress is what a dial to a forbidden address says.
var errForbiddenAddress = errors.New("the address of the broker is not one Tabularia calls (loopback, link-local or metadata)")

// DialTimeout is how long one connection to one broker may take.
const DialTimeout = 5 * time.Second

// dialer refuses a forbidden address once the name is resolved, at the moment of connecting: a
// broker's metadata names the other brokers, and a name that changes its answer between a check
// and the call (DNS rebinding) gets no chance either.
func dialer() *net.Dialer {
	return &net.Dialer{Timeout: DialTimeout, KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || ForbiddenAddress(ap.Addr()) {
				return errForbiddenAddress
			}
			return nil
		}}
}

// TLSConfig is the client's TLS: at least 1.2; the connection's authority, when it has one,
// instead of the system's; no verification when asked (a test cluster's own certificate).
func (o Options) TLSConfig() (*tls.Config, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if !o.VerifyTLS {
		cfg.InsecureSkipVerify = true //nolint:gosec // asked for in the connection, with the form's warning
		return cfg, nil
	}
	if o.CACert != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(o.CACert)) {
			return nil, errors.New("the certificate authority is not a PEM certificate")
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}

// HandshakeError is a TLS handshake that did not complete: refused, or not answered at all (the
// broker does not speak TLS on that port).
type HandshakeError struct{ Err error }

func (e *HandshakeError) Error() string { return "TLS handshake: " + e.Err.Error() }
func (e *HandshakeError) Unwrap() error { return e.Err }

// ClientOpts are a client's options for the connection: its servers, the guarded dialer, TLS
// and SASL as asked, and short timeouts (a person waits for the answer).
func (o Options) ClientOpts(username, password string) ([]kgo.Opt, error) {
	if len(o.Servers) == 0 {
		return nil, errors.New("the connection names no server")
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(o.Servers...),
		kgo.ClientID("tabularia"),
		kgo.DialTimeout(DialTimeout),
		kgo.RequestRetries(1),
		kgo.RetryTimeout(4 * time.Second),
		kgo.RequestTimeoutOverhead(5 * time.Second),
	}
	d := dialer()
	if o.TLS() {
		cfg, err := o.TLSConfig()
		if err != nil {
			return nil, err
		}
		// the dial is ours (the guard), and TLS over it: franz-go's DialTLSConfig would dial by itself
		opts = append(opts, kgo.Dialer(func(ctx context.Context, network, host string) (net.Conn, error) {
			c := cfg.Clone()
			if c.ServerName == "" {
				if h, _, err := net.SplitHostPort(host); err == nil {
					c.ServerName = h
				}
			}
			raw, err := d.DialContext(ctx, network, host)
			if err != nil {
				return nil, err
			}
			// the handshake within its own time: a plain listener does not answer a TLS hello at all
			hctx, cancel := context.WithTimeout(ctx, DialTimeout)
			defer cancel()
			conn := tls.Client(raw, c)
			if err := conn.HandshakeContext(hctx); err != nil {
				_ = raw.Close()
				return nil, &HandshakeError{Err: err}
			}
			return conn, nil
		}))
	} else {
		opts = append(opts, kgo.Dialer(d.DialContext))
	}
	if o.SASL() {
		switch o.Mechanism {
		case "SCRAM-SHA-256":
			opts = append(opts, kgo.SASL(scram.Auth{User: username, Pass: password}.AsSha256Mechanism()))
		case "SCRAM-SHA-512":
			opts = append(opts, kgo.SASL(scram.Auth{User: username, Pass: password}.AsSha512Mechanism()))
		default:
			opts = append(opts, kgo.SASL(plain.Auth{User: username, Pass: password}.AsMechanism()))
		}
	}
	return opts, nil
}
