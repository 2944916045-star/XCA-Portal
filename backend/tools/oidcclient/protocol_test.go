package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

func TestDiscoveryCannotDelegateClientCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": "https://untrusted.invalid/exchange",
			"userinfo_endpoint": base + "/me", "jwks_uri": base + "/public", "revocation_endpoint": base + "/cancel",
			"end_session_endpoint": base + "/end", "id_token_signing_alg_values_supported": []string{"RS256"},
			"backchannel_logout_supported": true, "backchannel_logout_session_supported": true,
		})
	}))
	defer srv.Close()
	if _, err := discover(srv.URL, "primary", "alternate"); err == nil {
		t.Fatal("discovery allowed credentials to leave provider origin")
	}
}

func TestBrowserBindingAndOneTimeCallback(t *testing.T) {
	p := newProvider(t)
	first := p.begin(t, primary, "one")
	second := p.begin(t, other, "two")
	for _, bad := range []struct {
		path   string
		cookie *http.Cookie
	}{
		{first.callback, nil}, {first.callback, second.cookie},
		{first.callback + "x", first.cookie}, {first.callback + "&state=extra", first.cookie},
		{first.callback + "&code=extra", first.cookie},
	} {
		if p.request(t, bad.path, bad.cookie, nil).Header().Get("Location") != "/error" {
			t.Fatal("unbound callback accepted")
		}
	}
	first.grant.userinfo["name"] = "Tester"
	first.grant.userinfo["preferred_username"] = "tester"
	cookie := p.login(t, first)
	p.checkSession(t, cookie, primary)
	w := p.request(t, "/session", cookie, nil)
	var user map[string]any
	if json.Unmarshal(w.Body.Bytes(), &user) != nil || len(user) != 7 || user["name"] != "Tester" || user["preferred_username"] != "tester" {
		t.Fatal("wrong browser-visible claims")
	}
	for _, c := range []*http.Cookie{first.cookie, cookie} {
		if p.request(t, first.callback, c, nil).Header().Get("Location") != "/error" {
			t.Fatal("callback replay accepted")
		}
	}
	if p.exchanges.Load() != 1 {
		t.Fatal("state failure resulted in a token exchange")
	}
	if p.request(t, "/local-logout", cookie, nil).Header().Get("Location") != "/session" || p.revoked.Load() {
		t.Fatal("local logout affected provider")
	}
	p.checkSession(t, cookie, "")
}

func TestCallbacksSelectOnlyTheBoundClientAndConsumeFailures(t *testing.T) {
	p := newProvider(t)
	first := p.begin(t, primary, "one")
	second := p.begin(t, other, "two")
	if p.request(t, first.callback, first.cookie, nil, first.cookie).Header().Get("Location") != "/error" {
		t.Fatal("duplicate binding accepted")
	}
	b := p.login(t, second, first.cookie)
	a := p.login(t, first, b)
	if a.Name == b.Name {
		t.Fatal("one client overwrote the other browser session")
	}
	for _, tc := range []struct{ suffix, destination string }{
		{"error=access_denied", "/denied"},
		{"error=access_denied&code=ambiguous", "/error"},
		{"code=invalid&client=qa-alt", "/error"},
	} {
		start := p.request(t, "/login", a, nil, b)
		target, err := url.Parse(start.Header().Get("Location"))
		if err != nil || target.Query().Get("state") == "" {
			t.Fatal("missing state")
		}
		callback := "/callback?state=" + target.Query().Get("state") + "&"
		if p.request(t, callback+tc.suffix, a, nil, b).Header().Get("Location") != tc.destination ||
			p.request(t, callback+"error=access_denied", a, nil, b).Header().Get("Location") != "/error" {
			t.Fatal("callback result or single-use protection failed")
		}
		p.checkSession(t, a, primary)
		p.checkSession(t, b, other)
	}
	if p.exchanges.Load() != 2 {
		t.Fatal("ambiguous callback reached the token endpoint")
	}
	if p.request(t, "/local-logout?client=qa-alt", a, nil, b).Header().Get("Location") != "/session?client=qa-alt" {
		t.Fatal("client-specific logout failed")
	}
	p.checkSession(t, a, primary)
	p.checkSession(t, b, "")
}

