package api

import (
	"strings"

	"github.com/JumpAsAService/Tabularia/gateway-go/internal/connpayload"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/dbtls"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/kafkaconn"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/mlflowconn"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pyjson"
	"github.com/JumpAsAService/Tabularia/gateway-go/internal/pystr"
)

// A stored secret never follows a connection. CONNECT is enough to edit one and to test it, and
// whoever has it does not know the password: were the address changed and the password kept, the
// next test would hand it to a server of theirs. SFTP, API, MLflow and Kafka say on their own
// what «another server» is for them (their credentials and addresses have a form of their own);
// the kinds here have a host, a port and a user. What weakens the encryption the password
// travels in is one rule for every kind.

// movedKinds are the kinds whose address is host, port and username. Not here: gsheets, whose
// host comes from the key itself; sharepoint, whose secret goes to Microsoft's address only,
// never to the site of the connection.
var movedKinds = map[string]bool{"postgresql": true, "mysql": true, "mariadb": true, "clickhouse": true, "trino": true, "oracle": true,
	"sqlserver": true, "smtp": true, "s3": true}

const (
	secretMovedDetail = "A new host, port or user needs the password typed again"
	weakerTLSDetail   = "A weaker encryption, or another certificate authority, needs the password typed again"
	secretKindDetail  = "Another kind of authentication needs the password or token typed again"
)

// addressMoved says whether an edit points the stored password at another server or user. A nil
// field is one the edit does not touch.
func addressMoved(before *connpayload.Conn, host *string, port any, username *string) bool {
	if !movedKinds[before.DBType] {
		return false
	}
	var held any
	if before.Port != nil {
		held = *before.Port
	}
	return (host != nil && !strings.EqualFold(pystr.Strip(*host), pystr.Strip(before.Host))) ||
		(port != nil && !pyjson.Equal(portParam(port), held)) ||
		(username != nil && *username != before.Username)
}

// protection is how a connection's encryption guards its password: the higher the better, and
// the authority the certificate is verified against ("": the system's). legacy: a database
// connection saved before the choice, where each driver does as it did.
type protection struct {
	level     int
	authority string
	legacy    bool
}

const (
	inClear    = iota // nothing, or what whoever is in between can take away
	unverified        // encrypted, to whoever answers
	verified
)

func protectionOf(dbType, host, extra string) protection {
	switch dbType {
	case "smtp":
		if connpayload.SMTPOptions(extra).Value("tls") == "none" {
			return protection{level: inClear}
		}
		return protection{level: verified}
	case "kafka":
		o := kafkaconn.ParseOptions(host, extra)
		return protectionBy(o.TLS(), o.VerifyTLS, o.CACert)
	case "mlflow": // http or https is the address's, which mlflowMoved looks at
		o := mlflowconn.ParseOptions(extra)
		return protectionBy(true, o.VerifyTLS, o.CACert)
	}
	mode := dbtls.Mode(dbType, extra)
	ca, _ := dbtls.EngineOptions(dbType, extra).Value("ca_cert").(string)
	p := protectionBy(mode == "verify" || mode == "trust", mode == "verify", ca)
	p.legacy = mode == ""
	return p
}

func protectionBy(tls, verify bool, authority string) protection {
	switch {
	case !tls:
		return protection{level: inClear}
	case !verify:
		return protection{level: unverified}
	}
	return protection{level: verified, authority: strings.TrimSpace(authority)}
}

// weakerTLS says whether other options would send the stored password less protected: not
// encrypted, encrypted without verifying who answers, or verified against an authority the edit
// itself brings.
func weakerTLS(before *connpayload.Conn, extra string) bool {
	was, now := protectionOf(before.DBType, before.Host, before.Extra), protectionOf(before.DBType, before.Host, extra)
	if was.legacy {
		// some drivers verified on their own (ClickHouse and Trino over HTTPS): only «verify» is
		// surely no less than that
		return !now.legacy && (now.level < verified || now.authority != "")
	}
	return now.level < was.level || (was.level == verified && now.authority != "" && now.authority != was.authority)
}
