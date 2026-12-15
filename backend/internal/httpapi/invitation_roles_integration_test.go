//go:build integration

package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func roleDraft(target, role string) string {
	return withPreset(target, memberFields+`,"role_preset":"`+role+`"`)
}

func (f adminFixture) globalInvitationProof(t *testing.T, target string) string {
	t.Helper()
	body := f.request(t, f.access, f.accessID, "POST", inviteOptions, `{"method":"email_otp","target":`+target+`}`, adminOrigin, 200)
	var proof struct {
		ID string `json:"step_up_id"`
	}
	if json.Unmarshal([]byte(body), &proof) != nil || proof.ID == "" {
		t.Fatal("missing bound global invitation proof")
	}
	return proof.ID
}

func TestRoleInvitationRejectsUnauthorizedCreationAndOTPDowngrade(t *testing.T) {
	f := adminSetup(t)
	ordinaryProof := f.inviteProof(t, withPreset(inviteDraft, memberFields))
	for _, role := range []string{"membership_admin", "activity_admin", "operations_admin", "full_admin"} {
		target := roleDraft(inviteDraft, role)
		f.request(t, f.manager, f.managerID, "POST", inviteOptions, `{"method":"passkey","target":`+target+`}`, adminOrigin, 403)
		f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(target, ordinaryProof), adminOrigin, 403)
	}
	full := roleDraft(inviteDraft, "full_admin")
	batch := strings.Replace(batchDraft, recipientTwo, roleDraft(recipientTwo, "full_admin"), 1)
	f.request(t, f.manager, f.managerID, "POST", inviteOptions, `{"method":"passkey","target":`+batch+`}`, adminOrigin, 403)
	for _, target := range []string{full, batch} {
		f.request(t, f.access, f.accessID, "POST", inviteOptions, `{"method":"email_otp","target":`+target+`}`, adminOrigin, 400)
		body := f.request(t, f.access, f.accessID, "POST", inviteOptions, `{"method":"passkey","target":`+target+`}`, adminOrigin, 403)
		if !strings.Contains(body, `"passkey_required"`) {
			t.Fatal("global invitation suggested OTP when no eligible Passkey was present")
		}
	}
	proof := f.globalInvitationProof(t, roleDraft(inviteDraft, "operations_admin"))
	for _, other := range []string{full, inviteDraft, roleDraft(inviteDraft, "activity_admin")} {
		f.request(t, f.access, f.accessID, "POST", invitePath, inviteWrite(other, proof), adminOrigin, 400)
	}
	f.assertEmptyBatch(t)
}

func TestRoleInvitationBatchBindsIndividualGrantsAndCreator(t *testing.T) {
	f := adminSetup(t)
	first, second := roleDraft(recipientOne, "operations_admin"), roleDraft(recipientTwo, "membership_admin")
	target := strings.NewReplacer(recipientOne, first, recipientTwo, second).Replace(batchDraft)
	proof := f.globalInvitationProof(t, target)
	post := func(value string, status int) string {
		t.Helper()
		return f.request(t, f.access, f.accessID, "POST", batchPath, inviteWrite(`{"target":`+value+`}`, proof), adminOrigin, status)
	}
	post(strings.Replace(target, first, recipientOne, 1), 400)
	post(strings.Replace(target, second, roleDraft(recipientTwo, "activity_admin"), 1), 400)
	post(strings.Replace(target, second, roleDraft(recipientTwo, "full_admin"), 1), 400)
	f.assertEmptyBatch(t)
	body := post(target, 201)
	var items []az.InvitationCreated
	if json.Unmarshal([]byte(body), &items) != nil || len(items) != 2 || strings.Contains(body, "approval_") ||
		!slices.Equal(items[0].Invitation.Roles, []string{"activity_admin", "membership_admin"}) ||
		!slices.Equal(items[1].Invitation.Roles, []string{"membership_admin"}) {
		t.Fatal("wrong role snapshots or exposed grant identifiers")
	}
	post(target, 400)
	id := items[0].Invitation.ID
	revoke := `{"invitation_id":"` + id + `","reason":"Review ended"}`
	f.request(t, f.manager, f.managerID, "POST", inviteOptions, `{"method":"email_otp","target":`+revoke+`}`, adminOrigin, 403)
	proof = f.globalInvitationProof(t, revoke)
	f.request(t, f.access, f.accessID, "DELETE", invitePath+"/"+id, inviteWrite(`{"reason":"Review ended"}`, proof), adminOrigin, 204)
	body = f.request(t, f.access, f.accessID, "GET", invitePath+"/"+id, "", "", 200)
	var record az.AdminInvitation
	if json.Unmarshal([]byte(body), &record) != nil || record.Status != "revoked" || !slices.Equal(record.Roles, items[0].Invitation.Roles) || strings.Contains(body, items[0].Token) {
		t.Fatal("revocation changed the authorized role snapshot or exposed a credential")
	}
}
