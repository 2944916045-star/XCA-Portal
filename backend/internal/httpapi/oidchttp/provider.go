package oidchttp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/emailcode"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/authhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

const (
	base      = "/api/v1/oidc/"
	discovery = "/.well-known/openid-configuration"
	metadata  = "/.well-known/oauth-authorization-server"
)

type provider struct {
	op.UnimplementedServer
	db       *pgxpool.Pool
	cfg      *config.Config
	cookie   transport.SessionCookie
	protocol http.Handler
	limits   [3]authhttp.SessionBudget
	email    *emailcode.Service
	passkeys *passkey.Passkeys
}

func Matches(path string) bool {
	return strings.HasPrefix(path, base) || path == discovery || path == metadata
}

func New(db *pgxpool.Pool, cookie transport.SessionCookie, cfg *config.Config, email *emailcode.Service, passkeys *passkey.Passkeys) http.Handler {
	if cfg.OIDCIssuer == "" {
		return nil
	}
	p := &provider{db: db, cfg: cfg, cookie: cookie, email: email, passkeys: passkeys}
	p.protocol = op.RegisterServer(p, op.Endpoints{
		Authorization: op.NewEndpoint(base + "authorize"),
		Token:         op.NewEndpoint(base + "token"),
		Userinfo:      op.NewEndpoint(base + "userinfo"),
		JwksURI:       op.NewEndpoint(base + "jwks"),
		Revocation:    op.NewEndpoint(base + "revoke"),
		EndSession:    op.NewEndpoint(base + "logout"),
	}, op.WithServerCORSOptions(nil))
	return p
}

// Keep protocol categories, not library-supplied request fields or decoder errors.
// 保留协议错误类别，不记录库附带的请求字段或解码错误。
func SafeLogAttr(groups []string, a slog.Attr) slog.Attr {
	// The protocol library also logs the complete redirect separately from its error group.
	// 协议库还会在错误分组之外单独记录完整的重定向地址。
	if a.Key == "url" {
		return slog.Attr{}
	}
	for _, g := range groups {
		if g == "auth_request" || (g == "oidc_error" && a.Key != "type") {
			return slog.Attr{}
		}
	}
	return a
}