func TestClientRejectsStaleSignedAuthentication(t *testing.T) {
	p := newProvider(t)
	for _, value := range []string{"", "-1", "01", "1.5", "1000000000"} {
		if p.request(t, "/login?max_age="+value, nil, nil).Code != http.StatusBadRequest {
			t.Fatal("invalid max_age forwarded")
		}
	}
	for _, options := range []url.Values{
		{"prompt": {"login"}}, {"max_age": {"0"}}, {"max_age": {"60"}},
		{"prompt": {"login consent"}, "max_age": {"3600"}},
	} {
		f := p.beginWith(t, primary, "one", options)
		f.claims["auth_time"] = time.Now().Unix() - 120
		f.grant.raw = p.sign(t, f.claims, "JWT", jose.RS256)
		p.response.Store(&f.grant)
		if p.request(t, f.callback, f.cookie, nil).Header().Get("Location") != "/error" {
			t.Fatal("stale authentication accepted")
		}
		p.checkSession(t, f.cookie, "")
	}
	f := p.beginWith(t, primary, "one", url.Values{"max_age": {"3600"}})
	when := time.Now().Unix() - 120
	f.claims["auth_time"] = when
	f.claims["amr"] = []string{"passkey"}
	cookie := p.login(t, f)
	var user identity
	resp := p.request(t, "/session", cookie, nil)
	if json.Unmarshal(resp.Body.Bytes(), &user) != nil || user.AuthTime != when || len(user.Methods) != 1 || user.Methods[0] != "passkey" {
		t.Fatal("session did not preserve signed authentication claims")
	}
}

func TestInvalidIDTokenAndUserInfoCannotEstablishSession(t *testing.T) {
	p := newProvider(t)
	for _, bad := range []string{"signature", "other algorithm", "symmetric confusion", "type", "issuer", "audience", "extra audience", "azp", "expired", "future", "nonce", "missing sid", "missing auth_time", "unknown amr", "inflated amr", "subject mismatch", "email without scope", "extra scope"} {
		t.Run(bad, func(t *testing.T) {
			f := p.begin(t, primary, "session")
			typ, alg := "JWT", jose.RS256
			switch bad {
			case "other algorithm":
				alg = jose.RS512
			case "symmetric confusion":
				alg = jose.HS256
			case "type":
				typ = "logout+jwt"
			case "issuer":
				f.claims["iss"] = p.issuer + "/other"
			case "audience":
				f.claims["aud"] = other
			case "extra audience":
				f.claims["aud"] = []string{primary, other}
			case "azp":
				f.claims["azp"] = other
			case "expired":
				f.claims["iat"], f.claims["auth_time"], f.claims["exp"] = time.Now().Unix()-60, time.Now().Unix()-60, time.Now().Unix()-1
			case "future":
				f.claims["iat"] = time.Now().Unix() + 60
			case "nonce":
				f.claims["nonce"] = "different"
			case "missing sid":
				delete(f.claims, "sid")
			case "missing auth_time":
				delete(f.claims, "auth_time")
			case "unknown amr":
				f.claims["amr"] = []string{"pwd"}
			case "inflated amr":
				f.claims["amr"] = []string{"passkey", "otp"}
			case "subject mismatch":
				f.grant.userinfo["sub"] = "somebody-else"
			case "email without scope":
				f.grant.userinfo["email"] = "tester@example.invalid"
			case "extra scope":
				f.grant.scope += " email"
			}
			f.grant.raw = p.sign(t, f.claims, typ, alg)
			if bad == "signature" {
				f.grant.raw = corrupt(t, f.grant.raw)
			}
			p.response.Store(&f.grant)
			w := p.request(t, f.callback, f.cookie, nil)
			if w.Header().Get("Location") != "/error" || len(w.Result().Cookies()) != 0 || w.Body.Len() != 0 {
				t.Fatal("bad credential accepted or disclosed")
			}
			p.checkSession(t, f.cookie, "")
		})
	}
}

