//go:build integration

package passkey

import (
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testpasskey"
)

func TestInvitationProofBindsCanonicalDecisionAndCommitsWithAudit(t *testing.T) {
	f := setupPasskeyLogin(t)
	actor, token := f.account(t)
	other, otherToken := f.account(t)
	otherSession := f.session(t, actor)
	roles := az.NewWithProof(f.pool, f.keys.ConsumeBoundStepUp)
	for _, id := range []string{actor, other} {
		f.exec(t, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`, id)
		_, err := roles.Operate(f.ctx, az.Operation{Action: "grant", UserID: id, Role: az.MembershipAdmin, Operator: "test", Reason: "isolated fixture"})
		passkeyError(t, err, nil)
	}
	binding := func(target az.InvitationTarget) string {
		t.Helper()
		value, err := az.WithAuthorizedRead(f.ctx, roles, token, target.Permission(), az.Global(), func(tx az.ReadTx) (string, error) {
			return tx.InvitationBinding(target)
		})
		passkeyError(t, err, nil)
		return value
	}
	draft := az.InvitationDraft{Email: "  INVITED@example.invalid  ", LoginName: "INVITED", DisplayName: "New applicant", TTLUS: 3600000000, RequestID: actor, Reason: " Review completed "}
	device := f.registerLogin(t, token, testpasskey.Options{})
	digest := binding(draft)
	options, err := f.keys.BoundStepUpOptions(f.ctx, token, draft.Purpose(), digest)
	passkeyError(t, err, nil)
	assertion := device.assertion(t, options, testpasskey.AssertionOptions{SignCount: 1})
	passkeyError(t, f.keys.VerifyBoundStepUp(f.ctx, token, draft.Purpose(), digest, options.FlowID, assertion), nil)
	create := func(session string, target az.InvitationDraft, proof string, want error) az.InvitationCreated {
		t.Helper()
		result, err := az.WithAuthorizedWrite(f.ctx, roles, session, az.InvitationCreate, az.Global(), nil, func(tx az.WriteTx) (az.InvitationCreated, error) {
			return tx.CreateInvitation(target, proof)
		})
		passkeyError(t, err, want)
		if err != nil && (result.Token != "" || result.Invitation.ID != "") {
			t.Fatal("uncommitted invitation escaped the authorization transaction")
		}
		return result
	}
	create(otherSession, draft, options.FlowID, ErrPasskeyInvalidStepUp)
	create(otherToken, draft, options.FlowID, ErrPasskeyInvalidStepUp)
	for _, change := range []func(*az.InvitationDraft){
		func(d *az.InvitationDraft) { d.Email = "another@example.invalid" },
		func(d *az.InvitationDraft) { d.LoginName = "replacement" },
		func(d *az.InvitationDraft) { d.DisplayName += "!" },
		func(d *az.InvitationDraft) { d.TTLUS++ },
		func(d *az.InvitationDraft) { d.RequestID = other },
		func(d *az.InvitationDraft) { d.Reason = "Different reason" },
	} {
		target := draft
		change(&target)
		create(token, target, options.FlowID, ErrPasskeyInvalidStepUp)
	}
	otherPurpose, err := f.keys.BoundOTPProof(f.ctx, token, az.MembershipStatusPurpose, digest)
	passkeyError(t, err, nil)
	create(token, draft, otherPurpose, ErrPasskeyInvalidStepUp)
	draft.Email, draft.LoginName, draft.Reason = "invited@example.invalid", "invited", "Review completed"
	const fault = `CREATE TRIGGER invitation_fault BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION reject_invite_audit()`
	const repair = `DROP TRIGGER invitation_fault ON audit_events`
	f.exec(t, `CREATE FUNCTION reject_invite_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'audit fault'; END $$;`+fault)
	create(token, draft, options.FlowID, az.ErrUnavailable)
	f.exec(t, repair)
	created := create(token, draft, options.FlowID, nil)
	if created.Invitation.ID == "" || created.Token == "" {
		t.Fatal("failed to commit after rollback")
	}
	create(token, draft, options.FlowID, ErrPasskeyInvalidStepUp)
	duplicate, err := f.keys.BoundOTPProof(f.ctx, token, draft.Purpose(), digest)
	passkeyError(t, err, nil)
	create(token, draft, duplicate, invitation.ErrConflict)
	revoke := az.InvitationRevocation{ID: created.Invitation.ID, Reason: "Application withdrawn"}
	proof, err := f.keys.BoundOTPProof(f.ctx, token, revoke.Purpose(), binding(revoke))
	passkeyError(t, err, nil)
	apply := func(target az.InvitationRevocation, id string, want error) {
		t.Helper()
		_, err := az.WithAuthorizedWrite(f.ctx, roles, token, az.InvitationRevoke, az.Global(), nil, func(tx az.WriteTx) (bool, error) {
			return true, tx.RevokeInvitation(target, id)
		})
		passkeyError(t, err, want)
	}
	apply(revoke, duplicate, ErrPasskeyInvalidStepUp)
	apply(az.InvitationRevocation{ID: other, Reason: revoke.Reason}, proof, ErrPasskeyInvalidStepUp)
	apply(az.InvitationRevocation{ID: revoke.ID, Reason: "Different"}, proof, ErrPasskeyInvalidStepUp)
	f.exec(t, fault)
	apply(revoke, proof, az.ErrUnavailable)
	f.exec(t, repair)
	apply(revoke, proof, nil)
	apply(revoke, proof, ErrPasskeyInvalidStepUp)
	var events int
	passkeyError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_events WHERE invitation_id=$1 AND actor_id=$2 AND actor_source='web'`, revoke.ID, actor).Scan(&events), nil)
	if events != 2 {
		t.Fatalf("expected two committed invitation events, got %d", events)
	}
}
