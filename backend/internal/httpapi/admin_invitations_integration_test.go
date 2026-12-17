//go:build integration

package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/rbachttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
)

const (
	invitePath      = rbachttp.InvitationsPath
	inviteOptions   = invitePath + "/step-up/options"
	inviteRequestID = "5ea5e208-6ea1-4a18-a712-ff9f516ef636"
	inviteDraft     = `{"email":"New.Account@Example.invalid ","login_name":"NEW-ACCOUNT","display_name":"New Account","ttl_us":3600000000,"request_id":"` + inviteRequestID + `","reason":"New project participant"}`
)

func (f adminFixture) inviteProof(t *testing.T, target string) string {
	t.Helper()
	body := f.request(t, f.manager, f.managerID, "POST", inviteOptions, `{"method":"email_otp","target":`+target+`}`, adminOrigin, 200)
	var proof struct {
		ID string `json:"step_up_id"`
	}
	if json.Unmarshal([]byte(body), &proof) != nil || proof.ID == "" {
		t.Fatal("missing invitation proof")
	}
	return proof.ID
}

func inviteWrite(target, proof string) string {
	return strings.TrimSuffix(target, "}") + `,"step_up_id":"` + proof + `"}`
}

func (f adminFixture) postInvitation(t *testing.T, draft string) az.InvitationCreated {
	t.Helper()
	proof := f.inviteProof(t, draft)
	body := f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(draft, proof), adminOrigin, 201)
	var result az.InvitationCreated
	if json.Unmarshal([]byte(body), &result) != nil || len(result.Token) != 43 || strings.Count(body, result.Token) != 1 {
		t.Fatal("creation must return the invitation credential exactly once")
	}
	return result
}

func TestInvitationHTTPEmailOnlyProof(t *testing.T) {
	f := adminSetup(t)
	const draft = `{"email":"private@example.invalid","ttl_us":3600000000,"request_id":"` + inviteRequestID + `","reason":"New participant","account_type":"member"}`
	for _, invalid := range []string{`"real_name":"Private"`, `"login_name":null`, `"display_name":null`,
		`"login_name":"one","login_name":"two"`, `"display_name":42`, `"login_name":"guest"`} {
		options := `{"method":"email_otp","target":` + withPreset(draft, invalid) + `}`
		f.request(t, f.manager, f.managerID, "POST", inviteOptions, options, adminOrigin, 400)
	}
	proof := f.inviteProof(t, draft)
	for _, changed := range []string{`"login_name":"replacement"`, `"display_name":"Replacement"`} {
		body := f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(withPreset(draft, changed), proof), adminOrigin, 400)
		if !strings.Contains(body, "invalid_or_expired_step_up") {
			t.Fatal("an unapproved name did not invalidate the proof")
		}
	}
	body := f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(draft, proof), adminOrigin, 201)
	var created az.InvitationCreated
	if json.Unmarshal([]byte(body), &created) != nil || created.Invitation.AccountType != invitation.Member ||
		!strings.HasPrefix(created.Invitation.LoginName, "user-") || strings.Contains(body, `"display_name"`) || strings.Contains(body, `"real_name"`) {
		t.Fatal("email-only invitation lost the preset, initial login or directory privacy")
	}
}

