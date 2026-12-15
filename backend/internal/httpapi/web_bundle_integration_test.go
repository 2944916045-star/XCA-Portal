//go:build integration

package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/passkeyhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/rbachttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testpasskey"
)

const bundlePath = "/api/v1/rbac/assignments/bundle"

func bundleTarget(userID, bundle string) string {
	return fmt.Sprintf(`{"user_id":"%s","bundle":"%s","scope":"global"}`, userID, bundle)
}

func bundleOptions(target, method string) string {
	return fmt.Sprintf(`{"purpose":"rbac_bundle","target":%s,"method":"%s"}`, target, method)
}

func bundleRequest(target, proof string) string {
	return fmt.Sprintf(`%s,"step_up_id":"%s","reason":"approved delegation"}`, strings.TrimSuffix(target, "}"), proof)
}

func bundleResult(t *testing.T, body, actor, target string, want ...az.Role) {
	t.Helper()
	var result struct {
		Assignments []az.Assignment `json:"assignments"`
	}
	if json.Unmarshal([]byte(body), &result) != nil || result.Assignments == nil || len(result.Assignments) != len(want) {
		t.Fatalf("expected only the new assignments for %v", want)
	}
	for i, a := range result.Assignments {
		if a.ID == "" || a.UserID != target || a.Role != want[i] || a.Scope != az.Global() || !a.Effective ||
			a.GrantedBy == nil || *a.GrantedBy != actor || a.GrantSource != "web" || a.GrantReason != "approved delegation" {
			t.Fatalf("incorrect assignment for %s", want[i])
		}
	}
}

func operationsGrant(t *testing.T, f adminFixture, userID string) string {
	t.Helper()
	target := bundleTarget(userID, "operations_admin")
	raw := f.request(t, f.access, f.accessID, "POST", rbachttp.OptionsPath, bundleOptions(target, "email_otp"), adminOrigin, 200)
	var proof struct {
		ID string `json:"step_up_id"`
	}
	if json.Unmarshal([]byte(raw), &proof) != nil || proof.ID == "" {
		t.Fatal("missing operations bundle proof")
	}
	return bundleRequest(target, proof.ID)
}

func TestOperationsBundleDelegatesOnlyMissingRoles(t *testing.T) {
	f := adminSetup(t)
	post := func(path, body string, want int) string {
		t.Helper()
		return f.request(t, f.access, f.accessID, "POST", path, body, adminOrigin, want)
	}
	target := bundleTarget(f.managerID, "operations_admin")
	intent := bundleOptions(target, "email_otp")
	f.request(t, f.manager, f.managerID, "POST", rbachttp.OptionsPath, intent, adminOrigin, 403)
	post(rbachttp.OptionsPath, bundleOptions(bundleTarget(f.accessID, "operations_admin"), "email_otp"), 403)
	post(rbachttp.OptionsPath, bundleOptions(bundleTarget(f.ordinaryID, "operations_admin"), "email_otp"), 409)
	post(rbachttp.OptionsPath, strings.Replace(intent, "operations_admin", "access_admin", 1), 400)
	post(rbachttp.OptionsPath, strings.Replace(intent, "global", "department", 1), 400)
	post(rbachttp.OptionsPath, strings.Replace(intent, `"bundle":`, `"role":"activity_admin","bundle":`, 1), 400)
	grant := operationsGrant(t, f, f.managerID)
	f.request(t, f.access, f.accessID, "POST", bundlePath, grant, "https://untrusted.invalid", 403)
	f.request(t, f.access, f.managerID, "POST", bundlePath, grant, adminOrigin, 401)
	post(bundlePath, strings.Replace(grant, f.managerID, f.accessID, 1), 403)
	post(bundlePath, strings.Replace(grant, "operations_admin", "full_admin", 1), 400)
	post(bundlePath, strings.Replace(grant, `"bundle":`, `"roles":["access_admin"],"bundle":`, 1), 400)
	for _, role := range []string{"activity_admin", "access_admin"} {
		post(rbachttp.AssignmentsPath, strings.Replace(grant, `"bundle":"operations_admin"`, `"role":"`+role+`"`, 1), 400)
	}
	bundleResult(t, post(bundlePath, grant, 201), f.accessID, f.managerID, az.ActivityAdmin)
	post(bundlePath, grant, 400)
	bundleResult(t, post(bundlePath, operationsGrant(t, f, f.managerID), 201), f.accessID, f.managerID)
	f.request(t, f.manager, f.managerID, "GET", rbachttp.CatalogPath, "", "", 403)
	f.request(t, f.manager, f.managerID, "POST", bundlePath, grant, adminOrigin, 403)
}

