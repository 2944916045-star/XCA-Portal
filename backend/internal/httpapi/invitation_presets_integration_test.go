//go:build integration

package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
)

func withPreset(target, fields string) string {
	return strings.TrimSuffix(target, "}") + `,` + fields + `}`
}

const memberFields = `"account_type":"member","department_slugs":["networks","ai"]`

func TestInvitationRejectsForgedOrMalformedPresets(t *testing.T) {
	f := adminSetup(t)
	for _, fields := range []string{
		`"role":"membership_admin"`, `"account_type":null`, `"account_type":""`, `"account_type":"admin"`,
		`"account_type":"member","account_type":"portal"`, `"department_slugs":null`, `"department_slugs":["ai"]`,
		`"account_type":"member","department_slugs":["unknown"]`, `"account_type":"member","department_slugs":["ai","ai"]`,
		memberFields + `,"approval_assignment_id":"` + f.managerID + `"`,
		`"role_preset":"membership_admin"`, `"role_preset":null`, `"role_preset":""`,
		memberFields + `,"role_preset":"access_admin"`, memberFields + `,"role_preset":"super_admin"`,
		memberFields + `,"role_preset":"none","role_preset":"full_admin"`, memberFields + `,"roles":["access_admin"]`,
		memberFields + `,"approval_access_id":"` + f.accessID + `"`, memberFields + `,"approval_activity_id":"` + f.managerID + `"`,
	} {
		f.request(t, f.manager, f.managerID, "POST", inviteOptions, `{"method":"email_otp","target":`+withPreset(inviteDraft, fields)+`}`, adminOrigin, 400)
	}
}

func TestInvitationPresetBindsApproval(t *testing.T) {
	f := adminSetup(t)
	draft := withPreset(inviteDraft, memberFields)
	f.request(t, f.ordinary, f.ordinaryID, "POST", inviteOptions, `{"method":"email_otp","target":`+draft+`}`, adminOrigin, 403)
	proof := f.inviteProof(t, draft)
	for _, changed := range []string{inviteDraft, withPreset(inviteDraft, `"account_type":"member"`), strings.Replace(draft, "networks", "hardware", 1)} {
		body := f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(changed, proof), adminOrigin, 400)
		if !strings.Contains(body, "invalid_or_expired_step_up") {
			t.Fatal("changed preset did not invalidate the proof")
		}
	}
	canonical := strings.Replace(draft, `"networks","ai"`, `"ai","networks"`, 1)
	body := f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(canonical, proof), adminOrigin, 201)
	var created az.InvitationCreated
	if json.Unmarshal([]byte(body), &created) != nil || created.Invitation.AccountType != invitation.Member ||
		!slices.Equal(created.Invitation.DepartmentSlugs, []string{"ai", "networks"}) || strings.Contains(body, "approval_assignment_id") {
		t.Fatal("wrong preset or private authorization provenance in response")
	}
}

func TestBatchInvitationPresetBindsEachRowAndRecoversWithoutTokens(t *testing.T) {
	f := adminSetup(t)
	member := withPreset(recipientOne, memberFields)
	draft := strings.Replace(batchDraft, recipientOne, member, 1)
	proof := f.inviteProof(t, draft)
	post := func(target string, want int) string {
		t.Helper()
		return f.request(t, f.manager, f.managerID, "POST", batchPath, inviteWrite(`{"target":`+target+`}`, proof), adminOrigin, want)
	}
	for _, other := range []string{batchDraft, strings.Replace(draft, "networks", "events", 1),
		strings.Replace(batchDraft, recipientTwo, withPreset(recipientTwo, memberFields), 1),
		strings.Replace(draft, recipientTwo, withPreset(recipientTwo, `"account_type":"member"`), 1)} {
		if !strings.Contains(post(other, 400), "invalid_or_expired_step_up") {
			t.Fatal("proof did not distinguish batch recipient approvals")
		}
	}
	f.assertEmptyBatch(t)
	var rows []az.InvitationCreated
	if json.Unmarshal([]byte(post(draft, 201)), &rows) != nil || len(rows) != 2 || rows[0].Invitation.AccountType != invitation.Member ||
		!slices.Equal(rows[0].Invitation.DepartmentSlugs, []string{"ai", "networks"}) || rows[1].Invitation.AccountType != invitation.Portal ||
		rows[1].Invitation.DepartmentSlugs == nil || len(rows[1].Invitation.DepartmentSlugs) != 0 {
		t.Fatal("batch lost one of its recipient overrides")
	}
	for _, row := range rows {
		body := f.request(t, f.manager, f.managerID, "GET", invitePath+"/"+row.Invitation.ID, "", "", 200)
		var item az.AdminInvitation
		if json.Unmarshal([]byte(body), &item) != nil || item.AccountType != row.Invitation.AccountType ||
			!slices.Equal(item.DepartmentSlugs, row.Invitation.DepartmentSlugs) || strings.Contains(body, row.Token) || strings.Contains(body, "approval_assignment_id") {
			t.Fatal("recovered invitation disclosed credentials or lost its approved preset")
		}
	}
}

func TestRegrantInvalidatesMemberInvitationProof(t *testing.T) {
	f := adminSetup(t)
	draft := withPreset(inviteDraft, memberFields)
	proof := f.inviteProof(t, draft)
	ctx := t.Context()
	var assignment string
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM role_assignments WHERE user_id=$1 AND role_id='membership_admin' AND revoked_at IS NULL`, f.managerID).Scan(&assignment); err != nil {
		t.Fatal(err)
	}
	svc := az.New(f.pool)
	if _, err := svc.Operate(ctx, az.Operation{Action: "revoke", AssignmentID: assignment, Operator: "staff", Reason: "End term"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Operate(ctx, az.Operation{Action: "grant", UserID: f.managerID, Role: az.MembershipAdmin, Operator: "staff", Reason: "New term"}); err != nil {
		t.Fatal(err)
	}
	body := f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(draft, proof), adminOrigin, 400)
	if !strings.Contains(body, "invalid_or_expired_step_up") {
		t.Fatal("old approval was accepted after the grant was replaced")
	}
	f.postInvitation(t, draft)
}
