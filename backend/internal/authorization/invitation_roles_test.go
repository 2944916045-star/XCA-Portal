package authorization

import (
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
)

func TestInvitationRolePresetSnapshots(t *testing.T) {
	draft := InvitationDraft{Email: "person@example.invalid", LoginName: "person", DisplayName: "Person", RequestID: "9c79e95c-7cc5-4b36-8f8a-3ff4417d79d4", TTLUS: 1, Reason: "Approved"}
	bindings := make(map[string]bool)
	for preset, roles := range map[InvitationRolePreset][]string{
		"none": {}, "membership_admin": {"membership_admin"}, "activity_admin": {"activity_admin"},
		"operations_admin": {"activity_admin", "membership_admin"}, "full_admin": {"access_admin", "activity_admin", "membership_admin"},
	} {
		draft.AccountType, draft.RolePreset = invitation.Portal, preset
		if _, err := draft.prepare(); len(roles) != 0 && err != ErrInvalid {
			t.Fatalf("portal accepted %s: %v", preset, err)
		}
		draft.AccountType = invitation.Member
		decision, err := draft.prepare()
		if err != nil || !slices.Equal(decision.input.Roles, roles) || bindings[decision.binding] {
			t.Fatalf("missing or ambiguous approval for %s: %v", preset, err)
		}
		bindings[decision.binding] = true
	}
	for _, invalid := range []InvitationRolePreset{"access_admin", "other", "FULL_ADMIN"} {
		draft.RolePreset = invalid
		if _, err := draft.prepare(); err != ErrInvalid {
			t.Fatalf("accepted unsupported role preset %s", invalid)
		}
	}
	for _, forged := range [][]string{{"access_admin"}, {"membership_admin", "access_admin"}, {"activity_admin", "activity_admin"}, {"membership_admin", "activity_admin"}, {"activity_admin", "other"}} {
		if (invitation.Preset{AccountType: invitation.Member, Roles: forged}).Valid() {
			t.Fatalf("accepted noncanonical stored role set %v", forged)
		}
	}
}
