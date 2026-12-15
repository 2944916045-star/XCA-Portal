//go:build integration

package passkey

import (
	"errors"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testpasskey"
)

func TestRBACProofAndRoleChangeInOneTransaction(t *testing.T) {
	f := setupPasskeyLogin(t)
	actor, token := f.account(t)
	target, targetSession := f.account(t)
	other, _ := f.account(t)
	second := f.session(t, actor)
	f.exec(t, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now()),($2,'active',now())`, target, other)
	roles := authorization.New(f.pool)
	_, err := roles.Operate(f.ctx, authorization.Operation{Action: "bootstrap", UserID: actor,
		Reason: "isolated fixture", Operator: "local test operator"})
	passkeyError(t, err, nil)
	credential := f.registerLogin(t, token, testpasskey.Options{})
	grant := authorization.Intent{Purpose: "rbac_grant", UserID: target, Role: authorization.MembershipAdmin, Scope: authorization.Global()}
	otherGrant := grant
	otherGrant.UserID = other
	targetBinding, err := grant.Binding()
	passkeyError(t, err, nil)
	options, err := f.keys.BoundStepUpOptions(f.ctx, token, grant.Purpose, targetBinding)
	passkeyError(t, err, nil)
	assertion := credential.assertion(t, options, testpasskey.AssertionOptions{SignCount: 1})
	passkeyError(t, f.keys.VerifyBoundStepUp(f.ctx, token, grant.Purpose, targetBinding, options.FlowID, assertion), nil)

	change := func(session string, intent authorization.Intent, proof string) (authorization.Assignment, error) {
		return roles.WebChange(f.ctx, session, intent, proof, "approved fixture", f.keys.ConsumeBoundStepUp)
	}
	_, err = change(second, grant, options.FlowID)
	passkeyError(t, err, ErrPasskeyInvalidStepUp)
	_, err = change(token, otherGrant, options.FlowID)
	passkeyError(t, err, ErrPasskeyInvalidStepUp)
	results := make(chan error, 2)
	entries := make(chan authorization.Assignment, 2)
	for range 2 {
		go func() { entry, err := change(token, grant, options.FlowID); entries <- entry; results <- err }()
	}
	first, secondErr := <-results, <-results
	if !(first == nil && errors.Is(secondErr, ErrPasskeyInvalidStepUp) || secondErr == nil && errors.Is(first, ErrPasskeyInvalidStepUp)) {
		t.Fatalf("one proof must commit exactly once: %v %v", first, secondErr)
	}
	entry, alt := <-entries, <-entries
	if entry.ID == "" {
		entry = alt
	}
	state, err := roles.MyPermissions(f.ctx, targetSession)
	passkeyError(t, err, nil)
	if len(state.Roles) != 1 {
		t.Fatal("grant did not become effective")
	}
	var recorded bool
	passkeyError(t, f.pool.QueryRow(f.ctx, `SELECT EXISTS(SELECT FROM audit_events WHERE role_assignment_id=$1 AND operation='role.granted' AND actor_source='web' AND actor_id=$2 AND reason='approved fixture' AND domain='rbac')`, entry.ID, actor).Scan(&recorded), nil)
	if !recorded {
		t.Fatal("role grant omitted its attributed audit event")
	}

	duplicate, err := f.keys.BoundOTPProof(f.ctx, token, grant.Purpose, targetBinding)
	passkeyError(t, err, nil)
	_, err = change(token, grant, duplicate)
	passkeyError(t, err, authorization.ErrConflict)
	active, err := roles.Assignments(f.ctx, token, authorization.Filter{UserID: target, Role: authorization.MembershipAdmin, ActiveOnly: true, Limit: 1})
	passkeyError(t, err, nil)
	if len(active.Assignments) != 1 || active.Assignments[0].ID != entry.ID {
		t.Fatal("conflicting grant changed the original assignment")
	}

	revoke := authorization.Intent{Purpose: "rbac_revoke", AssignmentID: entry.ID}
	revokeBinding, err := revoke.Binding()
	passkeyError(t, err, nil)
	otpProof, err := f.keys.BoundOTPProof(f.ctx, token, revoke.Purpose, revokeBinding)
	passkeyError(t, err, nil)
	f.exec(t, `CREATE FUNCTION reject_role_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'isolated audit fault'; END $$;
		CREATE TRIGGER reject_role_audit BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION reject_role_audit()`)
	_, err = change(token, revoke, otpProof)
	passkeyError(t, err, authorization.ErrUnavailable)
	f.exec(t, `DROP TRIGGER reject_role_audit ON audit_events`)
	updated, err := change(token, revoke, otpProof)
	passkeyError(t, err, nil)
	if updated.RevokedAt == nil || updated.RevokedBy == nil || *updated.RevokedBy != actor {
		t.Fatal("revocation history missing")
	}
	state, err = roles.MyPermissions(f.ctx, targetSession)
	passkeyError(t, err, nil)
	if len(state.Roles) != 0 {
		t.Fatal("revoked role stayed effective")
	}

	// The conflicting grant rolled back its proof deletion along with its assignment write.
	// 冲突的授予操作同时回滚了证明消费与分配写入。
	again, err := change(token, grant, duplicate)
	passkeyError(t, err, nil)
	if again.ID == "" || again.ID == entry.ID {
		t.Fatal("grant after rollback did not create a new history entry")
	}
	otherBinding, err := otherGrant.Binding()
	passkeyError(t, err, nil)
	expired, err := f.keys.BoundOTPProof(f.ctx, token, otherGrant.Purpose, otherBinding)
	passkeyError(t, err, nil)
	f.exec(t, "UPDATE passkey_step_up SET expires_at=clock_timestamp()-interval '1 second' WHERE purpose='rbac_grant'")
	_, err = change(token, otherGrant, expired)
	passkeyError(t, err, ErrPasskeyInvalidStepUp)
}

func TestRBACProofRequiresItsIssuingAccountPurposeAndCurrentAuthority(t *testing.T) {
	f := setupPasskeyLogin(t)
	actor, token := f.account(t)
	other, secondToken := f.account(t)
	target, memberToken := f.account(t)
	existing, _ := f.account(t)
	f.exec(t, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now()),($2,'active',now()),($3,'active',now())`, target, existing, other)
	roles := authorization.New(f.pool)
	operate := func(op authorization.Operation) authorization.Assignment {
		t.Helper()
		op.Operator, op.Reason = "local test operator", "isolated fixture"
		entry, err := roles.Operate(f.ctx, op)
		passkeyError(t, err, nil)
		return entry
	}
	admin := operate(authorization.Operation{Action: "bootstrap", UserID: actor})
	_, err := roles.GrantBundle(f.ctx, authorization.Operation{Action: "grant-bundle", UserID: other,
		Bundle: "full_admin", Operator: "local test operator", Reason: "independent administrator"})
	passkeyError(t, err, nil)
	member := operate(authorization.Operation{Action: "grant", UserID: existing, Role: authorization.MembershipAdmin})
	grant := authorization.Intent{Purpose: "rbac_grant", UserID: target, Role: authorization.MembershipAdmin, Scope: authorization.Global()}
	revoke := authorization.Intent{Purpose: "rbac_revoke", AssignmentID: member.ID}
	binding, err := grant.Binding()
	passkeyError(t, err, nil)
	proof, err := f.keys.BoundOTPProof(f.ctx, token, grant.Purpose, binding)
	passkeyError(t, err, nil)
	change := func(session string, intent authorization.Intent) error {
		_, err := roles.WebChange(f.ctx, session, intent, proof, "isolated fixture", f.keys.ConsumeBoundStepUp)
		return err
	}
	passkeyError(t, change(secondToken, grant), ErrPasskeyInvalidStepUp)
	passkeyError(t, change(token, revoke), ErrPasskeyInvalidStepUp)
	operate(authorization.Operation{Action: "revoke", AssignmentID: admin.ID})
	passkeyError(t, change(token, grant), authorization.ErrForbidden)
	actorState, err := roles.MyPermissions(f.ctx, token)
	passkeyError(t, err, nil)
	if len(actorState.Roles) != 2 {
		t.Fatal("loss of role administration must preserve the actor's other two roles")
	}
	state, err := roles.MyPermissions(f.ctx, memberToken)
	passkeyError(t, err, nil)
	if len(state.Roles) != 0 {
		t.Fatal("a proof issued before permission loss changed the target role")
	}
	active, err := roles.Assignments(f.ctx, secondToken, authorization.Filter{UserID: existing, Role: authorization.MembershipAdmin, ActiveOnly: true, Limit: 1})
	passkeyError(t, err, nil)
	if len(active.Assignments) != 1 || active.Assignments[0].ID != member.ID {
		t.Fatal("the original assignment was not preserved")
	}
}