func TestInvitationHTTPPrivacyRecoveryAndAuditIsolation(t *testing.T) {
	f := adminSetup(t)
	created := f.postInvitation(t, inviteDraft)
	item := created.Invitation
	if item.Status != "active" || item.CreatorID == nil || *item.CreatorID != f.managerID || item.LoginName != "new-account" ||
		item.Reason == nil || *item.Reason != "New project participant" || item.UserID != nil || item.Operator != nil ||
		item.Roles == nil || len(item.Roles) != 0 {
		t.Fatal("wrong creation attribution or business state")
	}
	var stored bool
	digest := sha256.Sum256([]byte(created.Token))
	if err := f.pool.QueryRow(t.Context(), `SELECT token_digest=$1 AND email='new.account@example.invalid'
		AND NOT EXISTS (SELECT FROM users WHERE login_name='new-account') FROM invitations WHERE id=$2`, digest[:], item.ID).Scan(&stored); err != nil || !stored {
		t.Fatal("D1 digest, normalized address or separation of account activation was lost")
	}
	get := func(path string) string {
		t.Helper()
		body := f.request(t, f.manager, f.managerID, "GET", path, "", "", 200)
		for _, private := range []string{created.Token, "new.account@example.invalid", `"email"`, `"token"`, "token_digest", "step_up_id", inviteRequestID} {
			if strings.Contains(strings.ToLower(body), strings.ToLower(private)) {
				t.Fatal("private material in an invitation read response")
			}
		}
		return body
	}
	for _, path := range []string{invitePath + "/" + item.ID, invitePath + "?request_id=" + inviteRequestID,
		invitePath + "?creator_id=" + f.managerID + "&status=active&limit=1", rbachttp.OverviewPath} {
		body := get(path)
		if !strings.Contains(body, item.ID) || path == rbachttp.OverviewPath && !strings.Contains(body, `"active_invitations":1`) {
			t.Fatal("missing committed invitation from authorized query")
		}
	}
	query := rbachttp.AuditPath + "?actor_source=web&invitation_id=" + item.ID
	var page az.AuditPage
	if json.Unmarshal([]byte(get(query)), &page) != nil || len(page.Events) != 1 || page.Events[0].Operation != "invitation.created" ||
		page.Events[0].ActorID == nil || *page.Events[0].ActorID != f.managerID || page.Events[0].TargetUserID != nil {
		t.Fatal("creation audit must identify the invitation, not invent a target account")
	}
	event := page.Events[0]
	get(rbachttp.AuditPath + "/" + event.ID)
	activity := f.activityAdmin(t)
	for _, path := range []string{rbachttp.AuditPath + "/" + event.ID, query, rbachttp.AuditPath + "?correlation_id=" + event.CorrelationID, rbachttp.OverviewPath} {
		body := f.request(t, activity, "", "GET", path, "", "", 403)
		if strings.Contains(body, item.ID) || strings.Contains(body, event.ID) || strings.Contains(body, "active_invitations") {
			t.Fatal("activity administrator learned invitation history")
		}
		body = f.request(t, f.access, f.accessID, "GET", path, "", "", 200)
		if !strings.Contains(body, item.ID) || !strings.Contains(body, event.ID) || strings.Contains(body, created.Token) {
			t.Fatal("global administrator must see the event without the invitation credential")
		}
	}
	proof := f.inviteProof(t, fmt.Sprintf(`{"invitation_id":%q,"reason":"Withdraw offer"}`, item.ID))
	revoke := inviteWrite(`{"reason":"Withdraw offer"}`, proof)
	f.request(t, f.manager, "", "DELETE", invitePath+"/"+f.ordinaryID, revoke, adminOrigin, 400)
	f.request(t, f.manager, "", "DELETE", invitePath+"/"+item.ID, revoke, adminOrigin, 204)
	f.request(t, f.manager, "", "DELETE", invitePath+"/"+item.ID, revoke, adminOrigin, 400)
	if strings.Contains(get(invitePath+"?status=active"), item.ID) || !strings.Contains(get(invitePath+"?status=revoked"), item.ID) ||
		!strings.Contains(get(query), `"operation":"invitation.revoked"`) || !strings.Contains(get(rbachttp.OverviewPath), `"active_invitations":0`) {
		t.Fatal("revocation did not update all authorized views")
	}
	f.request(t, f.manager, "", "POST", inviteOptions, `{"target":{"invitation_id":"`+item.ID+`","reason":"Repeat"},"method":"passkey"}`, adminOrigin, 409)
}

