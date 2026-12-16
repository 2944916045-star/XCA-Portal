//go:build integration

package emailcode

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
)

// Observe the live lock graph through the blocker even when all other connections are waiting.
// 即使连接池中其他连接都在等待，也能通过持锁事务观察实时锁等待关系。
func waitForInvitationLock(t *testing.T, observer pgx.Tx, blocker uint32) uint32 {
	t.Helper()
	var waiter uint32
	poll(t, func() bool {
		err := observer.QueryRow(t.Context(), `SELECT pid FROM pg_locks
			WHERE NOT granted AND $1::int = ANY(pg_blocking_pids(pid)) LIMIT 1`, blocker).Scan(&waiter)
		if errors.Is(err, pgx.ErrNoRows) {
			return false
		}
		if err != nil {
			t.Fatal(err)
		}
		return true
	})
	return waiter
}

type activationFixture struct {
	*integrationEnv
	sessions *session.Sessions
	item     invitation.Invitation
	flowID   string
	code     string
}

func prepareActivation(t *testing.T) activationFixture {
	t.Helper()
	env := setupIntegration(t)
	email := testEmail(t)
	item, token := createInvitation(t, env, email, "activation-user")
	flow := request(t, env.svc, email, token, "192.0.2.88")
	_, code := mailpitMessage(t, email, "")
	waitDelivered(t, env.pool, flow.FlowID)
	return activationFixture{env, session.NewSessions(env.pool, time.Hour), item, flow.FlowID, code}
}

type activationResult struct {
	cookie string
	userID string
	err    error
}

func (f activationFixture) verify(ctx context.Context) activationResult {
	cookie, identity, err := f.sessions.VerifyWithOperation(ctx, f.svc, f.flowID, f.code, "ba19471e-dbdc-45ce-87d6-4d9013f64248")
	return activationResult{cookie, identity.UserID, err}
}

func (f activationFixture) assertRejected(t *testing.T, result activationResult, want error, status string) {
	t.Helper()
	if !errors.Is(result.err, want) || result.cookie != "" || result.userID != "" {
		t.Fatalf("rejected activation must return only %v, got error %v", want, result.err)
	}
	ctx := t.Context()
	item, err := invitation.NewStore(f.pool).Get(ctx, f.item.ID)
	if err != nil || item.Status != status || item.UserID != nil || item.UsedAt != nil {
		t.Fatalf("rejected activation changed invitation state: %s, %v", item.Status, err)
	}
	var intact bool
	err = f.pool.QueryRow(ctx, `SELECT used_at IS NULL AND attempts = 0 AND delivered_at IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM users) AND NOT EXISTS (SELECT 1 FROM sessions)
		AND NOT EXISTS (SELECT 1 FROM auth_operations)
		AND NOT EXISTS (SELECT 1 FROM audit_events WHERE operation = 'invitation.used')
		FROM email_challenges WHERE flow_id = $1 AND invitation_id = $2`, f.flowID, item.ID).Scan(&intact)
	if err != nil || !intact {
		t.Fatalf("failed activation left an account, session, operation, used event or consumed OTP: %v", err)
	}
}