func TestRBACProofRequiresACurrentAuthenticationFactor(t *testing.T) {
	f := setupPasskeyLogin(t)
	actor, token := f.account(t)
	target, memberToken := f.account(t)
	f.exec(t, `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`, target)
	roles := authorization.New(f.pool)
	_, err := roles.Operate(f.ctx, authorization.Operation{Action: "bootstrap", UserID: actor,
		Operator: "local test operator", Reason: "isolated fixture"})
	passkeyError(t, err, nil)
	grant := authorization.Intent{Purpose: "rbac_grant", UserID: target, Role: authorization.MembershipAdmin, Scope: authorization.Global()}
	binding, err := grant.Binding()
	passkeyError(t, err, nil)
	credential := f.registerLogin(t, token, testpasskey.Options{})
	options, err := f.keys.BoundStepUpOptions(f.ctx, token, grant.Purpose, binding)
	passkeyError(t, err, nil)
	assertion := credential.assertion(t, options, testpasskey.AssertionOptions{SignCount: 1})
	passkeyError(t, f.keys.VerifyBoundStepUp(f.ctx, token, grant.Purpose, binding, options.FlowID, assertion), nil)
	passkeyError(t, f.keys.Revoke(f.ctx, token, credential.recordID, f.operation(t)), nil)
	_, err = roles.WebChange(f.ctx, token, grant, options.FlowID, "fixture grant", f.keys.ConsumeBoundStepUp)
	passkeyError(t, err, ErrPasskeyInvalidStepUp)

	proof, err := f.keys.BoundOTPProof(f.ctx, token, grant.Purpose, binding)
	passkeyError(t, err, nil)
	f.exec(t, `UPDATE sessions SET otp_verified_at=NULL WHERE user_id=$1`, actor)
	_, err = roles.WebChange(f.ctx, token, grant, proof, "fixture grant", f.keys.ConsumeBoundStepUp)
	passkeyError(t, err, ErrPasskeyInvalidStepUp)
	_, err = f.keys.BoundOTPProof(f.ctx, token, grant.Purpose, binding)
	passkeyError(t, err, ErrPasskeyRecentOTP)
	state, err := roles.MyPermissions(f.ctx, memberToken)
	passkeyError(t, err, nil)
	if len(state.Roles) != 0 {
		t.Fatal("the target gained a role without a current authentication factor")
	}
}
