//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/rbachttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRBACRouterPrivacyAndHTTPRecoveryProof(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	admin, adminID := accountFixture(t, pool, "rbac-operator")
	member, memberID := accountFixture(t, pool, "club-member")
	_, err = authorization.New(pool).Operate(ctx, authorization.Operation{Action: "bootstrap", UserID: adminID,
		Operator: "integration", Reason: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`, memberID); err != nil {
		t.Fatal(err)
	}
	const origin = "http://localhost:4100"
	cfg := config.Config{Environment: "test", PublicOrigin: origin, MaxBodyBytes: 2048, SessionTTL: time.Hour,
		DependencyTimeout: time.Second, RateLimitHMACKey: make([]byte, 32),
		Passkeys: config.PasskeyConfig{Enabled: true, RPID: "localhost", RPName: "Tests", RecentOTP: time.Minute}}
	h, err := NewAuthHandler(pool, nil, cfg)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body, originHeader string, cookie *http.Cookie, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(context.Background())
		if originHeader != "" {
			r.Header.Set("Origin", originHeader)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	call("GET", rbachttp.MinePath, "", "", nil, 401)
	call("GET", rbachttp.CatalogPath, "", "", member, 403)
	call("GET", rbachttp.AssignmentsPath, "", "", member, 403)
	call("GET", rbachttp.CatalogPath, "", "", admin, 200)
	call("GET", rbachttp.AssignmentsPath+"?limit=1&role=access_admin", "", "", admin, 200)

	intent := fmt.Sprintf(`{"purpose":"rbac_grant","method":"email_otp","target":{"user_id":"%s","role":"membership_admin","scope":"global"}}`, memberID)
	call("POST", rbachttp.OptionsPath, intent, "", admin, 403)
	call("POST", rbachttp.OptionsPath, intent, origin, member, 403)
	call("POST", rbachttp.OptionsPath, strings.Replace(intent, `"global"`, `"department"`, 1), origin, admin, 400)
	proofRaw := call("POST", rbachttp.OptionsPath, intent, origin, admin, 200)
	var proof struct {
		ID string `json:"step_up_id"`
	}
	if json.Unmarshal([]byte(proofRaw), &proof) != nil || proof.ID == "" {
		t.Fatal("missing proof")
	}
	grant := fmt.Sprintf(`{"user_id":"%s","role":"membership_admin","scope":"global","reason":"fixture","step_up_id":"%s"}`, memberID, proof.ID)
	// Hold the directory row across requests so HTTP error codes distinguish rejection from a lock wait.
	// 在请求间持有目录行锁，通过 HTTP 状态码区分前置拒绝与锁等待。
	blocker, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback(context.Background())
	if _, err := blocker.Exec(ctx, "SELECT id FROM roles WHERE id='access_admin' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	call("POST", rbachttp.AssignmentsPath, grant, origin, member, 403)
	call("POST", rbachttp.AssignmentsPath, strings.Replace(grant, `"reason":`, `"granted_by":`, 1), origin, admin, 400)
	call("POST", rbachttp.AssignmentsPath, strings.Replace(grant, memberID, adminID, 1), origin, admin, 403)
	call("POST", rbachttp.AssignmentsPath, strings.Replace(grant, "membership_admin", "access_admin", 1), origin, admin, 400)
	call("POST", rbachttp.AssignmentsPath, grant, origin, admin, 503)
	if err := blocker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	raw := call("POST", rbachttp.AssignmentsPath, grant, origin, admin, 201)
	var assignment authorization.Assignment
	if json.Unmarshal([]byte(raw), &assignment) != nil || assignment.ID == "" {
		t.Fatal("missing assignment")
	}
	mine := call("GET", rbachttp.MinePath, "", "", member, 200)
	if strings.Contains(mine, adminID) || strings.Contains(mine, "grant_reason") {
		t.Fatal("private permissions payload incorrect")
	}
	var permissions authorization.Effective
	if err := json.Unmarshal([]byte(mine), &permissions); err != nil || permissions.UserID != memberID {
		t.Fatal("permissions do not identify the member session's account")
	}
	if !slices.Contains(permissions.Permissions, authorization.MembershipRead) ||
		!slices.Contains(permissions.Permissions, authorization.InvitationRead) ||
		!slices.Contains(permissions.Permissions, authorization.InvitationCreate) ||
		!slices.Contains(permissions.Permissions, authorization.InvitationRevoke) ||
		!slices.Contains(permissions.Permissions, authorization.AuditMembershipRead) ||
		slices.Contains(permissions.Permissions, authorization.AuditRBACRead) {
		t.Fatal("member session did not receive only its own audit domain")
	}
	adminMine := call("GET", rbachttp.MinePath, "", "", admin, 200)
	var adminPermissions authorization.Effective
	if err := json.Unmarshal([]byte(adminMine), &adminPermissions); err != nil || adminPermissions.UserID != adminID {
		t.Fatal("permissions do not identify the administrator session's account")
	}
	if !slices.Contains(adminPermissions.Permissions, authorization.AuditRBACRead) ||
		slices.Contains(adminPermissions.Permissions, authorization.InvitationRead) ||
		slices.Contains(adminPermissions.Permissions, authorization.InvitationCreate) ||
		slices.Contains(adminPermissions.Permissions, authorization.InvitationRevoke) ||
		slices.Contains(adminPermissions.Permissions, authorization.AuditMembershipRead) {
		t.Fatal("access administrator did not receive only its own audit domain")
	}
	call("DELETE", rbachttp.AssignmentsPath+"/"+assignment.ID, fmt.Sprintf(`{"reason":"fixture","step_up_id":"%s"}`, proof.ID), origin, admin, 400)
}
