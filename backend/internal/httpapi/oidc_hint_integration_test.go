//go:build integration

package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/jackc/pgx/v5"
)

func TestOIDCHintTimeKeyAndDevice(t *testing.T) {
	f := newOP(t)
	ctx := t.Context()
	kid := f.rotate()
	var sid string
	if _, err := f.pool.Exec(ctx, `UPDATE sessions SET created_at=now()-interval '27 hours';
 INSERT INTO oidc_grants(user_id,client_id,scopes) SELECT id,'integration','{openid}' FROM users`); err != nil {
		t.Fatal(err)
	}
	if err := f.pool.QueryRow(ctx, `INSERT INTO oidc_sessions(session_id,user_id,client_id,created_at) SELECT id,user_id,'integration',now()-interval '26 hours' FROM sessions RETURNING sid`).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	iat := time.Now().Add(-8 * time.Hour).Unix()
	claims := map[string]any{"iss": f.server.URL, "aud": rpID, "sub": f.uid, "sid": sid, "nonce": rpNonce, "iat": iat, "exp": iat + 300, "auth_time": iat - 5}
	sign := func(changes map[string]any) string {
		t.Helper()
		c := maps.Clone(claims)
		maps.Copy(c, changes)
		var raw string
		f.mutate(func(ctx context.Context, tx pgx.Tx) error {
			var err error
			raw, err = oidcstore.Sign(ctx, tx, f.server.URL, f.key, "JWT", c)
			return err
		})
		return raw
	}
	post := func(raw string, cookie *http.Cookie) *http.Request {
		r := f.request("logout", url.Values{"client_id": {rpID}, "id_token_hint": {raw}, "state": {rpState}, "post_logout_redirect_uri": {logoutURL}}.Encode())
		if cookie != nil {
			r.AddCookie(cookie)
		}
		return r
	}
	reject := func(r *http.Request) {
		t.Helper()
		w := f.call(r)
		if w.Code != 400 || w.Header().Get("Location") != "" {
			t.Fatalf("invalid logout was redirected or returned %d", w.Code)
		}
	}
	old := time.Now().Add(-25 * time.Hour).Unix()
	future := time.Now().Add(time.Hour).Unix()
	for _, bad := range []map[string]any{{"iss": "https://other.invalid"}, {"aud": "other"}, {"aud": []string{rpID, "other"}}, {"azp": "another"}, {"sub": "unknown"}, {"sid": "unknown"}, {"nonce": ""}, {"exp": iat}, {"exp": iat + 301}, {"iat": old, "exp": old + 300, "auth_time": old}, {"iat": future, "exp": future + 300}, {"nbf": future}} {
		reject(post(sign(bad), nil))
	}
	hint := sign(nil)
	parts := strings.Split(hint, ".")
	for _, header := range []map[string]string{{"typ": "JWT", "kid": "unknown", "alg": "RS256"}, {"typ": "JWT", "kid": kid, "alg": "HS256"}} {
		b, _ := json.Marshal(header)
		reject(post(base64.RawURLEncoding.EncodeToString(b)+"."+parts[1]+"."+parts[2], nil))
	}
	reject(post(hint+"x", nil))
	other, _ := accountFixture(t, f.pool, "charlie")
	reject(post(hint, other))
	token, digest, err := session.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	f.mutate(func(ctx context.Context, tx pgx.Tx) error {
		return session.Insert(ctx, tx, digest, f.uid, time.Hour, true)
	})
	second := &http.Cookie{Name: f.cookie.Name, Value: token}
	reject(post(hint, second))
	for _, raw := range []string{hint + "x", "wrong", hint} {
		query := url.Values{"id_token_hint": {raw}, "post_logout_redirect_uri": {logoutURL}}
		r := f.request("logout?"+query.Encode(), "")
		if raw == hint {
			r.AddCookie(second)
		}
		reject(r)
	}
	f.rotate()
	flow := f.flow(f.call(post(hint, nil)), "logout")
	wrong := f.decision(flow, true)
	wrong.Header.Del("Cookie")
	wrong.AddCookie(flow.cookie)
	wrong.AddCookie(second)
	expectStatus(t, f.call(wrong), 409)
	f.mutate(func(ctx context.Context, tx pgx.Tx) error { return oidcstore.RevokeKey(ctx, tx, f.server.URL, kid) })
	expectStatus(t, f.call(f.decision(flow, true)), 409)
	reject(post(hint, nil))
	hint = sign(nil)
	query := url.Values{"id_token_hint": {hint}, "post_logout_redirect_uri": {logoutURL}, "state": {"a+b &%"}}
	query.Set("post_logout_redirect_uri", logoutURL+"/")
	reject(f.request("logout?"+query.Encode(), ""))
	query.Set("post_logout_redirect_uri", logoutURL)
	get := f.request("logout?"+query.Encode(), "")
	get.AddCookie(f.cookie)
	flow = f.flow(f.call(get), "logout")
	if res := expectStatus(t, f.call(f.decision(flow, true)), 200); redirectParams(t, res["redirect_uri"].(string), logoutURL).Get("state") != "a+b &%" {
		t.Fatal("long-lived RP lost logout state")
	}
	reject(post(hint, nil))
	expectStatus(t, f.call(f.portal("applications", nil, f.uid, second)), 200)
}