func TestWebBundleRechecksCurrentAuthorityAndTargetAfterStepUp(t *testing.T) {
	f := adminSetup(t)
	ctx := t.Context()
	roles := az.New(f.pool)
	_, target := f.activeMember(t, "grant-target")
	grant := operationsGrant(t, f, target)
	if _, err := roles.Operate(ctx, az.Operation{
		Action: "disable-account", UserID: target, Operator: "test", Reason: "account closed",
	}); err != nil {
		t.Fatal(err)
	}
	f.request(t, f.access, f.accessID, "POST", bundlePath, grant, adminOrigin, 409)

	grantor, actor := f.activeMember(t, "second-grantor")
	assignments, err := roles.GrantBundle(ctx, az.Operation{
		Action: "grant-bundle", UserID: actor, Bundle: "full_admin", Operator: "test", Reason: "additional grantor",
	})
	if err != nil || len(assignments) != 3 {
		t.Fatalf("could not establish second grantor: %v", err)
	}
	f.access, f.accessID = grantor, actor
	grant = operationsGrant(t, f, f.managerID)
	if _, err := roles.Operate(ctx, az.Operation{
		Action: "revoke", AssignmentID: assignments[0].ID, Operator: "test", Reason: "handover",
	}); err != nil {
		t.Fatal(err)
	}
	f.request(t, f.access, actor, "POST", bundlePath, grant, adminOrigin, 403)
}

func fullBundleProof(t *testing.T, f adminFixture, target string) string {
	t.Helper()
	opts := f.request(t, f.access, "", "POST", passkeyhttp.RegistrationOptionsPath, `{}`, adminOrigin, 200)
	var reg passkey.PasskeyOptions
	if err := json.Unmarshal([]byte(opts), &reg); err != nil {
		t.Fatal(err)
	}
	encoded, ok := reg.PublicKey.User.ID.(string)
	handle, err := base64.RawURLEncoding.DecodeString(encoded)
	if !ok || err != nil || len(handle) != 32 {
		t.Fatal("invalid registration handle")
	}
	authenticator := testpasskey.NewAuthenticator(t)
	id := []byte("bundle-test-passkey")
	creation := authenticator.Registration(t, reg.PublicKey.Challenge.String(), "localhost", adminOrigin, id, testpasskey.Options{})
	body, err := json.Marshal(map[string]any{"flow_id": reg.FlowID, "credential": creation})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, passkeyhttp.RegistrationVerifyPath, bytes.NewReader(body))
	r.AddCookie(f.access)
	r.Header.Set("Origin", adminOrigin)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-XCA-Auth-Operation", "59a060d9-f84d-46ec-a800-61e10d2879d4")
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("registration status: %d", w.Code)
	}
	options := f.request(t, f.access, f.accessID, "POST", rbachttp.OptionsPath, bundleOptions(target, "passkey"), adminOrigin, 200)
	var flow passkey.PasskeyAuthenticationOptions
	if err := json.Unmarshal([]byte(options), &flow); err != nil {
		t.Fatal(err)
	}
	assertion := authenticator.Assertion(t, flow.PublicKey.Challenge.String(), "localhost", adminOrigin, id, handle, testpasskey.AssertionOptions{SignCount: 1})
	verify, err := json.Marshal(map[string]any{"purpose": "rbac_bundle", "target": json.RawMessage(target), "flow_id": flow.FlowID, "credential": assertion})
	if err != nil {
		t.Fatal(err)
	}
	f.request(t, f.access, f.accessID, "POST", bundlePath, bundleRequest(target, flow.FlowID), adminOrigin, 400)
	f.request(t, f.access, f.accessID, "POST", rbachttp.VerifyPath, strings.Replace(string(verify), f.ordinaryID, f.managerID, 1), adminOrigin, 400)
	f.request(t, f.access, f.accessID, "POST", rbachttp.VerifyPath, string(verify), adminOrigin, 204)
	return flow.FlowID
}

