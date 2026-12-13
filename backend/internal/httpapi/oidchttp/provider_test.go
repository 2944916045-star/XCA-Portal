package oidchttp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/zitadel/oidc/v3/pkg/oidc"
)

func TestProtocolBoundary(t *testing.T) {
	const issuer = "https://portal.example.invalid"
	h := New(nil, transport.NewSessionCookie(true, time.Hour), &config.Config{OIDCIssuer: issuer, PublicOrigin: issuer, MaxBodyBytes: 128, DependencyTimeout: time.Second}, nil, nil)
	for _, path := range []string{discovery, metadata} {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "outside.invalid"
		r.Header.Set("X-Forwarded-Host", "outside.invalid")
		r.Header.Set("Forwarded", "host=outside.invalid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var m struct {
			Issuer        string   `json:"issuer"`
			Grants        []string `json:"grant_types_supported"`
			Methods       []string `json:"code_challenge_methods_supported"`
			Authorization string   `json:"authorization_endpoint"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &m) != nil || m.Issuer != issuer || m.Authorization != issuer+base+"authorize" || strings.Join(m.Grants, ",") != "authorization_code" || strings.Join(m.Methods, ",") != "S256" || strings.Contains(w.Body.String(), "outside.invalid") {
			t.Fatal("metadata trusted request headers or advertised another grant")
		}
	}
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "token", "", 405}, {"POST", "token", "grant_type=password", 400}, {"POST", "token", "grant_type=refresh_token", 400}, {"POST", "token", "grant_type=authorization_code&client_secret=paste", 400},
		{"POST", "token?code=leaked", "grant_type=authorization_code", 400}, {"POST", "token", "grant_type=authorization_code", 401}, {"GET", "userinfo?access_token=x", "", 400}, {"POST", "revoke", "token=1&token=2", 400}, {"GET", "authorize?scope=openid&scope=email", "", 400},
		{"POST", "token", strings.Repeat("x", 129), 413}, {"GET", "logout?id_token_hint=wrong", "", 400}, {"GET", "applications?user_id=x", "", 403}, {"POST", "decision", "{}", 403},
	} {
		r := httptest.NewRequest(tc.method, base+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "https://another.invalid")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Location") != "" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("%s %s: status %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
}
func TestProtocolLogsOmitSecrets(t *testing.T) {
	var b bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&b, &slog.HandlerOptions{ReplaceAttr: SafeLogAttr}))
	const marker = "private-material"
	e := oidc.ErrInvalidGrant().WithDescription(marker)
	e.State = marker
	logger.Log(context.Background(), slog.LevelWarn, "auth request redirect", slog.Any("oidc_error", e),
		slog.Any("auth_request", &oidc.AuthRequest{ClientID: marker, RedirectURI: marker}),
		slog.String("url", "https://rp.invalid/callback?state="+marker))
	if strings.Contains(b.String(), marker) || !strings.Contains(b.String(), "invalid_grant") {
		t.Fatal("protocol log must contain only the rejection class")
	}
}
