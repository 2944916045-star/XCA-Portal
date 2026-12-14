package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

const logoutEvent = "http://schemas.openid.net/event/backchannel-logout"

type identity struct {
	Authenticated bool     `json:"authenticated"`
	ClientID      string   `json:"client_id,omitempty"`
	Subject       string   `json:"sub,omitempty"`
	AuthTime      int64    `json:"auth_time,omitempty"`
	Methods       []string `json:"amr,omitempty"`
	Name          string   `json:"name,omitempty"`
	Username      string   `json:"preferred_username,omitempty"`
	Email         string   `json:"email,omitempty"`
}

type session struct {
	identity    identity
	sid         string
	logoutHint  string
	access      string
	accessUntil time.Time
	expires     time.Time
}

type authorization struct {
	config                 *oauth2.Config
	scopes                 []string
	state, nonce, verifier string
	authSince              int64
}

func (rp *relyingParty) authorize(q url.Values) (*authorization, string) {
	for name := range q {
		if name != "client" && name != "scope" && name != "prompt" && name != "max_age" {
			return nil, ""
		}
	}
	id := q.Get("client")
	if !q.Has("client") {
		id = primary
	}
	cfg, ok := rp.clients[id]
	if !ok {
		return nil, ""
	}
	scope := q.Get("scope")
	if !q.Has("scope") {
		scope = "openid"
		if id == primary {
			scope += " profile"
		}
	}
	scopes := strings.Split(scope, " ")
	if !slices.Contains(scopes, "openid") {
		return nil, ""
	}
	for i, s := range scopes {
		if slices.Contains(scopes[:i], s) || (s != "openid" && (id != primary || (s != "profile" && s != "email"))) {
			return nil, ""
		}
	}
	a := &authorization{config: cfg, scopes: scopes, state: oauth2.GenerateVerifier(), nonce: oauth2.GenerateVerifier(), verifier: oauth2.GenerateVerifier()}
	opts := []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("scope", scope), oidc.Nonce(a.nonce), oauth2.S256ChallengeOption(a.verifier)}
	// Check freshness against the start of this transaction, not the time spent on the consent page.
	// 以本次事务发起时间检查认证时效，不把停留在授权页的时间算入。
	now := time.Now().Unix()
	if q.Has("max_age") {
		raw := q.Get("max_age")
		age, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || len(raw) > 9 || strconv.FormatUint(age, 10) != raw {
			return nil, ""
		}
		a.authSince = now - int64(age)
		opts = append(opts, oauth2.SetAuthURLParam("max_age", raw))
	}
	if q.Has("prompt") {
		switch prompt := q.Get("prompt"); prompt {
		case "consent", "login", "none", "login consent", "consent login":
			if slices.Contains(strings.Fields(prompt), "login") {
				a.authSince = now
			}
			opts = append(opts, oauth2.SetAuthURLParam("prompt", prompt))
		default:
			return nil, ""
		}
	}
	return a, cfg.AuthCodeURL(a.state, opts...)
}

func signed(raw, typ string) *jwt.JSONWebToken {
	token, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(token.Headers) != 1 || token.Headers[0].KeyID == "" || token.Headers[0].ExtraHeaders["typ"] != typ {
		return nil
	}
	return token
}

func fresh(iat, exp time.Time) bool {
	now := time.Now()
	return iat.After(now.Add(-flowTTL)) && !iat.After(now.Add(30*time.Second)) && exp.After(now) && exp.After(iat) && exp.Sub(iat) <= flowTTL
}