func TestFullBundleRequiresPasskeyAndCommitsAllGrantsWithAudit(t *testing.T) {
	f := adminSetup(t)
	ctx := t.Context()
	if _, err := f.pool.Exec(ctx, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`, f.ordinaryID); err != nil {
		t.Fatal(err)
	}
	post := func(path, body string, want int) string {
		t.Helper()
		return f.request(t, f.access, f.accessID, "POST", path, body, adminOrigin, want)
	}
	target := bundleTarget(f.ordinaryID, "full_admin")
	post(rbachttp.OptionsPath, bundleOptions(target, "email_otp"), 400)
	if !strings.Contains(post(rbachttp.OptionsPath, bundleOptions(target, "passkey"), 403), `"passkey_required"`) {
		t.Fatal("an administrator without a Passkey must not be offered OTP recovery for full delegation")
	}
	proof := fullBundleProof(t, f, target)
	grant := bundleRequest(target, proof)
	post(bundlePath, bundleRequest(bundleTarget(f.managerID, "full_admin"), proof), 400)
	post(bundlePath, strings.Replace(grant, "full_admin", "operations_admin", 1), 400)
	if _, err := f.pool.Exec(ctx, `CREATE FUNCTION reject_access_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'isolated audit rejection'; END $$;
		CREATE TRIGGER reject_access_audit BEFORE INSERT ON audit_events FOR EACH ROW
		WHEN (NEW.role_id='access_admin') EXECUTE FUNCTION reject_access_audit()`); err != nil {
		t.Fatal(err)
	}
	post(bundlePath, grant, 503)
	var assignments, events int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM role_assignments WHERE user_id=$1),
		(SELECT count(*) FROM audit_events WHERE target_user_id=$1 AND operation='role.granted')`, f.ordinaryID).Scan(&assignments, &events); err != nil {
		t.Fatal(err)
	}
	if assignments != 0 || events != 0 {
		t.Fatalf("partial bundle after audit fault: %d grants, %d events", assignments, events)
	}
	if _, err := f.pool.Exec(ctx, `DROP TRIGGER reject_access_audit ON audit_events`); err != nil {
		t.Fatal(err)
	}
	bundleResult(t, post(bundlePath, grant, 201), f.accessID, f.ordinaryID, az.MembershipAdmin, az.ActivityAdmin, az.AccessAdmin)
	post(bundlePath, grant, 400)
	var correlations int
	if err := f.pool.QueryRow(ctx, `SELECT count(DISTINCT role_assignment_id),count(DISTINCT correlation_id) FROM audit_events
		WHERE operation='role.granted' AND actor_source='web' AND actor_id=$1 AND target_user_id=$2
		AND reason='approved delegation'`, f.accessID, f.ordinaryID).Scan(&events, &correlations); err != nil {
		t.Fatal(err)
	}
	if events != 3 || correlations != 1 {
		t.Fatalf("expected three correlated web grant events, got %d events and %d correlations", events, correlations)
	}
	f.request(t, f.ordinary, f.ordinaryID, "GET", rbachttp.CatalogPath, "", "", 200)
}