func TestJWKSRefreshAndRevocation(t *testing.T) {
	p := newProvider(t)
	p.login(t, p.begin(t, primary, "one"))
	p.login(t, p.begin(t, other, "two"))
	if p.keyReads.Load() != 1 {
		t.Fatal("known keys were not reused")
	}
	p.rotate(t, "replacement")
	cookie := p.login(t, p.begin(t, other, "three"))
	if p.keyReads.Load() != 2 {
		t.Fatal("rotation did not refresh public keys")
	}
	r := httptest.NewRequest("POST", origin+"/revoke?client="+other, nil)
	r.Header.Set("Origin", "https://untrusted.invalid")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	p.party.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden || p.revoked.Load() {
		t.Fatal("cross-origin revocation accepted")
	}
	p.ignoreRevocation.Store(true)
	if p.request(t, "/revoke?client="+other, cookie, url.Values{}).Code != http.StatusBadGateway {
		t.Fatal("revocation reported success despite working access token")
	}
	p.checkSession(t, cookie, other)
	p.ignoreRevocation.Store(false)
	if p.request(t, "/revoke?client="+other, cookie, url.Values{}).Code != http.StatusNoContent || !p.revoked.Load() {
		t.Fatal("authenticated revocation failed")
	}
	p.checkSession(t, cookie, "")
}

func (p *testProvider) logoutClaims() map[string]any {
	now := time.Now().Unix()
	return map[string]any{
		"iss": p.issuer, "aud": primary, "sid": "one", "jti": "notification", "iat": now, "exp": now + 60,
		"events": map[string]any{"http://schemas.openid.net/event/backchannel-logout": map[string]any{}},
	}
}

func (p *testProvider) notify(t *testing.T, raw string) int {
	t.Helper()
	return p.request(t, "/backchannel", nil, url.Values{"logout_token": {raw}}).Code
}

func TestLogoutRejectsInvalidNotifications(t *testing.T) {
	p := newProvider(t)
	cookie := p.login(t, p.begin(t, primary, "one"))
	good := p.logoutClaims()
	now := time.Now().Unix()
	for _, bad := range []map[string]any{
		{"iss": p.issuer + "/wrong"}, {"aud": "another"}, {"aud": []string{primary, other}}, {"sid": ""},
		{"jti": ""}, {"iat": now - 301}, {"iat": now + 60}, {"iat": now - 120, "exp": now - 1}, {"nonce": nil},
		{"events": map[string]any{}}, {"events": map[string]any{logoutEvent: nil}},
		{"exp": now + 600}, {"nonce": ""}, {"events": map[string]any{logoutEvent: map[string]any{}, "other": true}},
	} {
		claims := maps.Clone(good)
		maps.Copy(claims, bad)
		if p.notify(t, p.sign(t, claims, "logout+jwt", jose.RS256)) != http.StatusBadRequest {
			t.Fatal("invalid logout claims accepted")
		}
	}
	for _, raw := range []string{
		p.sign(t, good, "JWT", jose.RS256), p.sign(t, good, "logout+jwt", jose.RS512),
		p.sign(t, good, "logout+jwt", jose.HS256), corrupt(t, p.sign(t, good, "logout+jwt", jose.RS256)),
	} {
		if p.notify(t, raw) != http.StatusBadRequest {
			t.Fatal("invalid logout signature or header accepted")
		}
	}
	p.checkSession(t, cookie, primary)
}