func (rp *relyingParty) exchange(ctx context.Context, a *authorization, code string) *session {
	ctx = oidc.ClientContext(ctx, rp.client)
	token, err := a.config.Exchange(ctx, code, oauth2.VerifierOption(a.verifier))
	if err != nil || !token.Valid() || token.Expiry.IsZero() || token.RefreshToken != "" || !strings.EqualFold(token.TokenType, "Bearer") {
		return nil
	}
	if granted := token.Extra("scope"); granted != nil && granted != strings.Join(a.scopes, " ") {
		return nil
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || signed(raw, "JWT") == nil {
		return nil
	}
	client := a.config.ClientID
	id, err := rp.verifiers[client].Verify(ctx, raw)
	if err != nil || len(id.Audience) != 1 || id.Subject == "" || !fresh(id.IssuedAt, id.Expiry) || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(a.nonce)) != 1 {
		return nil
	}
	var extra struct {
		SID       string   `json:"sid"`
		Party     string   `json:"azp"`
		AuthTime  int64    `json:"auth_time"`
		Methods   []string `json:"amr"`
		NotBefore int64    `json:"nbf"`
	}
	if id.Claims(&extra) != nil || extra.SID == "" || (extra.Party != "" && extra.Party != client) || extra.NotBefore > time.Now().Unix() {
		return nil
	}
	if extra.AuthTime <= 0 || extra.AuthTime < a.authSince || extra.AuthTime > id.IssuedAt.Unix()+30 {
		return nil
	}
	if extra.Methods != nil && (len(extra.Methods) != 1 || (extra.Methods[0] != "otp" && extra.Methods[0] != "passkey")) {
		return nil
	}
	if id.AccessTokenHash != "" && id.VerifyAccessToken(token.AccessToken) != nil {
		return nil
	}
	info, err := rp.provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil || info.Subject != id.Subject {
		return nil
	}
	var claims map[string]string
	if info.Claims(&claims) != nil {
		return nil
	}
	profile, email := slices.Contains(a.scopes, "profile"), slices.Contains(a.scopes, "email")
	for k := range claims {
		if k != "sub" && !(profile && (k == "name" || k == "preferred_username")) && !(email && k == "email") {
			return nil
		}
	}
	user := identity{
		Authenticated: true, ClientID: client, Subject: id.Subject,
		AuthTime: extra.AuthTime, Methods: extra.Methods,
		Name: claims["name"], Username: claims["preferred_username"], Email: claims["email"],
	}
	// Only this in-memory RP session retains the verified ID token for explicit hint tests.
	// 仅在测试客户端的本地内存会话中保留已验证的身份令牌，供显式退出提示用例使用。
	return &session{
		identity: user, sid: extra.SID, logoutHint: raw,
		access: token.AccessToken, accessUntil: token.Expiry, expires: time.Now().Add(8 * time.Hour),
	}
}

func (rp *relyingParty) revoke(ctx context.Context, s *session) bool {
	form := url.Values{"token": {s.access}, "token_type_hint": {"access_token"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rp.metadata.Revocation, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	cfg := rp.clients[s.identity.ClientID]
	req.SetBasicAuth(cfg.ClientID, cfg.ClientSecret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := rp.client.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	req, err = http.NewRequestWithContext(ctx, http.MethodGet, rp.provider.UserInfoEndpoint(), nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+s.access)
	resp, err = rp.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var result struct {
		Error string `json:"error"`
	}
	return resp.StatusCode == http.StatusUnauthorized && json.NewDecoder(resp.Body).Decode(&result) == nil && result.Error == "invalid_token"
}

func (rp *relyingParty) verifyLogout(ctx context.Context, raw string) *oidc.LogoutToken {
	parsed := signed(raw, "logout+jwt")
	var route struct {
		Audience jwt.Audience `json:"aud"`
	}
	// Untrusted audience selects the verifier only, never the session to terminate.
	// 未验证的受众只用于选择验证器，不能据此结束会话。
	if parsed == nil || parsed.UnsafeClaimsWithoutVerification(&route) != nil || len(route.Audience) != 1 {
		return nil
	}
	verifier := rp.verifiers[route.Audience[0]]
	if verifier == nil {
		return nil
	}
	token, err := verifier.VerifyLogout(ctx, raw)
	if err != nil || len(token.Audience) != 1 || token.SessionID == "" || token.TokenID == "" || !fresh(token.IssuedAt, token.Expiry) || token.Expiry.Sub(token.IssuedAt) > time.Minute {
		return nil
	}
	var payload struct {
		Events    map[string]map[string]json.RawMessage `json:"events"`
		Nonce     json.RawMessage                       `json:"nonce"`
		NotBefore int64                                 `json:"nbf"`
	}
	if token.Claims(&payload) != nil || payload.NotBefore > time.Now().Unix() || payload.Nonce != nil || len(payload.Events) != 1 || payload.Events[logoutEvent] == nil || len(payload.Events[logoutEvent]) != 0 {
		return nil
	}
	return token
}
