package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The e-mail names a person: stored in lower case, one account per e-mail whatever its case, found at the sign-in whatever
// case it is typed in, and taken from an IdP only where the IdP vouches for it.

func TestAnEmailIsOneAccountWhateverItsCase(t *testing.T) {
	w := newSemanticWorld(t)
	const password = "a long enough password, 2026"
	w.d.Config.JWTSecret, w.d.Config.JWTAlgorithm = []byte(trashSecret), "HS256"
	rec := w.call(w.admin, http.MethodPost, "/users", map[string]any{"email": "Anna.Rossi@Example.com", "password": password, "full_name": "Anna"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("creating: %d %s", rec.Code, rec.Body)
	}
	if got := w.text(`SELECT email FROM users WHERE full_name = 'Anna'`); got != "anna.rossi@example.com" {
		t.Errorf("the e-mail is kept as %q", got)
	}
	for _, variant := range []string{"ANNA.ROSSI@EXAMPLE.COM", "anna.rossi@example.com", " Anna.Rossi@example.com "} {
		rec := w.call(w.admin, http.MethodPost, "/users", map[string]any{"email": variant, "password": password})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already registered") {
			t.Errorf("a second account as %q: %d %s", variant, rec.Code, rec.Body)
		}
	}
	if n := w.count(`SELECT count(*) FROM users WHERE lower(email) = 'anna.rossi@example.com'`); n != 1 {
		t.Errorf("%d accounts", n)
	}
	// the sign-in finds the same account whatever case it is typed in
	for _, typed := range []string{"anna.rossi@example.com", "ANNA.ROSSI@EXAMPLE.COM", "Anna.Rossi@Example.com"} {
		rec := w.anon(http.MethodPost, "/auth/login", map[string]any{"email": typed, "password": password})
		if rec.Code != http.StatusOK {
			t.Errorf("signing in as %q: %d %s", typed, rec.Code, rec.Body)
		}
	}
	if rec := w.anon(http.MethodPost, "/auth/login", map[string]any{"email": "ANNA.ROSSI@EXAMPLE.COM", "password": "wrong, and long enough"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("a wrong password: %d", rec.Code)
	}
}

// anon is a request of nobody signed in.
func (w *semanticWorld) anon(method, path string, body any) *httptest.ResponseRecorder {
	w.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		w.t.Fatal(err)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "192.0.2.77:5555"
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	return rec
}

func claimsOf(email, subject string, verified any) map[string]any {
	c := map[string]any{"iss": "https://idp.example.com", "sub": subject, "name": "Person"}
	if email != "" {
		c["email"] = email
	}
	if verified != nil {
		c["email_verified"] = verified
	}
	return c
}

func TestTheEmailOfASignInIsTakenOnlyWhereTheIdPVouchesForIt(t *testing.T) {
	w := newSemanticWorld(t)
	ctx := w.ctx
	said := func(err error) string {
		var e *ssoError
		if errors.As(err, &e) {
			return e.code + ": " + e.message
		}
		return "no error"
	}
	provision := func(cfg oidcCfg, claims map[string]any) (int64, string, error) {
		u, _, err := provisionAndSync(ctx, w.d, cfg, claims, map[string]bool{}, true)
		if err != nil {
			return 0, "", err
		}
		return u.ID, u.Email, nil
	}
	// not verified: no account is made
	for _, v := range []any{nil, false, "false"} {
		if _, _, err := provision(oidcCfg{}, claimsOf("New@Example.com", "sub-new", v)); !strings.HasPrefix(said(err), "email_unverified: ") ||
			!strings.Contains(said(err), "no account is created") {
			t.Errorf("email_verified %v: %s", v, said(err))
		}
	}
	if n := w.count(`SELECT count(*) FROM users WHERE lower(email) = 'new@example.com'`); n != 0 {
		t.Fatalf("%d accounts made from an e-mail nobody vouched for", n)
	}
	// verified: made, in lower case, and the same person signing in again, in another case, is the same account
	id, email, err := provision(oidcCfg{}, claimsOf("New@Example.com", "sub-new", true))
	if err != nil || email != "new@example.com" {
		t.Fatalf("verified: %v %q", err, email)
	}
	if again, _, err := provision(oidcCfg{}, claimsOf("NEW@EXAMPLE.COM", "sub-new", true)); err != nil || again != id {
		t.Errorf("again: %v %d, want %d", err, again, id)
	}
	// a person already known by the IdP's subject keeps their address when the token's is not vouched for, and signs in all the same
	if got, email, err := provision(oidcCfg{}, claimsOf("someone.else@example.com", "sub-new", false)); err != nil || got != id || email != "new@example.com" {
		t.Errorf("an unverified change: %v %d %q", err, got, email)
	}
	if got := w.text(`SELECT email FROM users WHERE id = $1`, id); got != "new@example.com" {
		t.Errorf("the account was renamed to %q", got)
	}
	// verified, the change is made
	if _, email, err := provision(oidcCfg{}, claimsOf("moved@example.com", "sub-new", true)); err != nil || email != "moved@example.com" {
		t.Errorf("a verified change: %v %q", err, email)
	}
	// the user name and the UPN are no address unless the installation says so
	claims := map[string]any{"iss": "https://idp.example.com", "sub": "sub-upn", "upn": "Pat@Example.com"}
	if _, _, err := provision(oidcCfg{}, claims); !strings.HasPrefix(said(err), "no_email: ") {
		t.Errorf("a UPN with no setting: %s", said(err))
	}
	if _, email, err := provision(oidcCfg{EmailFromUsername: true}, claims); err != nil || email != "pat@example.com" {
		t.Errorf("a UPN where the installation says so: %v %q", err, email)
	}
	// a domain restriction cannot be checked on an address nobody vouches for
	if _, _, err := provision(oidcCfg{AllowedEmailDomains: "example.com"}, claimsOf("x@example.com", "sub-dom", false)); !strings.HasPrefix(said(err), "email_unverified: ") {
		t.Errorf("a domain on an unverified address: %s", said(err))
	}
	// a person the IdP already linked keeps entering: with no e-mail in the token (Entra ID), with one nobody vouches for, and
	// where a domain restriction is configured (it is checked on the address the account has)
	noEmail := map[string]any{"iss": "https://idp.example.com", "sub": "sub-new"}
	if got, email, err := provision(oidcCfg{}, noEmail); err != nil || got != id || email != "moved@example.com" {
		t.Errorf("a linked person, no e-mail in the token: %v %d %q", err, got, email)
	}
	if got, _, err := provision(oidcCfg{AllowedEmailDomains: "example.com"}, claimsOf("other@elsewhere.org", "sub-new", false)); err != nil || got != id {
		t.Errorf("a linked person, unverified e-mail, domain restriction: %v %d", err, got)
	}
	if _, _, err := provision(oidcCfg{AllowedEmailDomains: "elsewhere.org"}, noEmail); !strings.HasPrefix(said(err), "not_allowed: ") {
		t.Errorf("the saved address is checked against the domains: %s", said(err))
	}
	// with the flag on, an unverified e-mail gives way to the UPN
	both := map[string]any{"iss": "https://idp.example.com", "sub": "sub-both", "email": "x@example.com", "email_verified": false, "upn": "Real@Example.com"}
	if _, email, err := provision(oidcCfg{EmailFromUsername: true}, both); err != nil || email != "real@example.com" {
		t.Errorf("the UPN after an unverified e-mail: %v %q", err, email)
	}
	// a linked person whose verified address moves to a domain that is not admitted is refused, as at the sign-in
	if _, _, err := provision(oidcCfg{AllowedEmailDomains: "example.com"}, claimsOf("pat@elsewhere.org", "sub-new", true)); !strings.HasPrefix(said(err), "not_allowed: ") {
		t.Errorf("a rename to another domain: %s", said(err))
	}
	// an unverified address does not link an account that exists either (as before)
	w.mk("users", row{"email": "linked@example.com", "full_name": "L", "is_active": true})
	if _, _, err := provision(oidcCfg{}, claimsOf("Linked@example.com", "sub-link", false)); !strings.HasPrefix(said(err), "email_unverified: ") {
		t.Errorf("linking by an unverified address: %s", said(err))
	}
}
