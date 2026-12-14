package main

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	cookieName = "oidc_test_browser_"
	flowTTL    = 5 * time.Minute
)

var crossOrigin = http.NewCrossOriginProtection()

var logoutForm = template.Must(template.New("logout").Parse(`<!doctype html>
<html lang="en"><title>Test RP logout</title>
<form method="post" action="{{.Endpoint}}" autocomplete="off">
{{range $name, $values := .Params}}<input type="hidden" name="{{$name}}" value="{{index $values 0}}">
{{end}}<button type="submit">Continue</button></form></html>`))

type visitKey struct {
	client, value string
}

func browserKey(r *http.Request, client string) visitKey {
	key := visitKey{client: client}
	if cookies := r.CookiesNamed(cookieName + client); len(cookies) == 1 {
		key.value = cookies[0].Value
	}
	return key
}

func (k visitKey) bind(w http.ResponseWriter) {
	cookie := &http.Cookie{Name: cookieName + k.client, Value: k.value, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode}
	if k.value == "" {
		cookie.MaxAge = -1
	}
	http.SetCookie(w, cookie)
}

func (k visitKey) sessionPath() string {
	if k.client == primary {
		return "/session"
	}
	return "/session?client=" + k.client
}

type visit struct {
	login   *authorization
	session *session
	logout  string
	expires time.Time
}

func (v *visit) active(now time.Time) *session {
	if v == nil || v.session == nil || !now.Before(v.session.expires) {
		return nil
	}
	return v.session
}

type notification struct {
	client, sid string
	expires     time.Time
}

type browserStore struct {
	mu            sync.Mutex
	visits        map[visitKey]*visit
	logouts       map[string]notification
	notifications int
}

func (s *browserStore) prune(now time.Time) {
	maps.DeleteFunc(s.visits, func(_ visitKey, v *visit) bool { return !now.Before(v.expires) && v.active(now) == nil })
	maps.DeleteFunc(s.logouts, func(_ string, n notification) bool { return !now.Before(n.expires) })
}

func (s *browserStore) notify(token *oidc.LogoutToken) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(time.Now())
	if _, dup := s.logouts[token.TokenID]; dup {
		return http.StatusBadRequest
	}
	if len(s.logouts) >= 1024 {
		return http.StatusServiceUnavailable
	}
	client := token.Audience[0]
	for key, v := range s.visits {
		if v.session != nil && v.session.identity.ClientID == client && v.session.sid == token.SessionID {
			if v.logout == "" {
				delete(s.visits, key)
			} else {
				v.session = nil
			}
		}
	}
	// The notification can arrive while the callback is still reading UserInfo.
	// 退出通知可能先于回调的用户资料响应到达。
	s.logouts[token.TokenID] = notification{client, token.SessionID, token.Expiry.Add(flowTTL)}
	s.notifications++
	return http.StatusOK
}

func (rp *relyingParty) backchannel(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	if err := r.ParseForm(); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	if len(r.PostForm) != 1 || len(r.PostForm["logout_token"]) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	token := rp.verifyLogout(r.Context(), r.PostForm.Get("logout_token"))
	if token == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(rp.store.notify(token))
}

func redirect(w http.ResponseWriter, target string) {
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusSeeOther)
}

// Both clients share registered callbacks, so only browser-bound state may select the client.
// 两个客户端共用登记的回调地址，只能用绑定到当前浏览器的状态选择客户端。
func (s *browserStore) pending(r *http.Request, state string, logout bool) (visitKey, *visit) {
	for _, client := range []string{primary, other} {
		key := browserKey(r, client)
		v := s.visits[key]
		if v == nil || !time.Now().Before(v.expires) {
			continue
		}
		expected := v.logout
		if !logout {
			if v.login == nil {
				continue
			}
			expected = v.login.state
		}
		if expected != "" && subtle.ConstantTimeCompare([]byte(expected), []byte(state)) == 1 {
			return key, v
		}
	}
	return visitKey{}, nil
}

func (rp *relyingParty) start(w http.ResponseWriter, r *http.Request, q url.Values) {
	a, target := rp.authorize(q)
	if a == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	s := &rp.store
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.prune(now)
	key := browserKey(r, a.config.ClientID)
	previous := s.visits[key]
	if previous == nil {
		if len(s.visits) >= 256 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		key.value = oauth2.GenerateVerifier()
		key.bind(w)
	}
	// A declined or failed login must not sign out an already connected client.
	// 登录被拒绝或失败时，保留客户端原有会话。
	s.visits[key] = &visit{login: a, session: previous.active(now), expires: now.Add(flowTTL)}
	redirect(w, target)
}