func reply(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
func reject(w http.ResponseWriter, status int, code string) {
	slog.Warn("oidc request rejected", "type", code, "status", status)
	reply(w, status, map[string]string{"error": code})
}

func (p *provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	transport.SetSecurityHeaders(w)
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	path := r.URL.Path
	if path == base+"logout" && r.Method == "GET" && r.URL.RawQuery != "" && strings.Contains(r.Header.Get("Accept"), "text/html") {
		w = &logoutNavigation{ResponseWriter: w}
	}
	methods := "GET"
	budget := 0
	switch path {
	case discovery, metadata, base + "openid-configuration", base + "oauth-authorization-server", base + "jwks":
	case base + "authorize", base + "logout":
		methods = "GET, POST"
		budget = 1
	case base + "userinfo":
		methods = "GET, POST"
		budget = 2
	case base + "token", base + "revoke":
		methods = "POST"
		budget = 2
	case base + "applications":
		methods = "GET, POST"
		budget = 1
	case base + "decision", base + "interaction", passkeyOptions, passkeyVerify, otpRequest, otpVerify:
		methods = "POST"
		budget = 1
	default:
		reject(w, 404, "invalid_request")
		return
	}
	if r.URL.RawPath != "" || (r.Method != "GET" && r.Method != "POST") || !strings.Contains(methods, r.Method) {
		w.Header().Set("Allow", methods)
		reject(w, 405, "invalid_request")
		return
	}
	ip, err := transport.SourceIP(r, p.cfg.TrustedProxies)
	if err != nil {
		reject(w, 400, "invalid_request")
		return
	}
	if wait := p.limits[budget].Admit(ip, time.Now()); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		reject(w, 429, "temporarily_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), p.cfg.DependencyTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	r.Body = http.MaxBytesReader(w, r.Body, min(p.cfg.MaxBodyBytes, 16384))
	switch path {
	case base + "interaction", base + "decision", base + "applications", passkeyOptions, passkeyVerify, otpRequest, otpVerify:
		p.portal(w, r, ip)
		return
	}
	if !prepareProtocol(w, r) {
		return
	}
	switch path {
	case discovery, metadata, base + "openid-configuration", base + "oauth-authorization-server":
		p.metadata(w)
	default:
		p.protocol.ServeHTTP(protocolWriter{w, path}, r)
	}
}

type protocolWriter struct {
	http.ResponseWriter
	path string
}

func (w protocolWriter) WriteHeader(status int) {
	if status == http.StatusUnauthorized {
		challenge := `Basic realm="oidc"`
		if w.path == base+"userinfo" {
			challenge = `Bearer error="invalid_token"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
	}
	w.ResponseWriter.WriteHeader(status)
}

func prepareProtocol(w http.ResponseWriter, r *http.Request) bool {
	invalid := func() bool { reject(w, 400, "invalid_request"); return false }
	if len(r.URL.RawQuery) > 8192 {
		return invalid()
	}
	if r.Method == "POST" {
		typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if r.URL.RawQuery != "" || err != nil || typ != "application/x-www-form-urlencoded" {
			return invalid()
		}
	}
	if err := r.ParseForm(); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			reject(w, 413, "invalid_request")
			return false
		}
		return invalid()
	}
	for k, v := range r.Form {
		if len(v) != 1 {
			return invalid()
		}
		name := strings.ToLower(k)
		if name != k {
			switch name {
			case "state", "nonce", "id_token_hint", "client_id", "post_logout_redirect_uri", "redirect_uri", "code_challenge", "code_challenge_method":
				return invalid()
			}
		}
		if r.Method == "GET" {
			switch name {
			case "access_token", "token", "code", "code_verifier", "client_secret", "client_assertion", "refresh_token", "id_token", "logout_token", "password":
				return invalid()
			case "id_token_hint":
				if r.URL.Path != base+"logout" {
					return invalid()
				}
			}
		}
	}
	// Validate before the library can reflect state in an error redirect. Empty means omitted.
	// 在协议库把状态写入错误回调前校验，空值按缺省处理。
	if !stateValue.MatchString(r.Form.Get("state")) {
		return invalid()
	}
	if r.URL.Path == base+"logout" && r.Method == "GET" {
		r.URL.RawQuery = ""
		r.RequestURI = r.URL.RequestURI()
	}
	switch r.URL.Path {
	case base + "token", base + "revoke":
		if r.URL.Path == base+"token" && r.Form.Get("grant_type") != "authorization_code" {
			if !r.Form.Has("grant_type") {
				return invalid()
			}
			reject(w, 400, "unsupported_grant_type")
			return false
		}
		if r.Form.Has("client_secret") || r.Form.Has("client_assertion") || r.Form.Has("client_assertion_type") || r.Form.Has("scope") || (r.URL.Path == base+"revoke" && r.Form.Has("grant_type")) {
			return invalid()
		}
		if _, _, ok := r.BasicAuth(); !ok || len(r.Header.Values("Authorization")) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="oidc"`)
			reject(w, 401, "invalid_client")
			return false
		}
	case base + "userinfo":
		if len(r.Form) != 0 || len(r.Header.Values("Authorization")) != 1 || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			reject(w, 401, "invalid_token")
			return false
		}
	}
	return true
}

func (p *provider) metadata(w http.ResponseWriter) {
	url := p.cfg.OIDCIssuer + base
	reply(w, 200, map[string]any{
		"issuer":                                     p.cfg.OIDCIssuer,
		"authorization_endpoint":                     url + "authorize",
		"token_endpoint":                             url + "token",
		"userinfo_endpoint":                          url + "userinfo",
		"jwks_uri":                                   url + "jwks",
		"revocation_endpoint":                        url + "revoke",
		"end_session_endpoint":                       url + "logout",
		"response_types_supported":                   []string{"code"},
		"response_modes_supported":                   []string{"query"},
		"grant_types_supported":                      []string{"authorization_code"},
		"code_challenge_methods_supported":           []string{"S256"},
		"subject_types_supported":                    []string{"public"},
		"id_token_signing_alg_values_supported":      []string{"RS256"},
		"token_endpoint_auth_methods_supported":      []string{"client_secret_basic"},
		"revocation_endpoint_auth_methods_supported": []string{"client_secret_basic"},
		"scopes_supported":                           []string{"openid", "profile", "email"},
		"claims_supported":                           []string{"iss", "sub", "aud", "iat", "exp", "auth_time", "nonce", "sid", "amr", "name", "preferred_username", "email"},
		"request_uri_parameter_supported":            false,
		"frontchannel_logout_supported":              false,
		"claims_parameter_supported":                 false,
		"request_parameter_supported":                false,
		"backchannel_logout_supported":               true,
		"backchannel_logout_session_supported":       true,
	})
}

func (p *provider) Keys(ctx context.Context, _ *op.Request[struct{}]) (*op.Response, error) {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	defer tx.Rollback(ctx)
	keys, err := oidcstore.PublicKeys(ctx, tx, p.cfg.OIDCIssuer)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	return op.NewResponse(keys), nil
}
