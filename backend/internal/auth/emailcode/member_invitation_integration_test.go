//go:build integration

package emailcode

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
)

const approvalReason = "Approve new cohort"

type memberActivation struct {
	activationFixture
	creator, grant, messageID string
}

// Start from a real portal activation, with neither a seeded member nor an out-of-band grant.
// 从普通邀请激活开始，不预置成员或绕过授权服务写入角色。
func prepareMemberActivation(t *testing.T, role az.InvitationRolePreset) memberActivation {
	t.Helper()
	ctx := t.Context()
	f := prepareActivation(t)
	admin := f.verify(ctx)
	f.assertActivated(t, admin)
	cfg := f.cfg
	cfg.PublicOrigin = "http://localhost:4100"
	cfg.Passkeys = config.PasskeyConfig{Enabled: true, RPID: "localhost", RPName: "Tests", RecentOTP: 5 * time.Minute}
	keys, err := passkey.NewPasskeys(f.pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	svc := az.NewWithProof(f.pool, keys.ConsumeBoundStepUp)
	op := az.Operation{Action: "bootstrap", UserID: admin.userID, Operator: "intake", Reason: "First administrator"}
	if _, err := svc.Operate(ctx, op); err != nil {
		t.Fatal(err)
	}
	state, err := svc.MyPermissions(ctx, admin.cookie)
	if err != nil || len(state.Roles) != 3 || !slices.Contains(state.Permissions, az.InvitationCreate) ||
		!slices.Contains(state.Permissions, az.AssignmentGrant) || !slices.Contains(state.Permissions, az.ActivityManage) {
		t.Fatalf("full administrator not effective in the original session: %v", err)
	}
	var grant string
	if err := f.pool.QueryRow(ctx, `SELECT id::text FROM role_assignments WHERE user_id=$1 AND role_id='membership_admin' AND revoked_at IS NULL`, admin.userID).Scan(&grant); err != nil {
		t.Fatal(err)
	}
	draft := az.InvitationDraft{Email: testEmail(t), LoginName: "new-member", DisplayName: "Approved member", RolePreset: role,
		RequestID: "013cbc97-ed0b-4bf0-8847-50d7b420bfbb", TTLUS: time.Hour.Microseconds(), Reason: approvalReason,
		Preset: invitation.Preset{AccountType: invitation.Member, DepartmentSlugs: []string{"networks", "ai"}}}
	intent, err := az.WithAuthorizedRead(ctx, svc, admin.cookie, az.InvitationCreate, az.Global(), func(tx az.ReadTx) (az.InvitationIntent, error) {
		return tx.InvitationBinding(draft)
	})
	if err != nil {
		t.Fatal(err)
	}
	proof, err := keys.BoundOTPProof(ctx, admin.cookie, intent.Purpose, intent.Binding)
	if err != nil {
		t.Fatal(err)
	}
	created, err := az.WithAuthorizedWrite(ctx, svc, admin.cookie, az.InvitationCreate, az.Global(), nil, func(tx az.WriteTx) (az.InvitationCreated, error) {
		return tx.CreateInvitation(draft, proof)
	})
	if err != nil {
		t.Fatal(err)
	}
	f.item, err = invitation.NewStore(f.pool).Get(ctx, created.Invitation.ID)
	if err != nil || f.item.AccountType != invitation.Member || !slices.Equal(f.item.DepartmentSlugs, []string{"ai", "networks"}) {
		t.Fatalf("stored approval differs from confirmed preset: %v", err)
	}
	f.flowID = request(t, f.svc, draft.Email, created.Token, "192.0.2.89").FlowID
	messageID, code := mailpitMessage(t, draft.Email, "")
	f.code = code
	waitDelivered(t, f.pool, f.flowID)
	return memberActivation{f, admin.userID, grant, messageID}
}

func (f memberActivation) activate(ctx context.Context, operation string) activationResult {
	cookie, identity, err := f.sessions.VerifyWithOperation(ctx, f.svc, f.flowID, f.code, operation)
	return activationResult{cookie, identity.UserID, err}
}

const memberOperation = "6aa85472-11ab-4c99-97a0-41885c278a5a"

func (f memberActivation) assertUnconsumed(t *testing.T, r activationResult, want error) {
	t.Helper()
	if !errors.Is(r.err, want) || r.cookie != "" || r.userID != "" {
		t.Fatalf("unexpected verification outcome: %v", r.err)
	}
	var intact bool
	err := f.pool.QueryRow(t.Context(), `SELECT i.used_at IS NULL AND i.user_id IS NULL AND c.used_at IS NULL
		AND NOT EXISTS(SELECT FROM users WHERE email=i.email OR login_name=i.login_name)
		AND NOT EXISTS(SELECT FROM membership_departments)
		AND NOT EXISTS(SELECT FROM sessions WHERE user_id<>$3)
		AND NOT EXISTS(SELECT FROM role_assignments WHERE granted_by=$3)
		AND NOT EXISTS(SELECT FROM audit_events WHERE invitation_id=i.id AND operation='invitation.used')
		FROM invitations i JOIN email_challenges c ON c.invitation_id=i.id WHERE i.id=$1 AND c.flow_id=$2`,
		f.item.ID, f.flowID, f.creator).Scan(&intact)
	if err != nil || !intact {
		t.Fatalf("denied activation left partial effects: %v", err)
	}
}

func TestFirstAdministratorApprovesMemberAndActivationIsAtomic(t *testing.T) {
	f := prepareMemberActivation(t, "none")
	ctx := t.Context()
	if _, err := f.pool.Exec(ctx, `CREATE FUNCTION reject_affiliation() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'department audit unavailable'; END $$;
		CREATE CONSTRAINT TRIGGER reject_affiliation AFTER INSERT ON audit_events DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW WHEN (NEW.operation='department.assigned' AND NEW.department_slug='networks')
		EXECUTE FUNCTION reject_affiliation()`); err != nil {
		t.Fatal(err)
	}
	f.assertUnconsumed(t, f.activate(ctx, memberOperation), auth.ErrUnavailable)
	if _, err := f.pool.Exec(ctx, `DROP TRIGGER reject_affiliation ON audit_events`); err != nil {
		t.Fatal(err)
	}
	results := make(chan activationResult, 2)
	for _, op := range []string{memberOperation, "426843d8-1c62-4f3b-b30e-ed732faded70"} {
		go func() { results <- f.activate(ctx, op) }()
	}
	good, bad := <-results, <-results
	if good.err != nil {
		good, bad = bad, good
	}
	if good.err != nil || !errors.Is(bad.err, ErrInvalidCode) || bad.cookie != "" {
		t.Fatalf("concurrent activations: %v, %v", good.err, bad.err)
	}
	identity, err := f.sessions.Get(ctx, good.cookie)
	if err != nil || identity == nil || identity.UserID != good.userID || !identity.ProfileSetupRequired {
		t.Fatalf("wrong member session or missing setup requirement: %v", err)
	}
	var complete bool
	err = f.pool.QueryRow(ctx, `SELECT m.status='active' AND m.version=4 AND m.joined_at IS NOT NULL
		AND i.used_at IS NOT NULL AND NOT i.active_slot AND i.approval_assignment_id=$4 AND c.used_at IS NOT NULL
		AND NOT EXISTS(SELECT FROM role_assignments WHERE user_id=m.user_id)
		AND (SELECT count(*)=1 FROM sessions WHERE user_id=m.user_id)
		AND (SELECT array_agg(status ORDER BY id)=ARRAY['pending','active'] FROM membership_status_history WHERE user_id=m.user_id)
		AND (SELECT array_agg(department_slug ORDER BY department_slug)=i.department_slugs AND bool_and(ended_at IS NULL)
			FROM membership_departments WHERE user_id=m.user_id)
		AND (SELECT count(*)=4 AND count(*) FILTER(WHERE a.operation='department.assigned')=2
			FROM audit_events a JOIN audit_events used USING(correlation_id)
			WHERE used.operation='invitation.used' AND used.invitation_id=i.id AND used.actor_id=m.user_id
			AND a.target_user_id=m.user_id AND a.actor_id=$5 AND a.actor_source='web' AND a.reason=$6)
		FROM invitations i JOIN memberships m ON m.user_id=i.user_id JOIN email_challenges c ON c.invitation_id=i.id
		WHERE i.id=$1 AND m.user_id=$2 AND c.flow_id=$3`, f.item.ID, good.userID, f.flowID, f.grant, f.creator, approvalReason).Scan(&complete)
	if err != nil || !complete {
		t.Fatalf("incomplete membership history, grant, session or audit correlation: %v", err)
	}
}

func TestMemberProfileSetupTracksMembershipAcrossSessions(t *testing.T) {
	f := prepareMemberActivation(t, "none")
	ctx := t.Context()
	token, member, err := f.sessions.VerifyWithOperation(ctx, f.svc, f.flowID, f.code, memberOperation)
	if err != nil || !member.ProfileSetupRequired || member.DisplayName != f.item.DisplayName || member.LoginName != f.item.LoginName {
		t.Fatalf("activation did not return the member's public identity and setup requirement: %v", err)
	}
	check := func(token string, required bool) {
		t.Helper()
		for _, read := range []func(context.Context, string) (*auth.Identity, error){f.sessions.ReadBrowser, f.sessions.Get} {
			id, err := read(ctx, token)
			if err != nil || id == nil || id.UserID != member.UserID || id.ProfileSetupRequired != required || id.DisplayName != member.DisplayName {
				t.Fatalf("session did not reflect the current setup requirement %v: %v", required, err)
			}
		}
	}
	check(token, true)
	login := func(required bool) string {
		t.Helper()
		expireCooldown(t, f.integrationEnv)
		flow := request(t, f.svc, f.item.Email, "", "192.0.2.90")
		waitDelivered(t, f.pool, flow.FlowID)
		next, code := mailpitMessage(t, f.item.Email, f.messageID)
		f.messageID = next
		session, id, err := f.sessions.Verify(ctx, f.svc, flow.FlowID, code)
		if err != nil || id.UserID != member.UserID || id.ProfileSetupRequired != required {
			t.Fatalf("email login returned the wrong setup requirement, want %v: %v", required, err)
		}
		return session
	}
	second := login(true)
	accounts := account.New(f.pool)
	for _, transition := range []struct {
		status   string
		required bool
	}{{"suspended", false}, {"active", true}, {"left", false}, {"pending", false}, {"active", true}} {
		if err := accounts.SetMembershipStatus(ctx, member.UserID, transition.status); err != nil {
			t.Fatal(err)
		}
		check(token, transition.required)
		check(second, transition.required)
		if transition.status == "suspended" {
			check(login(false), false)
		}
	}
}

func (f memberActivation) grantBackup(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	var id string
	if err := f.pool.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name) VALUES('backup@example.invalid','backup','Backup') RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"pending", "active"} {
		if err := account.New(f.pool).SetMembershipStatus(ctx, id, status); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := az.New(f.pool).GrantBundle(ctx, az.Operation{Action: "grant-bundle", Bundle: "full_admin", UserID: id, Operator: "staff", Reason: "Backup operator"}); err != nil {
		t.Fatal(err)
	}
}

