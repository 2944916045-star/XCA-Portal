//go:build integration

package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	opPath      = "/api/v1/oidc/"
	rpID        = "integration"
	callbackURL = "https://rp.example.invalid/callback"
	logoutURL   = "https://rp.example.invalid/done"
	rpState     = "state-for-integration-tests"
	rpNonce     = "nonce-for-integration-tests"
	proof       = "0123456789-abcdefghijklmnopqrstuvwxABCDEFGHIJKLMNOP"
)

type opFixture struct {
	*testing.T
	pool        *pgxpool.Pool
	server      *httptest.Server
	key         []byte
	secret, uid string
	cookie      *http.Cookie
	next        atomic.Uint32
}

func newOP(t *testing.T) *opFixture {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	s := httptest.NewUnstartedServer(nil)
	issuer := "http://" + s.Listener.Addr().String()
	f := &opFixture{T: t, pool: pool, server: s, key: make([]byte, 32)}
	_, _ = rand.Read(f.key)
	s.Config.Handler, err = NewAuthHandler(pool, nil, config.Config{Environment: "test", PublicOrigin: issuer, OIDCIssuer: issuer, OIDCKey: f.key, SessionTTL: time.Hour, DependencyTimeout: 5 * time.Second, MaxBodyBytes: 16384})
	if err != nil {
		t.Fatal(err)
	}
	s.Start()
	t.Cleanup(s.Close)
	f.cookie, f.uid = accountFixture(t, pool, "alice")
	f.mutate(func(ctx context.Context, tx pgx.Tx) error {
		f.secret, err = oidcstore.Create(ctx, tx, oidcstore.Registration{ID: rpID, Name: "Integration", RedirectURIs: []string{callbackURL}, PostLogoutURIs: []string{logoutURL}, Scopes: []string{"openid", "profile", "email"}}, false)
		return err
	})
	return f
}
func (f *opFixture) mutate(fn func(context.Context, pgx.Tx) error) {
	f.Helper()
	ctx := f.Context()
	if err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if err := audit.AttributeCLI(ctx, tx, "qa", "Isolated test"); err != nil {
			return err
		}
		return fn(ctx, tx)
	}); err != nil {
		f.Fatal(err)
	}
}
func (f *opFixture) rotate() string {
	f.Helper()
	rot, err := oidcstore.NewRotation(f.server.URL, f.key)
	if err != nil {
		f.Fatal(err)
	}
	var kid string
	f.mutate(func(ctx context.Context, tx pgx.Tx) error { kid, err = rot.Apply(ctx, tx); return err })
	return kid
}
func (f *opFixture) request(path, body string) *http.Request {
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, opPath+path, strings.NewReader(body))
	r.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", f.next.Add(1))
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return r
}
func (f *opFixture) call(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	f.server.Config.Handler.ServeHTTP(w, r)
	return w
}
func expectStatus(t *testing.T, w *httptest.ResponseRecorder, status int) map[string]any {
	t.Helper()
	var fields map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &fields)
	if w.Code != status {
		t.Fatalf("status %d, want %d (OAuth error %v)", w.Code, status, fields["error"])
	}
	return fields
}
func authParams() url.Values {
	sum := sha256.Sum256([]byte(proof))
	return url.Values{"client_id": {rpID}, "redirect_uri": {callbackURL}, "scope": {"openid profile"}, "response_type": {"code"}, "state": {rpState}, "nonce": {rpNonce}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
}
func (f *opFixture) authorize(q url.Values, session *http.Cookie) *httptest.ResponseRecorder {
	r := f.request("authorize?"+q.Encode(), "")
	if session != nil {
		r.AddCookie(session)
	}
	return f.call(r)
}
func redirectParams(t *testing.T, raw, dest string) url.Values {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil || u.Scheme+"://"+u.Host+u.Path != dest || u.Fragment != "" || u.User != nil {
		t.Fatal("unexpected redirect target")
	}
	return u.Query()
}

type interactionFlow struct {
	kind, handle string
	cookie       *http.Cookie
}

func (f *opFixture) flow(w *httptest.ResponseRecorder, page string) interactionFlow {
	f.Helper()
	expectStatus(f.T, w, 302)
	raw := w.Header().Get("Location")
	prefix := f.server.URL + "/auth/" + page + "#"
	handle, ok := strings.CutPrefix(raw, prefix)
	cookies := w.Result().Cookies()
	if !ok || len(handle) != 43 || len(cookies) != 1 || cookies[0].Name != "xca_oidc_dev" || !cookies[0].HttpOnly || cookies[0].Value == handle {
		f.Fatal("interaction binding missing")
	}
	kind := "authorize"
	if page == "logout" {
		kind = "logout"
	}
	return interactionFlow{kind, handle, cookies[0]}
}
func (f *opFixture) portal(path string, body map[string]any, user string, cookies ...*http.Cookie) *http.Request {
	raw := ""
	if body != nil {
		b, _ := json.Marshal(body)
		raw = string(b)
	}
	r := f.request(path, raw)
	r.Header.Set("Origin", f.server.URL)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-XCA-Expected-User", user)
	for _, cookie := range cookies {
		if cookie != nil {
			r.AddCookie(cookie)
		}
	}
	return r
}
func (f *opFixture) decision(flow interactionFlow, allow bool) *http.Request {
	return f.portal("decision", map[string]any{"request": flow.handle, "kind": flow.kind, "allow": allow}, f.uid, flow.cookie, f.cookie)
}
func (f *opFixture) code(scope string) string {
	f.Helper()
	q := authParams()
	q.Set("scope", scope)
	w := f.authorize(q, f.cookie)
	expectStatus(f.T, w, 302)
	location := w.Header().Get("Location")
	if strings.HasPrefix(location, f.server.URL) {
		flow := f.flow(w, "consent")
		res := expectStatus(f.T, f.call(f.decision(flow, true)), 200)
		location, _ = res["redirect_uri"].(string)
	}
	values := redirectParams(f.T, location, callbackURL)
	if values.Get("state") != rpState || len(values.Get("code")) != 43 {
		f.Fatalf("no authorization code (error %s)", values.Get("error"))
	}
	return values.Get("code")
}
func (f *opFixture) redeem(code, verifier, uri, secret string) *httptest.ResponseRecorder {
	values := url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {uri}, "code": {code}, "code_verifier": {verifier}}
	r := f.request("token", values.Encode())
	r.SetBasicAuth(rpID, secret)
	return f.call(r)
}
func (f *opFixture) tokens(code string) (string, string) {
	f.Helper()
	res := expectStatus(f.T, f.redeem(code, proof, callbackURL, f.secret), 200)
	access, _ := res["access_token"].(string)
	id, _ := res["id_token"].(string)
	if len(access) != 43 || id == "" || res["refresh_token"] != nil || res["token_type"] != "Bearer" || res["expires_in"] != float64(300) {
		f.Fatal("invalid token response")
	}
	return access, id
}
func (f *opFixture) info(token string, status int) map[string]any {
	f.Helper()
	r := f.request("userinfo", "")
	r.Header.Set("Authorization", "Bearer "+token)
	w := f.call(r)
	if status == 401 && w.Header().Get("WWW-Authenticate") == "" {
		f.Fatal("missing bearer challenge")
	}
	return expectStatus(f.T, w, status)
}
func TestAuthorizationBoundary(t *testing.T) {
	f := newOP(t)
	for _, uri := range []string{callbackURL + "/", callbackURL + "?next=https://outside.invalid", callbackURL + "#x", "https://rp.example.invalid@outside.invalid/callback", "https://rp.example.invalid/%63allback", "https://rp.example.invalid/../callback", ""} {
		q := authParams()
		q.Set("redirect_uri", uri)
		w := f.authorize(q, nil)
		body := expectStatus(t, w, 400)
		if w.Header().Get("Location") != "" || body["error"] != "invalid_request" || body["error_description"] != "Invalid redirect_uri" {
			t.Fatal("untrusted redirect did not produce a local, non-reflecting redirect_uri error")
		}
	}
	q := authParams()
	q.Set("client_id", "unknown")
	w := f.authorize(q, nil)
	if w.Code != 400 || w.Header().Get("Location") != "" {
		t.Fatal("unknown client redirected")
	}
	for _, tc := range [][2]string{{"state", strings.Repeat("x", 513)}, {"state", "x\n"}, {"state", "é"}, {"nonce", strings.Repeat("é", 257)}, {"nonce", "x\x00"}, {"nonce", "\xff"}, {"code_challenge_method", ""}, {"code_challenge_method", "plain"}, {"code_challenge", ""}, {"code_challenge", "incorrect"}, {"scope", "profile"}, {"scope", "openid admin"}, {"scope", "openid openid"}, {"prompt", "none consent"}, {"prompt", "select_account"}, {"max_age", "-1"}, {"max_age", "invalid"}, {"response_type", "token"}, {"response_mode", "fragment"}} {
		q := authParams()
		if tc[1] == "" {
			q.Del(tc[0])
		} else {
			q.Set(tc[0], tc[1])
		}
		w := f.authorize(q, f.cookie)
		if w.Code == 400 && w.Header().Get("Location") == "" {
			continue
		}
		params := redirectParams(t, w.Header().Get("Location"), callbackURL)
		if w.Code != 302 || params.Get("error") == "" || params.Has("code") {
			t.Errorf("invalid %s accepted", tc[0])
		}
	}
	q = authParams()
	q.Set("prompt", "none")
	for _, tc := range []struct {
		cookie *http.Cookie
		reason string
	}{{nil, "login_required"}, {f.cookie, "consent_required"}} {
		w := f.authorize(q, tc.cookie)
		params := redirectParams(t, w.Header().Get("Location"), callbackURL)
		if params.Get("state") != rpState || params.Get("error") != tc.reason {
			t.Fatalf("wrong prompt=none error: %s", params.Get("error"))
		}
	}
	for _, key := range []string{"prompt", "max_age"} {
		q := authParams()
		if key == "prompt" {
			q.Set(key, "login")
		} else {
			q.Set(key, "0")
		}
		flow := f.flow(f.authorize(q, f.cookie), "consent")
		expectStatus(t, f.call(f.decision(flow, true)), 409)
		q.Set("prompt", "none")
		q.Set("max_age", "0")
		if redirectParams(t, f.authorize(q, f.cookie).Header().Get("Location"), callbackURL).Get("error") != "login_required" {
			t.Fatal("silent authorization bypassed required authentication")
		}
		q.Set("prompt", "login consent")
		q.Del("max_age")
		next := f.flow(f.authorize(q, f.cookie), "consent")
		check := map[string]any{"kind": "authorize", "request": next.handle}
		if expectStatus(t, f.call(f.portal("interaction", check, f.uid, f.cookie, next.cookie)), 200)["status"] != "reauth" {
			t.Fatal("combined prompt did not require a fresh proof")
		}
		expectStatus(t, f.call(f.portal("interaction", check, "", next.cookie)), 409)
		expectStatus(t, f.call(f.portal("reauth/otp/request", map[string]any{"request": next.handle}, f.uid, f.cookie, flow.cookie)), 409)
		expectStatus(t, f.call(f.decision(next, false)), 200)
		expectStatus(t, f.call(f.portal("interaction", check, f.uid, f.cookie, next.cookie)), 409)
	}
	flow := f.flow(f.authorize(authParams(), f.cookie), "consent")
	other, id := accountFixture(t, f.pool, "bravo")
	r := f.decision(flow, true)
	r.Header.Set("Origin", "https://outside.invalid")
	expectStatus(t, f.call(r), 403)
	r = f.decision(flow, true)
	r.Header.Set("X-XCA-Expected-User", id)
	expectStatus(t, f.call(r), 409)
	r = f.decision(flow, true)
	r.Header.Del("Cookie")
	r.AddCookie(other)
	r.AddCookie(flow.cookie)
	r.Header.Set("X-XCA-Expected-User", id)
	expectStatus(t, f.call(r), 409)
	mismatch := f.flow(f.authorize(authParams(), f.cookie), "consent")
	mismatch.handle = flow.handle
	expectStatus(t, f.call(f.decision(mismatch, true)), 409)
	res := expectStatus(t, f.call(f.decision(flow, false)), 200)
	params := redirectParams(t, res["redirect_uri"].(string), callbackURL)
	if params.Get("error") != "access_denied" || params.Get("state") != rpState {
		t.Fatal("denial lost state")
	}
	expectStatus(t, f.call(f.decision(flow, true)), 409)
}