func TestLogoutMatchesClientAndSessionAndRejectsConcurrentReplay(t *testing.T) {
	p := newProvider(t)
	one := p.login(t, p.begin(t, primary, "one"))
	two := p.login(t, p.begin(t, primary, "two"))
	alt := p.login(t, p.begin(t, other, "one"))
	w := p.request(t, "/logout", one, nil)
	u, err := url.Parse(w.Header().Get("Location"))
	if err != nil || u.Scheme+"://"+u.Host+u.Path != p.issuer+"/end" {
		t.Fatal("wrong logout endpoint")
	}
	q := u.Query()
	if len(q) != 3 || q.Get("client_id") != primary || q.Get("post_logout_redirect_uri") != origin+"/signed-out" || q.Get("state") == "" {
		t.Fatal("unsafe logout URL")
	}
	end := "/signed-out?state=" + q.Get("state")
	if p.request(t, end+"x", one, nil).Header().Get("Location") != "/error" || p.request(t, end, two, nil).Header().Get("Location") != "/error" {
		t.Fatal("unbound logout callback accepted")
	}
	p.checkSession(t, one, primary)
	raw := p.sign(t, p.logoutClaims(), "logout+jwt", jose.RS256)
	statuses := make(chan int, 2)
	var wg sync.WaitGroup
	form := url.Values{"logout_token": {raw}}.Encode()
	for range 2 {
		wg.Go(func() {
			r := httptest.NewRequest("POST", origin+"/backchannel", strings.NewReader(form))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp := httptest.NewRecorder()
			p.party.ServeHTTP(resp, r)
			statuses <- resp.Code
		})
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[http.StatusOK] != 1 || counts[http.StatusBadRequest] != 1 {
		t.Fatal("replay not rejected atomically")
	}
	if strings.TrimSpace(p.request(t, "/stats", nil, nil).Body.String()) != `{"notifications":1}` {
		t.Fatal("notification count disclosed data or included replay")
	}
	p.checkSession(t, one, "")
	p.checkSession(t, two, primary)
	p.checkSession(t, alt, other)
	if p.request(t, end, one, nil).Header().Get("Location") != "/session" || p.request(t, end, one, nil).Header().Get("Location") != "/error" {
		t.Fatal("logout callback must survive a notification exactly once")
	}
}

func TestLogoutHintOnlyLeavesTheSelectedRPForItsProvider(t *testing.T) {
	p := newProvider(t)
	first := p.login(t, p.begin(t, primary, "one"))
	want := p.response.Load().raw
	second := p.login(t, p.begin(t, other, "two"))
	for _, path := range []string{"/logout-hint-get", "/logout-hint-post"} {
		if p.request(t, path, first, nil, second).Code != http.StatusForbidden {
			t.Fatal("hint released without a same-origin navigation")
		}
		if p.request(t, path+"?id_token_hint=untrusted", first, nil).Code != http.StatusBadRequest {
			t.Fatal("browser-supplied hint accepted")
		}
	}
	r := httptest.NewRequest(http.MethodGet, origin+"/logout-hint-get", nil)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Sec-Fetch-Dest", "document")
	r.AddCookie(first)
	r.AddCookie(second)
	w := httptest.NewRecorder()
	p.party.ServeHTTP(w, r)
	target, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusSeeOther || target.Scheme+"://"+target.Host+target.Path != p.issuer+"/end" {
		t.Fatal("hint sent to unexpected destination")
	}
	params := target.Query()
	if len(params) != 3 || params.Has("client_id") || params.Get("id_token_hint") != want ||
		params.Get("post_logout_redirect_uri") != origin+"/signed-out" || len(params.Get("state")) < 22 {
		t.Fatal("wrong hint, client or callback parameters")
	}
	if w.Body.Len() != 0 || len(w.Result().Cookies()) != 0 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("unsafe hint redirect")
	}
	p.checkSession(t, first, primary)
	p.checkSession(t, second, other)
}

func TestLocalSessionOutlivesBearerForConfirmedLogout(t *testing.T) {
	p := newProvider(t)
	cookie := p.login(t, p.begin(t, primary, "one"))
	v := p.party.store.visits[visitKey{client: primary, value: cookie.Value}]
	if v.active(time.Now().Add(time.Hour)) == nil {
		t.Fatal("local session still expires with the ID token")
	}
	v.session.accessUntil = time.Now().Add(-time.Minute)
	if p.request(t, "/userinfo", cookie, nil).Code != http.StatusUnauthorized {
		t.Fatal("expired access token used")
	}
	if !strings.HasPrefix(p.request(t, "/logout", cookie, nil).Header().Get("Location"), p.issuer+"/end?") {
		t.Fatal("expired token prevented logout")
	}
}

func TestCallbackCannotRestoreNotifiedSession(t *testing.T) {
	p := newProvider(t)
	f := p.begin(t, primary, "one")
	f.grant.raw = p.sign(t, f.claims, "JWT", jose.RS256)
	p.response.Store(&f.grant)
	if p.notify(t, p.sign(t, p.logoutClaims(), "logout+jwt", jose.RS256)) != http.StatusOK {
		t.Fatal("valid notification rejected")
	}
	if p.request(t, f.callback, f.cookie, nil).Header().Get("Location") != "/error" {
		t.Fatal("late callback reestablished a logged out session")
	}
	p.checkSession(t, f.cookie, "")
}
