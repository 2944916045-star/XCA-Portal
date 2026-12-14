//go:build integration

package passkey

import (
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testpasskey"
)

func TestMembershipStatusProofBindsIntentAndRollsBackWithAudit(t *testing.T) {
	f := setupPasskeyLogin(t)
	actor, token := f.account(t)
	otherActor, otherToken := f.account(t)
	target, _ := f.account(t)
	otherTarget, _ := f.account(t)
	otherSession := f.session(t, actor)
	roles := az.NewWithProof(f.pool, f.keys.ConsumeBoundStepUp)
	for _, id := range []string{actor, otherActor} {
		f.exec(t, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`, id)
		_, err := roles.Operate(f.ctx, az.Operation{Action: "grant", UserID: id, Role: az.MembershipAdmin, Operator: "test", Reason: "isolated fixture"})
		passkeyError(t, err, nil)
	}
	device := f.registerLogin(t, token, testpasskey.Options{})
	change := az.MembershipChange{Status: "pending", Version: 0, Reason: "application received"}
	binding, err := roles.MembershipBinding(f.ctx, token, target, change)
	passkeyError(t, err, nil)
	options, err := f.keys.BoundStepUpOptions(f.ctx, token, az.MembershipStatusPurpose, binding)
	passkeyError(t, err, nil)
	assertion := device.assertion(t, options, testpasskey.AssertionOptions{SignCount: 1})
	passkeyError(t, f.keys.VerifyBoundStepUp(f.ctx, token, az.MembershipStatusPurpose, binding, options.FlowID, assertion), nil)
	apply := func(session, id string, input az.MembershipChange, proof string) error {
		_, err := az.WithAuthorizedWrite(f.ctx, roles, session, az.MembershipManage, az.Global(), []string{id}, func(tx az.WriteTx) (bool, error) {
			return true, tx.ChangeStatus(id, input, proof)
		})
		return err
	}
	passkeyError(t, apply(otherSession, target, change, options.FlowID), ErrPasskeyInvalidStepUp)
	passkeyError(t, apply(otherToken, target, change, options.FlowID), ErrPasskeyInvalidStepUp)
	passkeyError(t, apply(token, otherTarget, change, options.FlowID), ErrPasskeyInvalidStepUp)
	altered := change
	altered.Reason = "different decision"
	passkeyError(t, apply(token, target, altered, options.FlowID), ErrPasskeyInvalidStepUp)
	wrongPurpose, err := f.keys.BoundOTPProof(f.ctx, token, "rbac_grant", binding)
	passkeyError(t, err, nil)
	passkeyError(t, apply(token, target, change, wrongPurpose), ErrPasskeyInvalidStepUp)
	f.exec(t, `CREATE FUNCTION reject_member_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'isolated audit fault'; END $$;
		CREATE TRIGGER reject_member_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION reject_member_audit()`)
	passkeyError(t, apply(token, target, change, options.FlowID), az.ErrUnavailable)
	f.exec(t, `DROP TRIGGER reject_member_audit ON audit_events`)
	passkeyError(t, apply(token, target, change, options.FlowID), nil)
	passkeyError(t, apply(token, target, change, options.FlowID), az.ErrMemberConflict)
	change.Version, change.Status = 1, "active"
	passkeyError(t, apply(token, target, change, options.FlowID), ErrPasskeyInvalidStepUp)
	binding, err = roles.MembershipBinding(f.ctx, token, target, change)
	passkeyError(t, err, nil)
	recovery, err := f.keys.BoundOTPProof(f.ctx, token, az.MembershipStatusPurpose, binding)
	passkeyError(t, err, nil)
	passkeyError(t, apply(token, target, change, recovery), nil)
	var attributed int
	passkeyError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_events WHERE target_user_id=$1 AND actor_id=$2 AND actor_source='web' AND reason=$3 AND domain='membership'`, target, actor, change.Reason).Scan(&attributed), nil)
	if attributed != 2 {
		t.Fatalf("expected only the two committed operations, got %d", attributed)
	}
}
