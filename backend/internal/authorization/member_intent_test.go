package authorization

import (
	"fmt"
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

func TestInvitationProofBindsOmittedNames(t *testing.T) {
	draft := InvitationDraft{Email: "person@example.invalid", RequestID: "7bff8637-eae1-4f5f-b634-0cc5bfba020b", Reason: "Approved", TTLUS: 1}
	omitted, err := draft.prepare()
	if err != nil || omitted.input.LoginName != "" || omitted.input.DisplayName != "" {
		t.Fatal("omitted names were required or resolved before approval")
	}
	for _, tc := range []struct {
		login, display string
		equivalent     bool
	}{
		{" \t", "\u3000", true},
		{"person", "", false},
		{"", "Person", false},
	} {
		draft.LoginName, draft.DisplayName = tc.login, tc.display
		decision, err := draft.prepare()
		if err != nil || (decision.binding == omitted.binding) != tc.equivalent {
			t.Fatalf("incorrect proof binding for %q, %q: %v", tc.login, tc.display, err)
		}
	}
}

func TestInvitationBatchSizeAndProofIsolation(t *testing.T) {
	batch := InvitationBatch{TTLUS: 1, Reason: "Approved"}
	if _, err := batch.prepare(); err != ErrInvalid {
		t.Fatal("empty batch accepted")
	}
	for i := 1; i <= 21; i++ {
		login := fmt.Sprintf("member-%d", i)
		recipient := InvitationRecipient{Email: login + "@example.org", LoginName: login, DisplayName: "New member",
			RequestID: fmt.Sprintf("2649dbe0-f334-48c9-a2eb-%012d", i)}
		batch.Recipients = append(batch.Recipients, recipient)
		decision, err := batch.prepare()
		if i > 20 {
			if err != ErrInvalid {
				t.Fatal("batch above the documented limit was accepted")
			}
			continue
		}
		if err != nil || len(decision.batch) != i {
			t.Fatalf("valid batch size %d was not preserved", i)
		}
		if i == 1 {
			single, err := (InvitationDraft{Email: recipient.Email, LoginName: login, DisplayName: recipient.DisplayName,
				RequestID: recipient.RequestID, TTLUS: batch.TTLUS, Reason: batch.Reason}).prepare()
			if err != nil || single.binding == decision.binding {
				t.Fatal("single and batch proofs must be distinct")
			}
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