func TestMemberActivationRejectsUnavailableApproval(t *testing.T) {
	for _, cause := range []string{"department", "revoked", "expired", "regranted", "suspended while waiting"} {
		t.Run(cause, func(t *testing.T) {
			f := prepareMemberActivation(t, "none")
			ctx := t.Context()
			if cause == "regranted" || cause == "suspended while waiting" {
				f.grantBackup(t)
			}
			var err error
			switch cause {
			case "department":
				_, err = f.pool.Exec(ctx, `DELETE FROM departments WHERE slug='networks'`)
			case "expired":
				_, err = f.pool.Exec(ctx, `UPDATE invitations SET expires_at=clock_timestamp() WHERE id=$1`, f.item.ID)
			case "revoked":
				err = invitation.NewStore(f.pool).Revoke(ctx, f.item.ID)
			case "regranted":
				svc := az.New(f.pool)
				if _, err := svc.Operate(ctx, az.Operation{Action: "revoke", AssignmentID: f.grant, Operator: "staff", Reason: "Term ended"}); err != nil {
					t.Fatal(err)
				}
				_, err = svc.Operate(ctx, az.Operation{Action: "grant", UserID: f.creator, Role: az.MembershipAdmin, Operator: "staff", Reason: "New term"})
			case "suspended while waiting":
				lock, err := f.pool.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Rollback(context.Background())
				if _, err := lock.Exec(ctx, `SELECT id FROM roles WHERE id='access_admin' FOR UPDATE`); err != nil {
					t.Fatal(err)
				}
				if _, err := lock.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, f.creator); err != nil {
					t.Fatal(err)
				}
				result := make(chan activationResult, 1)
				go func() { result <- f.activate(ctx, memberOperation) }()
				waitForInvitationLock(t, lock, lock.Conn().PgConn().PID())
				if err := account.SetMembershipStatusInTx(ctx, lock, f.creator, "suspended"); err != nil {
					t.Fatal(err)
				}
				if err := lock.Commit(ctx); err != nil {
					t.Fatal(err)
				}
				f.assertUnconsumed(t, <-result, ErrInvalidCode)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			f.assertUnconsumed(t, f.activate(ctx, memberOperation), ErrInvalidCode)
		})
	}
}
