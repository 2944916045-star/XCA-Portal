package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

type testProvider struct {
	party                       *relyingParty
	issuer, secret, alt, access string
	key                         *rsa.PrivateKey
	kid                         string
	keys                        atomic.Pointer[jose.JSONWebKeySet]
	response                    atomic.Pointer[grant]
	keyReads, exchanges         atomic.Int32
	revoked, ignoreRevocation   atomic.Bool
}

type grant struct {
	client, code, challenge, scope, raw string
	userinfo                            map[string]string
}

func newProvider(t *testing.T) *testProvider {
	t.Helper()
	p := &testProvider{secret: oauth2.GenerateVerifier(), alt: oauth2.GenerateVerifier(), access: oauth2.GenerateVerifier()}
	p.rotate(t, "first")
	srv := httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(srv.Close)
	p.issuer = srv.URL
	rp, err := discover(srv.URL, p.secret, p.alt)
	if err != nil {
		t.Fatal("discovery failed")
	}
	p.party = rp
	t.Cleanup(rp.client.CloseIdleConnections)
	return p
}

func (p *testProvider) rotate(t *testing.T, kid string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p.key, p.kid = key, kid
	p.keys.Store(&jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: kid, Use: "sig", Algorithm: "RS256"}}})
}

func (p *testProvider) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	out := json.NewEncoder(w)
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		base := "http://" + r.Host
		_ = out.Encode(map[string]any{
			"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/exchange",
			"userinfo_endpoint": base + "/me", "jwks_uri": base + "/public", "revocation_endpoint": base + "/cancel",
			"end_session_endpoint": base + "/end", "id_token_signing_alg_values_supported": []string{"RS256", "RS512"},
			"backchannel_logout_supported": true, "backchannel_logout_session_supported": true,
		})
	case "/public":
		p.keyReads.Add(1)
		_ = out.Encode(p.keys.Load())
	case "/exchange", "/cancel":
		g := p.response.Load()
		client, secret, ok := r.BasicAuth()
		expected := p.secret
		if client == other {
			expected = p.alt
		}
		if r.Method != "POST" || r.ParseForm() != nil || r.URL.RawQuery != "" || !ok || g == nil || client != g.client || secret != expected || r.Form.Has("client_secret") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/cancel" {
			if r.PostForm.Get("token") != p.access {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			p.revoked.Store(true)
			w.WriteHeader(http.StatusOK)
			return
		}
		p.exchanges.Add(1)
		if r.PostForm.Get("code") != g.code || r.PostForm.Get("grant_type") != "authorization_code" || r.PostForm.Get("redirect_uri") != origin+"/callback" || oauth2.S256ChallengeFromVerifier(r.PostForm.Get("code_verifier")) != g.challenge {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = out.Encode(map[string]any{"access_token": p.access, "token_type": "Bearer", "expires_in": 300, "id_token": g.raw, "scope": g.scope})
	case "/me":
		if r.Header.Get("Authorization") != "Bearer "+p.access || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if p.revoked.Load() && !p.ignoreRevocation.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			_ = out.Encode(map[string]string{"error": "invalid_token"})
			return
		}
		_ = out.Encode(p.response.Load().userinfo)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (p *testProvider) sign(t *testing.T, claims map[string]any, typ string, alg jose.SignatureAlgorithm) string {
	t.Helper()
	key := jose.SigningKey{Algorithm: alg, Key: p.key}
	if alg == jose.HS256 {
		key.Key = x509.MarshalPKCS1PublicKey(&p.key.PublicKey)
	}
	opts := new(jose.SignerOptions).WithType(jose.ContentType(typ)).WithHeader("kid", p.kid)
	signer, err := jose.NewSigner(key, opts)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func corrupt(t *testing.T, raw string) string {
	t.Helper()
	i := strings.LastIndexByte(raw, '.') + 1
	sig, err := base64.RawURLEncoding.DecodeString(raw[i:])
	if err != nil || len(sig) == 0 {
		t.Fatal("missing signature")
	}
	sig[0] ^= 1
	return raw[:i] + base64.RawURLEncoding.EncodeToString(sig)
}

func (p *testProvider) request(t *testing.T, path string, cookie *http.Cookie, form url.Values, additional ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	method := "GET"
	if form != nil {
		method = "POST"
	}
	r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	for _, c := range additional {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	p.party.ServeHTTP(w, r)
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("sensitive response allows caching or referrers")
	}
	protected := []string{p.access, p.secret, p.alt}
	if g := p.response.Load(); g != nil {
		protected = append(protected, g.raw)
	}
	if r.URL.Path == "/callback" || r.URL.Path == "/signed-out" {
		protected = append(protected, r.URL.Query().Get("state"), r.URL.Query().Get("code"))
	}
	for _, value := range protected {
		if value != "" && (strings.Contains(w.Body.String(), value) || strings.Contains(w.Header().Get("Location"), value) || strings.Contains(w.Header().Get("Set-Cookie"), value)) {
			t.Fatal("credential returned to browser")
		}
	}
	return w
}

func browserCookie(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Domain != "" || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Value == "" {
		t.Fatal("missing isolated browser cookie")
	}
	return cookies[0]
}

type flow struct {
	cookie   *http.Cookie
	callback string
	grant    grant
	claims   map[string]any
}

func (p *testProvider) begin(t *testing.T, client, sid string) flow {
	t.Helper()
	return p.beginWith(t, client, sid, url.Values{})
}

func (p *testProvider) beginWith(t *testing.T, client, sid string, options url.Values) flow {
	t.Helper()
	options.Set("client", client)
	w := p.request(t, "/login?"+options.Encode(), nil, nil)
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil || u.Scheme+"://"+u.Host+u.Path != p.issuer+"/authorize" {
		t.Fatal("unexpected authorization destination")
	}
	q := u.Query()
	if q.Get("client_id") != client || q.Get("prompt") != options.Get("prompt") || q.Get("max_age") != options.Get("max_age") {
		t.Fatal("authorization request lost its client or freshness requirement")
	}
	if q.Get("code_challenge_method") != "S256" || q.Has("code_verifier") || min(len(q.Get("nonce")), len(q.Get("state"))) < 22 || q.Get("state") == q.Get("nonce") || q.Get("response_type") != "code" {
		t.Fatal("missing code flow protections")
	}
	now := time.Now().Unix()
	code := oauth2.GenerateVerifier()
	return flow{
		cookie: browserCookie(t, w), callback: "/callback?code=" + code + "&state=" + q.Get("state"),
		grant:  grant{client: client, code: code, challenge: q.Get("code_challenge"), scope: q.Get("scope"), userinfo: map[string]string{"sub": "account"}},
		claims: map[string]any{"iss": p.issuer, "sub": "account", "sid": sid, "iat": now, "auth_time": now, "amr": []string{"otp"}, "exp": now + 120, "nonce": q.Get("nonce"), "aud": client},
	}
}

func (p *testProvider) login(t *testing.T, f flow, additional ...*http.Cookie) *http.Cookie {
	t.Helper()
	f.grant.raw = p.sign(t, f.claims, "JWT", jose.RS256)
	p.response.Store(&f.grant)
	w := p.request(t, f.callback, f.cookie, nil, additional...)
	path := "/session"
	if f.grant.client == other {
		path += "?client=" + other
	}
	if w.Header().Get("Location") != path {
		t.Fatal("valid callback rejected")
	}
	cookie := browserCookie(t, w)
	if cookie.Value == f.cookie.Value {
		t.Fatal("login did not rotate browser cookie")
	}
	return cookie
}

func (p *testProvider) checkSession(t *testing.T, cookie *http.Cookie, client string) {
	t.Helper()
	path := "/session"
	if cookie.Name == cookieName+other {
		path += "?client=" + other
	}
	w := p.request(t, path, cookie, nil)
	var user identity
	if json.Unmarshal(w.Body.Bytes(), &user) != nil || user.Authenticated != (client != "") || user.ClientID != client || (client != "" && user.Subject != "account") {
		t.Fatal("wrong local session")
	}
	if client == "" && strings.TrimSpace(w.Body.String()) != `{"authenticated":false}` {
		t.Fatal("private claims remain after logout")
	}
}