func (rp *relyingParty) callback(w http.ResponseWriter, r *http.Request, q url.Values) {
	s := &rp.store
	s.mu.Lock()
	key, v := s.pending(r, q.Get("state"), false)
	if v == nil {
		s.mu.Unlock()
		redirect(w, "/error")
		return
	}
	a := v.login
	v.login = nil
	s.mu.Unlock()
	if !q.Has("code") {
		switch q.Get("error") {
		case "access_denied":
			redirect(w, "/denied")
		case "login_required":
			redirect(w, "/login-required")
		case "consent_required":
			redirect(w, "/consent-required")
		default:
			redirect(w, "/error")
		}
		return
	}
	if len(q) != 2 || q.Get("code") == "" {
		redirect(w, "/error")
		return
	}
	session := rp.exchange(r.Context(), a, q.Get("code"))
	s.mu.Lock()
	defer s.mu.Unlock()
	if session == nil || v != s.visits[key] || !time.Now().Before(v.expires) {
		redirect(w, "/error")
		return
	}
	for _, n := range s.logouts {
		if n.sid == session.sid && n.client == session.identity.ClientID {
			redirect(w, "/error")
			return
		}
	}
	delete(s.visits, key)
	key.value = oauth2.GenerateVerifier()
	s.visits[key] = &visit{session: session}
	key.bind(w)
	redirect(w, key.sessionPath())
}

func (rp *relyingParty) access(w http.ResponseWriter, r *http.Request, key visitKey) {
	if crossOrigin.Check(r) != nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	s := &rp.store
	s.mu.Lock()
	v := s.visits[key]
	active := v.active(time.Now())
	s.mu.Unlock()
	if active == nil || !time.Now().Before(active.accessUntil) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/userinfo" {
		// Exercise the original bearer without sending it or the provider response to the browser.
		// 用原访问令牌核对资料，不把令牌或提供方响应交给浏览器。
		ctx := oidc.ClientContext(r.Context(), rp.client)
		info, err := rp.provider.UserInfo(ctx, oauth2.StaticTokenSource(&oauth2.Token{AccessToken: active.access}))
		if err != nil || info.Subject != active.identity.Subject {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !rp.revoke(r.Context(), active) {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	s.mu.Lock()
	if current := s.visits[key]; current == v {
		delete(s.visits, key)
		visitKey{client: key.client}.bind(w)
	} else if current != nil && current.session == active {
		current.session = nil
	}
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (rp *relyingParty) browser(w http.ResponseWriter, r *http.Request, q url.Values, key visitKey) {
	s := &rp.store
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.prune(now)
	active := s.visits[key].active(now)
	switch r.URL.Path {
	case "/session":
		user := identity{}
		if active != nil {
			user = active.identity
		}
		_ = json.NewEncoder(w).Encode(user)
		return
	case "/stats":
		_ = json.NewEncoder(w).Encode(map[string]int{"notifications": s.notifications})
		return
	case "/logout", "/logout-hint-get", "/logout-hint-post":
		if r.URL.Path != "/logout" && (r.Header.Get("Sec-Fetch-Site") != "same-origin" || r.Header.Get("Sec-Fetch-Dest") != "document") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if active == nil {
			redirect(w, "/error")
			return
		}
		state := oauth2.GenerateVerifier()
		s.visits[key] = &visit{session: active, logout: state, expires: now.Add(flowTTL)}
		params := url.Values{"post_logout_redirect_uri": {origin + "/signed-out"}, "state": {state}}
		// GET must rely on the signed audience; POST exercises the explicit client match.
		// GET 只依赖签名受众识别客户端，POST 同时核对显式客户端标识。
		if r.URL.Path != "/logout-hint-get" {
			params.Set("client_id", active.identity.ClientID)
		}
		if r.URL.Path != "/logout" {
			params.Set("id_token_hint", active.logoutHint)
		}
		if r.URL.Path == "/logout-hint-post" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action "+rp.metadata.Logout)
			_ = logoutForm.Execute(w, struct {
				Endpoint string
				Params   url.Values
			}{rp.metadata.Logout, params})
			return
		}
		redirect(w, rp.metadata.Logout+"?"+params.Encode())
		return
	case "/signed-out":
		var v *visit
		key, v = s.pending(r, q.Get("state"), true)
		if v == nil || len(q) != 1 {
			redirect(w, "/error")
			return
		}
	case "/local-logout":
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	delete(s.visits, key)
	visitKey{client: key.client}.bind(w)
	redirect(w, key.sessionPath())
}

func (rp *relyingParty) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "application/json")
	path := r.URL.Path
	if r.Host != address || r.URL.RawPath != "" || len(r.URL.RawQuery) > 8192 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	method := http.MethodGet
	if path == "/revoke" || path == "/backchannel" {
		method = http.MethodPost
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	for _, values := range q {
		if len(values) != 1 {
			err = errors.New("ambiguous parameter")
		}
	}
	if err != nil {
		redirect(w, "/error")
		return
	}
	client := primary
	switch path {
	case "/login", "/callback", "/signed-out":
	case "/session", "/userinfo", "/logout", "/logout-hint-get", "/logout-hint-post", "/local-logout", "/revoke":
		if q.Has("client") {
			client = q.Get("client")
			q.Del("client")
		}
		if len(q) != 0 || rp.clients[client] == nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	default:
		if r.URL.RawQuery != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	key := browserKey(r, client)
	switch path {
	case "/ready", "/denied", "/login-required", "/consent-required", "/error":
		w.WriteHeader(http.StatusOK)
	case "/backchannel":
		rp.backchannel(w, r)
	case "/revoke", "/userinfo":
		rp.access(w, r, key)
	case "/login":
		rp.start(w, r, q)
	case "/callback":
		rp.callback(w, r, q)
	default:
		rp.browser(w, r, q, key)
	}
}