func TestInvitationHTTPRejectsCrossRoleMassAssignmentAndUnsafeInputs(t *testing.T) {
	f := adminSetup(t)
	options := `{"target":` + inviteDraft + `,"method":"email_otp"}`
	path := invitePath + "/" + inviteRequestID
	f.request(t, nil, "", "GET", invitePath, "", "", 401)
	f.request(t, f.manager, f.ordinaryID, "POST", inviteOptions, options, adminOrigin, 401)
	f.request(t, f.manager, "", "POST", inviteOptions, options, "", 403)
	f.request(t, f.manager, "", "POST", invitePath, "{}", "https://untrusted.invalid", 403)
	f.request(t, f.manager, "", "GET", path, "", "", 404)
	f.request(t, f.manager, "", "PUT", invitePath, "{}", adminOrigin, 405)
	validProof := strings.Repeat("A", 43)
	denied := func(cookie *http.Cookie) {
		f.request(t, cookie, "", "GET", invitePath, "", "", 403)
		f.request(t, cookie, "", "GET", path, "", "", 403)
		f.request(t, cookie, "", "POST", inviteOptions, options, adminOrigin, 403)
		f.request(t, cookie, "", "POST", invitePath, inviteWrite(inviteDraft, validProof), adminOrigin, 403)
		f.request(t, cookie, "", "DELETE", path, inviteWrite(`{"reason":"Denied"}`, validProof), adminOrigin, 403)
	}
	denied(f.activityAdmin(t))
	denied(f.ordinary)
	member, _ := f.activeMember(t, "regular-member")
	denied(member)
	for _, input := range []string{strings.Replace(options, `"reason":`, `"actor_id":"other","reason":`, 1),
		strings.Replace(options, `"email":`, `"email":"x","email":`, 1), strings.Replace(options, "3600000000", "0", 1),
		strings.Replace(options, "3600000000", "31536000000001", 1), strings.Replace(options, "project", "admin@example.invalid", 1),
		strings.Replace(options, "project", "123456", 1), strings.Replace(options, "project", validProof, 1), options + "{}"} {
		f.request(t, f.manager, "", "POST", inviteOptions, input, adminOrigin, 400)
	}
	f.request(t, f.manager, "", "POST", invitePath, inviteWrite(inviteDraft, validProof)+strings.Repeat(" ", 2048), adminOrigin, 413)
	for _, query := range []string{"limit=51", "cursor=broken", "from=2026-01-01T00:00:00Z&to=2026-05-01T00:00:00Z", "creator_id=bad", "status=active&status=revoked", "status=pending", "email=x", "request_id=" + strings.Repeat("a", 1024)} {
		f.request(t, f.manager, "", "GET", invitePath+"?"+query, "", "", 400)
	}
	var count int
	if err := f.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM invitations)+(SELECT count(*) FROM passkey_step_up)+(SELECT count(*) FROM audit_events WHERE target_type='invitation')`).Scan(&count); err != nil || count != 0 {
		t.Fatal("rejected requests wrote an invitation, proof or business audit")
	}
}

func TestInvitationHTTPConflictAndTerminalStates(t *testing.T) {
	f := adminSetup(t)
	created := f.postInvitation(t, inviteDraft)
	usedID := created.Invitation.ID
	duplicate := strings.NewReplacer(inviteRequestID, f.accessID, "NEW-ACCOUNT", "another-login").Replace(inviteDraft)
	registered := strings.NewReplacer(inviteRequestID, f.ordinaryID, "New.Account", "applicant", "NEW-ACCOUNT", "applicant").Replace(inviteDraft)
	for _, target := range []string{duplicate, registered} {
		proof := f.inviteProof(t, target)
		f.request(t, f.manager, "", "POST", invitePath, inviteWrite(target, proof), adminOrigin, 409)
	}
	if _, err := f.pool.Exec(t.Context(), `UPDATE invitations SET user_id=$1, used_at=clock_timestamp(), active_slot=false WHERE id=$2`, f.ordinaryID, usedID); err != nil {
		t.Fatal(err)
	}
	expired, _, err := invitation.NewStore(f.pool).Create(t.Context(), invitation.CreateInput{LoginName: "past", Email: "past@example.invalid", DisplayName: "Past", TTL: invitation.MinTTL})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ status, id string }{{"expired", expired.ID}, {"used", usedID}} {
		response := f.request(t, f.manager, "", "GET", invitePath+"?status="+tc.status, "", "", 200)
		var page az.InvitationPage
		if json.Unmarshal([]byte(response), &page) != nil || len(page.Invitations) != 1 || page.Invitations[0].ID != tc.id || strings.Contains(response, created.Token) {
			t.Fatal("wrong terminal status or recovered credential")
		}
		if tc.status == "used" && (page.Invitations[0].UserID == nil || *page.Invitations[0].UserID != f.ordinaryID) {
			t.Fatal("missing activation account")
		}
		f.request(t, f.manager, "", "POST", inviteOptions, `{"method":"passkey","target":{"invitation_id":"`+tc.id+`","reason":"Too late"}}`, adminOrigin, 409)
	}
	body := f.request(t, f.manager, "", "GET", rbachttp.AuditPath+"?operation=invitation.used&actor_id="+f.ordinaryID, "", "", 200)
	if !strings.Contains(body, usedID) || strings.Contains(body, created.Token) || strings.Contains(body, "@") {
		t.Fatal("incorrect activation event projection")
	}
}

func TestInvitationHTTPPaginationAndOwnRequestRecovery(t *testing.T) {
	f := adminSetup(t)
	first := f.postInvitation(t, inviteDraft)
	draft := strings.NewReplacer(inviteRequestID, f.accessID, "NEW-ACCOUNT", "second", "New.Account", "second").Replace(inviteDraft)
	second := f.postInvitation(t, draft)
	get := func(query string, cookie *http.Cookie) az.InvitationPage {
		t.Helper()
		var page az.InvitationPage
		if err := json.Unmarshal([]byte(f.request(t, cookie, "", "GET", invitePath+"?"+query, "", "", 200)), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	page := get("limit=1", f.manager)
	if page.NextCursor == nil || len(page.Invitations) != 1 || page.Invitations[0].ID != second.Invitation.ID {
		t.Fatal("newest invitation missing")
	}
	last := get("limit=1&cursor="+url.QueryEscape(*page.NextCursor), f.manager)
	if last.NextCursor != nil || len(last.Invitations) != 1 || last.Invitations[0].ID != first.Invitation.ID {
		t.Fatal("incorrect invitation continuation")
	}
	if len(get("request_id="+inviteRequestID, f.access).Invitations) != 0 || len(get("creator_id="+f.managerID, f.access).Invitations) != 2 {
		t.Fatal("request recovery crossed operators or combined role lacked read access")
	}
}
