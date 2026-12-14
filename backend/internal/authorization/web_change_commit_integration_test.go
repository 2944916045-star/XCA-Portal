//go:build integration

package authorization_test

import (
	"crypto/rand"
	"slices"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
)

func TestWebChangeRechecksItsPermissionBeforeCommitting(t *testing.T) {
	for _, operation := range []string{"role.granted", "role.revoked"} {
		t.Run(operation, func(t *testing.T) {
			f := setup(t)
			actor, token := f.user(t, "manager", false)
			target, targetToken := f.user(t, "target", true)
			_, err := f.op("bootstrap", actor, "", "")
			check(t, err, nil)
			grant := operation == "role.granted"
			intent := az.Intent{Purpose: "rbac_grant", UserID: target, Role: az.MembershipAdmin, Scope: az.Global()}
			if !grant {
				initial, err := f.op("grant", target, "", az.MembershipAdmin)
				check(t, err, nil)
				intent = az.Intent{Purpose: "rbac_revoke", AssignmentID: initial.ID}
			}
			key := make([]byte, 32)
			_, err = rand.Read(key)
			check(t, err, nil)
			keys, err := passkey.NewPasskeys(f.db, config.Config{
				PublicOrigin: "http://localhost:4100", RateLimitHMACKey: key,
				Passkeys: config.PasskeyConfig{Enabled: true, RPID: "localhost", RPName: "XCA test", RecentOTP: 5 * time.Minute},
			})
			check(t, err, nil)
			binding, err := intent.Binding()
			check(t, err, nil)
			proof, err := keys.BoundOTPProof(f.ctx, token, intent.Purpose, binding)
			check(t, err, nil)
			apply := func() (az.Assignment, error) {
				return f.service.WebChange(f.ctx, token, intent, proof, "reviewed change", keys.ConsumeBoundStepUp)
			}

			// Remove just the permission being used after the business change creates its audit event.
			// 在业务变更产生审计事件后，仅移除本次操作所需的权限。
			_, err = f.db.Exec(f.ctx, `CREATE FUNCTION withdraw_permission() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN DELETE FROM role_permissions WHERE role_id='access_admin' AND permission_id = CASE NEW.operation
					WHEN 'role.granted' THEN 'rbac.assignment.grant' WHEN 'role.revoked' THEN 'rbac.assignment.revoke' END;
				RETURN NULL; END $$;
				CREATE TRIGGER withdraw_permission AFTER INSERT ON audit_events FOR EACH ROW
				WHEN (NEW.actor_source='web') EXECUTE FUNCTION withdraw_permission()`)
			check(t, err, nil)
			barrier := f.barrier(t, `LOCK TABLE audit_events IN SHARE MODE`)
			var rejected az.Assignment
			written := async(func() error {
				var err error
				rejected, err = apply()
				return err
			})
			f.waitForLockWaiters(t, 1)
			var unlocked bool
			check(t, f.db.QueryRow(f.ctx, `SELECT
				EXISTS (SELECT FROM roles WHERE id='access_admin' FOR NO KEY UPDATE SKIP LOCKED) OR
				EXISTS (SELECT FROM users WHERE id IN ($1,$2) FOR NO KEY UPDATE SKIP LOCKED) OR
				EXISTS (SELECT FROM sessions WHERE user_id=$1 FOR NO KEY UPDATE SKIP LOCKED)`, actor, target).Scan(&unlocked), nil)
			check(t, barrier.Commit(f.ctx), nil)
			check(t, <-written, az.ErrForbidden)
			if unlocked || rejected.ID != "" {
				t.Fatalf("unlocked directory, account or session: %v; uncommitted result: %+v", unlocked, rejected)
			}
			state, err := f.service.MyPermissions(f.ctx, targetToken)
			check(t, err, nil)
			if slices.Contains(state.Permissions, az.MembershipManage) == grant {
				t.Fatalf("denied operation changed target authorization: %+v", state)
			}
			var events int
			check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_events WHERE target_user_id=$1 AND actor_source='web'`, target).Scan(&events), nil)
			if events != 0 {
				t.Fatalf("denied operation committed %d audit events", events)
			}

			_, err = f.db.Exec(f.ctx, `DROP TRIGGER withdraw_permission ON audit_events`)
			check(t, err, nil)
			result, err := apply()
			check(t, err, nil)
			if result.Effective != grant || (result.RevokedAt == nil) != grant || result.UserID != target {
				t.Fatalf("retried proof returned the wrong assignment state: %+v", result)
			}
			check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FROM audit_events WHERE operation=$1 AND role_assignment_id=$2
				AND target_user_id=$3 AND actor_source='web' AND actor_id=$4 AND reason='reviewed change' AND domain='rbac'`,
				operation, result.ID, target, actor).Scan(&events), nil)
			if events != 1 {
				t.Fatalf("committed web change recorded %d matching audit events", events)
			}
		})
	}
}