func (f activationFixture) assertActivated(t *testing.T, result activationResult) {
	t.Helper()
	ctx := t.Context()
	if result.err != nil || result.userID == "" || result.cookie == "" {
		t.Fatalf("activation failed: %v", result.err)
	}
	identity, err := f.sessions.Get(ctx, result.cookie)
	if err != nil || identity == nil || identity.UserID != result.userID || identity.ProfileSetupRequired {
		t.Fatalf("activation did not establish an ordinary portal session: %v", err)
	}
	var complete bool
	err = f.pool.QueryRow(ctx, `SELECT count(*) = 1 AND NOT EXISTS (SELECT 1 FROM memberships)
		AND NOT EXISTS (SELECT FROM users WHERE profile_setup_pending)
		AND NOT EXISTS (SELECT 1 FROM membership_departments) AND NOT EXISTS (SELECT 1 FROM role_assignments)
		AND NOT EXISTS (SELECT 1 FROM audit_events WHERE operation = 'invitation.revoked')
		FROM audit_events a JOIN invitations i ON i.id = a.invitation_id
		JOIN email_challenges c ON c.invitation_id = i.id
		WHERE a.operation = 'invitation.used' AND a.domain = 'membership' AND a.actor_source = 'web'
		AND a.actor_id = i.user_id AND a.target_user_id = i.user_id AND a.reason IS NULL AND a.operator IS NULL
		AND a.before_state = 'active' AND a.after_state = 'used' AND i.id = $1 AND i.user_id = $2
		AND i.used_at IS NOT NULL AND i.revoked_at IS NULL AND NOT i.active_slot
		AND c.flow_id = $3 AND c.used_at IS NOT NULL`, f.item.ID, result.userID, f.flowID).Scan(&complete)
	if err != nil || !complete {
		t.Fatalf("activation lacks its use event or changed unrelated access: %v", err)
	}
}

func TestActivationCommitsBeforeConcurrentRevocation(t *testing.T) {
	f := prepareActivation(t)
	ctx := t.Context()
	blocker, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback(context.Background())
	// Stop activation at session insertion, after it has consumed but not yet committed the invitation.
	// 在写入会话时挡住激活事务，此时邀请已经消费但尚未提交。
	if _, err := blocker.Exec(ctx, `LOCK TABLE sessions IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	activated := make(chan activationResult, 1)
	go func() { activated <- f.verify(ctx) }()
	activation := waitForInvitationLock(t, blocker, blocker.Conn().PgConn().PID())
	revoked := make(chan error, 1)
	go func() { revoked <- invitation.NewStore(f.pool).Revoke(ctx, f.item.ID) }()
	waitForInvitationLock(t, blocker, activation)
	if err := blocker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-revoked; !errors.Is(err, invitation.ErrNotRevocable) {
		t.Fatalf("a concurrent revoke did not respect committed activation: %v", err)
	}
	f.assertActivated(t, <-activated)
}

func TestActivationRechecksInvitationAfterLock(t *testing.T) {
	for _, status := range []string{"revoked", "expired"} {
		t.Run(status, func(t *testing.T) {
			f := prepareActivation(t)
			ctx := t.Context()
			blocker, err := f.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer blocker.Rollback(context.Background())
			if status == "revoked" {
				err = invitation.RevokeInTx(ctx, blocker, f.item.ID, nil)
			} else {
				_, err = blocker.Exec(ctx, `SELECT id FROM invitations WHERE id = $1 FOR UPDATE`, f.item.ID)
			}
			if err != nil {
				t.Fatal(err)
			}
			activated := make(chan activationResult, 1)
			go func() { activated <- f.verify(ctx) }()
			waitForInvitationLock(t, blocker, blocker.Conn().PgConn().PID())
			if status == "expired" {
				if _, err := blocker.Exec(ctx, `UPDATE invitations SET expires_at = clock_timestamp() WHERE id = $1`, f.item.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := blocker.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			f.assertRejected(t, <-activated, ErrInvalidCode, status)
		})
	}
}

func TestInvitationUseAuditFailureRollsBackSessionAndOTP(t *testing.T) {
	f := prepareActivation(t)
	ctx := t.Context()
	// Fail at commit so the session and its operation fence have already been inserted.
	// 在提交时让审计失败，确保此时已写入会话及其操作屏障。
	if _, err := f.pool.Exec(ctx, `CREATE FUNCTION reject_use() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'audit unavailable'; END $$;
		CREATE CONSTRAINT TRIGGER reject_use AFTER INSERT ON audit_events DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW WHEN (NEW.operation = 'invitation.used') EXECUTE FUNCTION reject_use()`); err != nil {
		t.Fatal(err)
	}
	f.assertRejected(t, f.verify(ctx), auth.ErrUnavailable, "active")
	if _, err := f.pool.Exec(ctx, `DROP TRIGGER reject_use ON audit_events`); err != nil {
		t.Fatal(err)
	}
	f.assertActivated(t, f.verify(ctx))
}
