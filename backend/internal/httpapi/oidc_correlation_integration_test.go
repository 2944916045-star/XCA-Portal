//go:build integration

package httpapi

import (
	"net/url"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
)

func TestOIDCOptionalCorrelation(t *testing.T) {
	f := newOP(t)
	f.rotate()
	provider, err := oidc.NewProvider(t.Context(), f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	verifier := provider.Verifier(&oidc.Config{ClientID: rpID})
	for _, tc := range []struct {
		state, nonce string
		empty, post  bool
	}{
		{"", "", false, false}, {"", "", true, true}, {"s", "", false, true}, {"", "n", false, false},
		{"0123456789", "9876543210", false, false}, {" +%&=#/? ", "e\u0301汉字+% &", false, true},
		{strings.Repeat("~", 512), strings.Repeat("é", 256), false, false},
	} {
		q := authParams()
		q.Set("prompt", "consent")
		for key, value := range map[string]string{"state": tc.state, "nonce": tc.nonce} {
			if value == "" && !tc.empty {
				q.Del(key)
			} else {
				q.Set(key, value)
			}
		}
		r := f.request("authorize?"+q.Encode(), "")
		if tc.post {
			r = f.request("authorize", q.Encode())
		}
		r.AddCookie(f.cookie)
		flow := f.flow(f.call(r), "consent")
		res := expectStatus(t, f.call(f.decision(flow, true)), 200)
		expectStatus(t, f.call(f.decision(flow, true)), 409)
		params := redirectParams(t, res["redirect_uri"].(string), callbackURL)
		if params.Has("state") != (tc.state != "") || params.Get("state") != tc.state || len(params["code"]) != 1 {
			t.Fatal("authorization callback changed state or code")
		}
		code := params.Get("code")
		access, id := f.tokens(code)
		parsed, err := verifier.Verify(t.Context(), id)
		var claims map[string]any
		if err != nil || parsed.Subject != f.uid || parsed.Claims(&claims) != nil {
			t.Fatal("invalid signed ID Token")
		}
		if nonce, present := claims["nonce"]; present != (tc.nonce != "") || present && nonce != tc.nonce {
			t.Fatal("nonce was altered or invented")
		}
		logout := url.Values{"id_token_hint": {id}, "post_logout_redirect_uri": {logoutURL}}
		w := f.call(f.request("logout?"+logout.Encode(), ""))
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" || strings.Contains(w.Body.String()+w.Header().Get("Location"), id) {
			t.Fatal("logout hint exposed in response")
		}
		confirmation := f.flow(w, "logout")
		f.info(access, 200)
		expectStatus(t, f.call(f.decision(confirmation, false)), 200)
		expectStatus(t, f.call(f.decision(confirmation, true)), 409)
		f.info(access, 200)
		expectStatus(t, f.redeem(code, proof, callbackURL, f.secret), 400)
		f.info(access, 401)
		q.Set("prompt", "none")
		failure := redirectParams(t, f.authorize(q, nil).Header().Get("Location"), callbackURL)
		if failure.Get("error") != "login_required" || failure.Has("state") != (tc.state != "") || failure.Get("state") != tc.state {
			t.Fatal("error callback changed state")
		}
	}
	q := authParams()
	q.Set("request", "unsupported")
	q.Del("code_challenge")
	q.Del("code_challenge_method")
	if redirectParams(t, f.authorize(q, nil).Header().Get("Location"), callbackURL).Get("error") != "request_not_supported" {
		t.Fatal("request object error not returned")
	}
	_, id := f.tokens(f.code("openid"))
	logout := url.Values{"id_token_hint": {id}, "post_logout_redirect_uri": {logoutURL}}
	flow := f.flow(f.call(f.request("logout", logout.Encode())), "logout")
	if expectStatus(t, f.call(f.decision(flow, true)), 200)["redirect_uri"] != logoutURL {
		t.Fatal("logout callback invented state")
	}
}
