package authorization

import (
	"math"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
)

func TestInvitationBindingRejectsDurationOverflowAndPrivateAuditText(t *testing.T) {
	draft := InvitationDraft{Email: "invite@example.invalid", LoginName: "invited", DisplayName: "Applicant", RequestID: "7bff8637-eae1-4f5f-b634-0cc5bfba020b", Reason: "Approved"}
	for _, us := range []int64{math.MinInt64, -1, 0, invitation.MaxTTL.Microseconds() + 1, math.MaxInt64} {
		draft.TTLUS = us
		if _, err := draft.prepare(); err != ErrInvalid {
			t.Fatalf("accepted invalid duration %d", us)
		}
	}
	for _, us := range []int64{1, invitation.MaxTTL.Microseconds()} {
		draft.TTLUS = us
		decision, err := draft.prepare()
		if err != nil || decision.input.TTL.Microseconds() != us {
			t.Fatalf("duration boundary %d was not preserved", us)
		}
	}
	for _, secret := range []string{"member@example.invalid", "OTP 123456", "Cookie: x", "Authorization: abc", "step_up_id=x", "token = x", "https://example.invalid/#invite=" + strings.Repeat("Q", 43)} {
		draft.Reason = secret
		if _, err := draft.prepare(); err != ErrInvalid {
			t.Fatal("accepted unsafe invitation reason")
		}
		if _, err := (MembershipChange{Status: "pending", Reason: secret}).Binding(draft.RequestID); err != ErrInvalid {
			t.Fatal("accepted unsafe membership reason")
		}
		if (Operation{Action: "bootstrap", UserID: draft.RequestID, Reason: "Approved", Operator: secret}).Valid() {
			t.Fatal("accepted unsafe operator label")
		}
	}
}

func TestMemberBindingCoversExactlyOneDecision(t *testing.T) {
	const target = "7bff8637-eae1-4f5f-b634-0cc5bfba020b"
	base := MembershipChange{Version: 7, Status: "suspended", Reason: "review: on hold"}
	want, err := base.Binding(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target string
		change MembershipChange
	}{
		{"7bff8637-eae1-4f5f-b634-0cc5bfba020c", base},
		{target, MembershipChange{8, base.Status, base.Reason}},
		{target, MembershipChange{7, "left", base.Reason}},
		{target, MembershipChange{7, base.Status, "another review"}},
	} {
		got, err := tc.change.Binding(tc.target)
		if err != nil || got == want {
			t.Fatalf("changed decision retained proof binding: %v", err)
		}
	}
	for _, invalid := range []MembershipChange{{-1, "pending", "application"}, {maxMemberVersion + 1, "active", "application"}, {0, "admin", "request"}, {0, "pending", " \t"}, {0, "pending", "one\ntwo"}} {
		if _, err := invalid.Binding(target); err != ErrInvalid {
			t.Fatalf("invalid intent did not fail closed: %v", err)
		}
	}
}
