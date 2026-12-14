package rbachttp

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

func TestRBACReadBudgetAndOriginBeforeDependencyAccess(t *testing.T) {
	const origin = "https://portal.example.invalid"
	h := New(nil, nil, transport.NewSessionCookie(false, 0), &config.Config{PublicOrigin: origin, MaxBodyBytes: 1024, DependencyTimeout: time.Second}).(*handler)
	request := func(path, method, from string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if from != "" {
			r.Header.Set("Origin", from)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status=%d want=%d, headers=%v", w.Code, want, w.Header())
		}
		return w
	}
	request(AssignmentsPath, "POST", "", http.StatusForbidden)
	request(MinePath, "PUT", origin, http.StatusMethodNotAllowed)
	request(MinePath, "GET", "", http.StatusUnauthorized)
	now := time.Now().Add(time.Minute)
	for range 24 {
		if h.reads.Admit(netip.MustParseAddr("192.0.2.1"), now) != 0 {
			t.Fatal("test budget should accept the full burst")
		}
	}
	w := request(MinePath, "GET", "", http.StatusTooManyRequests)
	if w.Header().Get("Retry-After") != "1" {
		t.Fatalf("Retry-After=%q", w.Header().Get("Retry-After"))
	}
	request(AssignmentsPath, "POST", origin, http.StatusUnauthorized)
}

func TestMalformedStepUpRequestsSpendWriteQuotaWithoutDependencyAccess(t *testing.T) {
	synctest.Test(t, checkMalformedStepUpWriteQuota)
}

func checkMalformedStepUpWriteQuota(t *testing.T) {
	cfg := config.Config{PublicOrigin: "https://portal.example.invalid", MaxBodyBytes: 1024, DependencyTimeout: time.Second}
	cookie := transport.NewSessionCookie(false, 0)
	h := New(nil, nil, cookie, &cfg)
	token, _, err := session.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	call := func(path, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Origin", cfg.PublicOrigin)
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie.Cookie(token, false))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("path=%s status=%d want=%d", path, w.Code, want)
		}
		if want == http.StatusTooManyRequests && w.Header().Get("Retry-After") == "" {
			t.Fatal("missing write quota retry interval")
		}
	}
	const target = `{"assignment_id":"11111111-1111-4111-8111-111111111111"}`
	call(OptionsPath, `{"purpose":"rbac_revoke","target":`+target+`,"method":"sms"}`, http.StatusBadRequest)
	call(VerifyPath, `{"purpose":"rbac_revoke","target":`+target+`,"credential":{},"flow_id":"invalid"}`, http.StatusBadRequest)
	for range 22 {
		call(AssignmentsPath, `{}`, http.StatusBadRequest)
	}
	call(OptionsPath, `{}`, http.StatusTooManyRequests)
	call(VerifyPath, `{}`, http.StatusTooManyRequests)
	call(AssignmentsPath, `{}`, http.StatusTooManyRequests)
	call(InvitationsPath, `{}`, http.StatusTooManyRequests)
	call(InvitationsPath+"/step-up/options", `{}`, http.StatusTooManyRequests)
	call(InvitationsPath+"/step-up/verify", `{}`, http.StatusTooManyRequests)
}