func TestOIDCConsentAndExpiry(t *testing.T) {
	f := newOP(t)
	ctx := t.Context()
	q := authParams()
	q.Set("max_age", "60")
	flow := f.flow(f.authorize(q, f.cookie), "consent")
	if _, err := f.pool.Exec(ctx, `UPDATE sessions SET created_at=clock_timestamp()-interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, f.call(f.decision(flow, true)), 409)

	const firstParty = "first-party"
	f.mutate(func(ctx context.Context, tx pgx.Tx) error {
		_, err := oidcstore.Create(ctx, tx, oidcstore.Registration{ID: firstParty, Name: "Trusted",
			RedirectURIs: []string{callbackURL}, Scopes: []string{"openid", "profile"}, Preauthorized: true}, false)
		return err
	})
	q = authParams()
	q.Set("client_id", firstParty)
	q.Set("scope", "openid")
	q.Set("prompt", "none")
	silent := func() url.Values {
		t.Helper()
		w := f.authorize(q, f.cookie)
		expectStatus(t, w, 302)
		return redirectParams(t, w.Header().Get("Location"), callbackURL)
	}
	if !silent().Has("code") {
		t.Fatal("explicit first-party grant not applied")
	}
	q.Set("scope", "openid profile")
	if silent().Get("error") != "consent_required" {
		t.Fatal("preauthorization expanded an existing grant")
	}
	expectStatus(t, f.call(f.portal("applications", map[string]any{"client_id": firstParty}, f.uid, f.cookie)), 204)
	q.Set("scope", "openid")
	if silent().Get("error") != "consent_required" {
		t.Fatal("preauthorization overrode revocation")
	}
	code := f.code("openid")
	if _, err := f.pool.Exec(ctx, `UPDATE oidc_codes SET expires_at=clock_timestamp()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, f.redeem(code, proof, callbackURL, f.secret), 400)
	f.rotate()
	access, _ := f.tokens(f.code("openid"))
	r := httptest.NewRequest("GET", "/api/v1/account/me", nil)
	r.Header.Set("Authorization", "Bearer "+access)
	expectStatus(t, f.call(r), 401)
	if _, err := f.pool.Exec(ctx, `UPDATE oidc_tokens SET expires_at=clock_timestamp()-interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	f.info(access, 401)
}

func TestOIDCTokenAndSessionLifetime(t *testing.T) {
	f := newOP(t)
	ctx := t.Context()
	old := f.rotate()
	provider, err := oidc.NewProvider(ctx, f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	verifier := provider.Verifier(&oidc.Config{ClientID: rpID, SupportedSigningAlgs: []string{"RS256"}})
	code := f.code("openid profile")
	for _, v := range []string{"", strings.Repeat("x", 43)} {
		expectStatus(t, f.redeem(code, v, callbackURL, f.secret), 400)
	}
	expectStatus(t, f.redeem(code, proof, callbackURL+"/", f.secret), 400)
	stale := f.secret
	f.mutate(func(ctx context.Context, tx pgx.Tx) error {
		f.secret, err = oidcstore.RotateSecret(ctx, tx, rpID)
		return err
	})
	expectStatus(t, f.redeem(code, proof, callbackURL, stale), 401)
	access, id := f.tokens(code)
	parsed, err := verifier.Verify(ctx, id)
	if err != nil || parsed.Subject != f.uid || parsed.Nonce != rpNonce {
		t.Fatal("invalid ID Token")
	}
	var claims map[string]any
	if parsed.Claims(&claims) != nil || claims["sid"] == nil || claims["auth_time"] == nil || claims["email"] != nil || claims["roles"] != nil {
		t.Fatal("wrong identity claims")
	}
	info := f.info(access, 200)
	if len(info) != 3 || info["sub"] != f.uid || info["preferred_username"] != "alice" || info["name"] != "alice" {
		t.Fatal("profile scope violation")
	}
	f.info(id, 401)
	expectStatus(t, f.redeem(code, proof, callbackURL, f.secret), 400)
	f.info(access, 401)
	f.rotate()
	access, newID := f.tokens(f.code("openid email"))
	if _, err = verifier.Verify(ctx, newID); err != nil {
		t.Fatal("unknown kid did not trigger key refresh")
	}
	if _, err = provider.Verifier(&oidc.Config{ClientID: rpID}).Verify(ctx, id); err != nil {
		t.Fatal("old ID Token stopped verifying after rotation")
	}
	if info = f.info(access, 200); len(info) != 2 || info["email"] != "alice@example.invalid" {
		t.Fatal("email scope violation")
	}
	f.mutate(func(ctx context.Context, tx pgx.Tx) error { return oidcstore.RevokeKey(ctx, tx, f.server.URL, old) })
	fresh, err := oidc.NewProvider(ctx, f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fresh.Verifier(&oidc.Config{ClientID: rpID}).Verify(ctx, id); err == nil {
		t.Fatal("fresh JWKS accepted revoked signer")
	}
	for _, token := range []string{access, access, "unknown"} {
		r := f.request("revoke", url.Values{"token": {token}}.Encode())
		r.SetBasicAuth(rpID, f.secret)
		expectStatus(t, f.call(r), 200)
	}
	f.info(access, 401)
	code = f.code("openid")
	block := f.fence(`SELECT id FROM users FOR UPDATE`)
	out := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { out <- f.redeem(code, proof, callbackURL, f.secret) }()
	}
	f.releaseWaiters(block, 2)
	first, second := <-out, <-out
	if first.Code == 400 {
		first, second = second, first
	}
	issued := expectStatus(t, first, 200)
	expectStatus(t, second, 400)
	f.info(issued["access_token"].(string), 401)
	access, id = f.tokens(f.code("openid"))
	if len(f.info(access, 200)) != 1 {
		t.Fatal("scope inherited previous consent")
	}
	f.checkLogout(id, access)
}
func (f *opFixture) checkLogout(id, access string) {
	f.Helper()
	params := url.Values{"id_token_hint": {id}, "state": {rpState}, "post_logout_redirect_uri": {logoutURL}}
	for _, change := range [][2]string{{"id_token_hint", id + "x"}, {"client_id", "unrelated"}, {"post_logout_redirect_uri", logoutURL + "?next=other"}} {
		v := params.Get(change[0])
		params.Set(change[0], change[1])
		w := f.call(f.request("logout", params.Encode()))
		if w.Code != 400 || w.Header().Get("Location") != "" {
			f.Fatalf("untrusted logout %s accepted", change[0])
		}
		params.Del(change[0])
		if v != "" {
			params.Set(change[0], v)
		}
	}
	flow := f.flow(f.call(f.request("logout", params.Encode())), "logout")
	res := expectStatus(f.T, f.call(f.decision(flow, true)), 200)
	q := redirectParams(f.T, res["redirect_uri"].(string), logoutURL)
	if q.Get("state") != rpState {
		f.Fatal("logout state lost")
	}
	f.info(access, 401)
	expectStatus(f.T, f.call(f.decision(flow, true)), 409)
}
func TestOIDCRevocationIsolation(t *testing.T) {
	f := newOP(t)
	f.rotate()
	access, _ := f.tokens(f.code("openid"))
	pending := f.code("openid")
	other, id := accountFixture(t, f.pool, "bravo")
	expectStatus(t, f.call(f.portal("applications", nil, f.uid, other)), 401)
	apps := expectStatus(t, f.call(f.portal("applications", nil, id, other)), 200)
	if len(apps["applications"].([]any)) != 0 {
		t.Fatal("another user's grants visible")
	}
	rev := map[string]any{"client_id": rpID}
	expectStatus(t, f.call(f.portal("applications", rev, id, other)), 404)
	f.info(access, 200)
	expectStatus(t, f.call(f.portal("applications", rev, f.uid, f.cookie)), 204)
	f.info(access, 401)
	expectStatus(t, f.redeem(pending, proof, callbackURL, f.secret), 400)
	access, _ = f.tokens(f.code("openid"))
	pending = f.code("openid")
	f.mutate(func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE users SET status='disabled' WHERE id=$1`, f.uid)
		return err
	})
	f.info(access, 401)
	expectStatus(t, f.redeem(pending, proof, callbackURL, f.secret), 400)
	f.cookie, f.uid = other, id
	pending = f.code("openid")
	f.mutate(func(ctx context.Context, tx pgx.Tx) error { return oidcstore.Disable(ctx, tx, rpID) })
	expectStatus(t, f.authorize(authParams(), other), 400)
	expectStatus(t, f.redeem(pending, proof, callbackURL, f.secret), 401)
}
