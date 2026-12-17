//go:build integration

package authorization_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func setupActivityAuthFixture(t *testing.T) (*pgxpool.Pool, *authorization.Service, *passkey.Passkeys) {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var otpKey, rlKey [32]byte
	_, _ = rand.Read(otpKey[:])
	_, _ = rand.Read(rlKey[:])
	pk, err := passkey.NewPasskeys(pool, config.Config{
		Environment:      "test",
		PublicOrigin:     "http://localhost:4112",
		OTPHMACKey:       otpKey[:],
		RateLimitHMACKey: rlKey[:],
		SessionTTL:       24 * time.Hour,
		Passkeys: config.PasskeyConfig{
			Enabled:               true,
			AuthenticationEnabled: true,
			RPID:                  "localhost",
			RPName:                "XCA Test",
			RecentOTP:             5 * time.Minute,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return pool, authorization.NewWithProof(pool, pk.ConsumeBoundStepUp), pk
}

func seedActivityActor(t *testing.T, pool *pgxpool.Pool, login string, role string) (string, string) {
	t.Helper()
	ctx := t.Context()
	var uid string
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, login_name, display_name) VALUES ($1,$2,$3) RETURNING id::text`,
		login+"@example.invalid", login, "Actor "+login).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO memberships (user_id, status, joined_at) VALUES ($1, 'active', now())`, uid); err != nil {
		t.Fatal(err)
	}
	if role != "" {
		if _, err := pool.Exec(ctx, `INSERT INTO role_assignments (user_id, role_id, scope, grant_source, grant_operator, grant_reason)
			VALUES ($1, $2, 'global', 'cli', 'ops', 'test')`, uid, role); err != nil {
			t.Fatal(err)
		}
	}
	var raw [32]byte
	_, _ = rand.Read(raw[:])
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	sum := sha256.Sum256([]byte(token))
	if _, err := pool.Exec(ctx, `INSERT INTO sessions (user_id, session_digest, expires_at, otp_verified_at)
		VALUES ($1, $2, now() + interval '1 hour', now())`, uid, sum[:]); err != nil {
		t.Fatal(err)
	}
	return uid, token
}

func TestActivityRestrictedHandleLifetimeScopeAndStickyFailure(t *testing.T) {
	pool, authz, _ := setupActivityAuthFixture(t)
	ctx := t.Context()
	_, adminTok := seedActivityActor(t, pool, "lease-admin", "activity_admin")
	targetID, _ := seedActivityActor(t, pool, "lease-target", "")

	now := time.Now().UTC().Truncate(time.Second)
	draft := domain.ActivityInput{
		Slug: "lease-act-1", Title: "Lease Activity 1", Categories: []string{domain.CategoryTechTalk},
		Format: domain.FormatOffline, Visibility: domain.VisibilityPublic, Eligibility: domain.EligibilityActiveMember,
		OnlineAccessPolicy: domain.OnlineAccessRegistered, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour),
	}
	draft2 := draft
	draft2.Slug = "lease-act-2"
	draft2.Title = "Lease Activity 2"

	var act1, act2 domain.ActivityDetail
	var leakedWrite authorization.ActivityAdminWriteTx
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		leakedWrite = tx
		var err error
		act1, err = tx.CreateActivity(draft)
		return err
	}); err != nil {
		t.Fatalf("create act1: %v", err)
	}
	// Escaped write handle MUST fail after callback returns.
	// 逃逸的活动写入句柄在回调结束后必须立即失效。
	if _, err := leakedWrite.CreateActivity(draft2); !errors.Is(err, authorization.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable from escaped write handle, got %v", err)
	}

	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		act2, err = tx.CreateActivity(draft2)
		return err
	}); err != nil {
		t.Fatalf("create act2: %v", err)
	}

	// Cross-activity access on a handle bound to act1 MUST be denied with ErrForbidden,
	// and swallowing the error inside the callback MUST still fail and roll back the transaction!
	// 绑定到活动一的句柄试图越权访问活动二必须返回 ErrForbidden，即使回调吞掉错误也必须回滚。
	err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act1.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		if _, err := tx.UpdateActivity(act2.ID, act2.Version, draft2); !errors.Is(err, authorization.ErrForbidden) {
			t.Fatalf("expected ErrForbidden on cross-activity update, got %v", err)
		}
		return nil // Deliberately swallow error to verify sticky failure rollback.
	})
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("expected sticky ErrForbidden rollback when callback swallows error, got %v", err)
	}

	err = authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act1.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.SaveCategory("workshop", domain.ActivityCategoryInput{NameZH: "实训", NameEN: "Lab"})
		return err
	})
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("activity-scoped handle changed a global category: %v", err)
	}

	// Undeclared target user mutation MUST be rejected with ErrForbidden.
	// 未在 TargetUsers 声明的目标账户变更必须被句柄拒绝。
	err = authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act1.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.AddOrganizer(act1.ID, targetID, "Undeclared target check", "unused-proof")
		return err
	})
	if !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for undeclared target user, got %v", err)
	}
}

func TestActivityBidirectionalRevocationRaces(t *testing.T) {
	pool, authz, _ := setupActivityAuthFixture(t)
	ctx := t.Context()
	adminID, adminTok := seedActivityActor(t, pool, "race-act-admin", "activity_admin")
	orgID, orgTok := seedActivityActor(t, pool, "race-act-org", "")

	now := time.Now().UTC().Truncate(time.Second)
	draft := domain.ActivityInput{
		Slug: "race-lock-act", Title: "Race Lock Act", Categories: []string{domain.CategoryWorkshop},
		Format: domain.FormatOffline, Visibility: domain.VisibilityPublic, Eligibility: domain.EligibilityActiveMember,
		OnlineAccessPolicy: domain.OnlineAccessRegistered, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour),
	}
	var act domain.ActivityDetail
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		act, err = tx.CreateActivity(draft)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO activity_organizers (activity_id, user_id, assigned_by) VALUES ($1, $2, $3)`, act.ID, orgID, adminID); err != nil {
		t.Fatal(err)
	}

	// Direction A: Organizer revocation holds users lock and commits BEFORE organizer write acquires lock -> write MUST fail with ErrForbidden.
	// 方向 A：撤销负责人事务先获取锁并提交，并发的负责人写入必须被拒绝（ErrForbidden）。
	revTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := revTx.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, orgID); err != nil {
		_ = revTx.Rollback(ctx)
		t.Fatal(err)
	}
	if _, err := revTx.Exec(ctx, `UPDATE activity_organizers SET revoked_at = clock_timestamp(), revoked_by = $3, revoke_source = 'web', revoke_reason = 'Concurrent revoke'
		WHERE activity_id = $1 AND user_id = $2 AND revoked_at IS NULL`, act.ID, orgID, adminID); err != nil {
		_ = revTx.Rollback(ctx)
		t.Fatal(err)
	}

	writeErrCh := make(chan error, 1)
	go func() {
		writeErrCh <- authz.RunActivityWrite(ctx, orgTok, authorization.ActivityWriteSpec{
			Permission: authorization.ActivityPublish, AllowOrganizer: true, ActivityID: act.ID,
		}, func(tx authorization.ActivityAdminWriteTx) error {
			_, err := tx.PublishActivity(act.ID, act.Version)
			return err
		})
	}()
	// Wait until the concurrent write is blocked waiting on orgID's users row lock, then commit revocation.
	// 等待并发写入阻塞在账户锁上，随后提交撤销事务验证提交前复核生效。
	waitForLockWaiter(t, pool)
	if err := revTx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if wErr := <-writeErrCh; !errors.Is(wErr, authorization.ErrForbidden) {
		t.Fatalf("Direction A: expected ErrForbidden after concurrent organizer revocation committed first, got %v", wErr)
	}

	// Direction B: Admin write acquires locks first, concurrent session revocation waits until write commits cleanly, then subsequent write fails with ErrUnauthenticated.
	// 方向 B：管理员写入先获取锁时可正常完成，并发会话撤销等待锁释放后提交，后续写入立遭拒绝。
	entered := make(chan struct{})
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var firstWriteErr, revokeErr error
	go func() {
		defer wg.Done()
		firstWriteErr = authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
			Permission: authorization.ActivityPublish, ActivityID: act.ID,
		}, func(tx authorization.ActivityAdminWriteTx) error {
			close(entered)
			<-release
			var err error
			act, err = tx.PublishActivity(act.ID, act.Version)
			return err
		})
	}()
	go func() {
		defer wg.Done()
		<-entered
		_, revokeErr = pool.Exec(ctx, `UPDATE sessions SET revoked_at = clock_timestamp() WHERE user_id = $1 AND revoked_at IS NULL`, adminID)
	}()
	<-entered
	waitForLockWaiter(t, pool)
	close(release)
	wg.Wait()
	if firstWriteErr != nil || revokeErr != nil {
		t.Fatalf("Direction B failed: write=%v revoke=%v", firstWriteErr, revokeErr)
	}
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		return nil
	}); !errors.Is(err, authorization.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated after session revoked, got %v", err)
	}
}

func waitForLockWaiter(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		if err == nil && waiting > 0 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for concurrent transaction to hit PostgreSQL lock barrier")
}

func issueOTPProof(t *testing.T, pk *passkey.Passkeys, token, purpose, binding string) string {
	t.Helper()
	stepUpID, err := pk.BoundOTPProof(t.Context(), token, purpose, binding)
	if err != nil {
		t.Fatalf("issue otp proof (%s): %v", purpose, err)
	}
	return stepUpID
}

func TestActivityHighRiskHandlesRequireBoundStepUp(t *testing.T) {
	pool, authz, pk := setupActivityAuthFixture(t)
	ctx := t.Context()
	_, adminTok := seedActivityActor(t, pool, "stepup-admin", "activity_admin")
	_, adminTok2 := seedActivityActor(t, pool, "stepup-admin-2", "activity_admin")
	_, adminTok3 := seedActivityActor(t, pool, "stepup-admin-3", "activity_admin")
	_, adminTok4 := seedActivityActor(t, pool, "stepup-admin-4", "activity_admin")
	orgID, orgTok := seedActivityActor(t, pool, "stepup-org", "")
	memID, _ := seedActivityActor(t, pool, "stepup-mem", "")

	now := time.Now().UTC().Truncate(time.Second)
	draft := domain.ActivityInput{
		Slug: "stepup-handle-act", Title: "StepUp Handle Activity", Categories: []string{domain.CategoryTechTalk},
		Format: domain.FormatOffline, Visibility: domain.VisibilityPublic, Eligibility: domain.EligibilityActiveMember,
		OnlineAccessPolicy: domain.OnlineAccessRegistered, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour),
	}
	var act domain.ActivityDetail
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		act, err = tx.CreateActivity(draft)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// CompleteActivity MUST reject draft activities; PublishActivity transitions draft -> published and rejects already-published.
	// CompleteActivity 必须拒绝草稿活动；PublishActivity 仅允许草稿到已发布，重复发布返回 ErrConflict。
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.CompleteActivity(act.ID, act.Version)
		return err
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("CompleteActivity on draft: expected ErrConflict, got %v", err)
	}
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		act, err = tx.PublishActivity(act.ID, act.Version)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.PublishActivity(act.ID, act.Version)
		return err
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("PublishActivity on published: expected ErrConflict, got %v", err)
	}
	cpID := act.Checkpoints[0].ID

	// 1. AddOrganizer: missing proof, wrong purpose, tampered reason/target, same-tx double-use, then valid commit.
	// 1. 添加负责人：缺证明、用途错、原因或目标篡改、同事务复用均须被句柄拒绝，合法绑定证明原子提交。
	addReason := "Assign organizer"
	addBind, err := domain.BindOrganizer("add", act.ID, orgID, addReason)
	if err != nil {
		t.Fatal(err)
	}
	wrongPurposeBind, _ := domain.BindArchive(act.ID, act.Version, addReason)
	wrongPurposeProof := issueOTPProof(t, pk, adminTok, "activity_archive", wrongPurposeBind)
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.AddOrganizer(act.ID, orgID, addReason, "")
		return err
	}); !errors.Is(err, authorization.ErrStepUp) {
		t.Fatalf("AddOrganizer (missing): expected ErrStepUp, got %v", err)
	}
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.AddOrganizer(act.ID, orgID, addReason, wrongPurposeProof)
		return err
	}); !errors.Is(err, passkey.ErrPasskeyInvalidStepUp) {
		t.Fatalf("AddOrganizer (wrong_purpose): expected passkey.ErrPasskeyInvalidStepUp, got %v", err)
	}
	// Parameter tampering (reason changed after proof bound).
	// 参数篡改：证明绑定后修改原因必须拒绝。
	tamperProof := issueOTPProof(t, pk, adminTok, "activity_organizer", addBind)
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.AddOrganizer(act.ID, orgID, "Tampered reason", tamperProof)
		return err
	}); !errors.Is(err, passkey.ErrPasskeyInvalidStepUp) {
		t.Fatalf("AddOrganizer tampered reason: expected passkey.ErrPasskeyInvalidStepUp, got %v", err)
	}
	// Single-use & rollback: reusing the same proof for a second high-risk call in the same transaction MUST fail and roll back the first call too!
	// 单次消费与原子回滚：在同一事务内复用同一证明执行第二次高风险操作必须失败并整体回滚。
	singleUseProof := issueOTPProof(t, pk, adminTok, "activity_organizer", addBind)
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID, memID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		if _, err := tx.AddOrganizer(act.ID, orgID, addReason, singleUseProof); err != nil {
			t.Fatalf("first AddOrganizer inside tx unexpectedly failed: %v", err)
		}
		return tx.RevokeOrganizer(act.ID, orgID, addReason, singleUseProof)
	}); !errors.Is(err, passkey.ErrPasskeyInvalidStepUp) {
		t.Fatalf("same-tx proof reuse: expected passkey.ErrPasskeyInvalidStepUp, got %v", err)
	}
	var orgCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM activity_organizers WHERE activity_id = $1 AND revoked_at IS NULL`, act.ID).Scan(&orgCount); err != nil || orgCount != 0 {
		t.Fatalf("expected rolled back AddOrganizer, got count=%d err=%v", orgCount, err)
	}

	// Valid AddOrganizer succeeds, and replaying the consumed proof fails.
	// 合法绑定证明提交成功，重放已消费证明立即失败。
	validAddProof := issueOTPProof(t, pk, adminTok, "activity_organizer", addBind)
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.AddOrganizer(act.ID, orgID, addReason, validAddProof)
		return err
	}); err != nil {
		t.Fatalf("valid AddOrganizer: %v", err)
	}
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.AddOrganizer(act.ID, orgID, addReason, validAddProof)
		return err
	}); !errors.Is(err, passkey.ErrPasskeyInvalidStepUp) {
		t.Fatalf("replayed AddOrganizer proof: expected passkey.ErrPasskeyInvalidStepUp, got %v", err)
	}

	// 2. Global-only guard inside handle: organizer with AllowOrganizer cannot call AddOrganizer, RevokeOrganizer, or ArchiveActivity even with a valid proof.
	// 2. 句柄内全局权限边界：活动负责人即使持有绑定证明也不得直接调用仅限全局管理员的归档与负责人管理句柄。
	orgAddBind, _ := domain.BindOrganizer("add", act.ID, memID, "Organizer escalate")
	orgAddProof := issueOTPProof(t, pk, orgTok, "activity_organizer", orgAddBind)
	if err := authz.RunActivityWrite(ctx, orgTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, AllowOrganizer: true, ActivityID: act.ID, TargetUsers: []string{memID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.AddOrganizer(act.ID, memID, "Organizer escalate", orgAddProof)
		return err
	}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("organizer global-only AddOrganizer: expected ErrForbidden, got %v", err)
	}
	orgArchBind, _ := domain.BindArchive(act.ID, act.Version, "Organizer archive")
	orgArchProof := issueOTPProof(t, pk, orgTok, "activity_archive", orgArchBind)
	if err := authz.RunActivityWrite(ctx, orgTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, AllowOrganizer: true, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.ArchiveActivity(act.ID, act.Version, "Organizer archive", orgArchProof)
		return err
	}); !errors.Is(err, authorization.ErrForbidden) {
		t.Fatalf("organizer global-only ArchiveActivity: expected ErrForbidden, got %v", err)
	}

	// 3. ManualCheckIn & RevokeAttendance require bound proofs at the handle boundary, including explicit isLate binding.
	// 3. 人工补签与撤销签到在句柄边界强制核验目标绑定证明，并校验人工补签的显式 isLate 绑定与防篡改。
	manualReason := "Verified on site"
	lateFalse := false
	lateTrue := true
	if _, err := domain.BindAttendanceOverride("manual", act.ID, cpID, memID, nil, manualReason); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("BindAttendanceOverride manual with nil isLate: expected ErrInvalid, got %v", err)
	}
	manualBindFalse, err := domain.BindAttendanceOverride("manual", act.ID, cpID, memID, &lateFalse, manualReason)
	if err != nil {
		t.Fatal(err)
	}
	manualBindTrue, err := domain.BindAttendanceOverride("manual", act.ID, cpID, memID, &lateTrue, manualReason)
	if err != nil {
		t.Fatal(err)
	}
	if manualBindFalse == manualBindTrue {
		t.Fatal("expected distinct step-up binding digests for isLate=false vs isLate=true")
	}
	if err := authz.RunActivityWrite(ctx, adminTok2, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityAttendanceManage, ActivityID: act.ID, TargetUsers: []string{memID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.ManualCheckIn(act.ID, cpID, memID, false, manualReason, "")
		return err
	}); !errors.Is(err, authorization.ErrStepUp) {
		t.Fatalf("ManualCheckIn missing proof: expected ErrStepUp, got %v", err)
	}
	// Proof bound to isLate=false MUST fail if caller submits isLate=true, and proof bound to isLate=true MUST fail for isLate=false.
	// 绑定 isLate=false 的证明在提交 isLate=true 时必须拒绝，反之亦然。
	manualProofFalse := issueOTPProof(t, pk, adminTok2, "activity_attendance_override", manualBindFalse)
	if err := authz.RunActivityWrite(ctx, adminTok2, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityAttendanceManage, ActivityID: act.ID, TargetUsers: []string{memID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.ManualCheckIn(act.ID, cpID, memID, true, manualReason, manualProofFalse)
		return err
	}); !errors.Is(err, passkey.ErrPasskeyInvalidStepUp) {
		t.Fatalf("ManualCheckIn tampered isLate false->true: expected passkey.ErrPasskeyInvalidStepUp, got %v", err)
	}
	manualProofTrue := issueOTPProof(t, pk, adminTok4, "activity_attendance_override", manualBindTrue)
	if err := authz.RunActivityWrite(ctx, adminTok4, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityAttendanceManage, ActivityID: act.ID, TargetUsers: []string{memID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.ManualCheckIn(act.ID, cpID, memID, false, manualReason, manualProofTrue)
		return err
	}); !errors.Is(err, passkey.ErrPasskeyInvalidStepUp) {
		t.Fatalf("ManualCheckIn tampered isLate true->false: expected passkey.ErrPasskeyInvalidStepUp, got %v", err)
	}
	var rec domain.AttendanceRecord
	if err := authz.RunActivityWrite(ctx, adminTok4, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityAttendanceManage, ActivityID: act.ID, TargetUsers: []string{memID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		rec, err = tx.ManualCheckIn(act.ID, cpID, memID, true, manualReason, manualProofTrue)
		return err
	}); err != nil || !rec.IsLate {
		t.Fatalf("valid ManualCheckIn (isLate=true): rec=%+v err=%v", rec, err)
	}

	revokeAttReason := "Recorded wrong person"
	if _, err := domain.BindAttendanceOverride("revoke", act.ID, "", rec.ID, &lateFalse, revokeAttReason); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("BindAttendanceOverride revoke with non-nil isLate: expected ErrInvalid, got %v", err)
	}
	if err := authz.RunActivityWrite(ctx, adminTok2, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityAttendanceManage, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.RevokeAttendance(act.ID, rec.ID, revokeAttReason, "")
		return err
	}); !errors.Is(err, authorization.ErrStepUp) {
		t.Fatalf("RevokeAttendance missing proof: expected ErrStepUp, got %v", err)
	}
	revokeAttBind, err := domain.BindAttendanceOverride("revoke", act.ID, "", rec.ID, nil, revokeAttReason)
	if err != nil {
		t.Fatal(err)
	}
	revokeAttProof := issueOTPProof(t, pk, adminTok2, "activity_attendance_override", revokeAttBind)
	if err := authz.RunActivityWrite(ctx, adminTok2, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityAttendanceManage, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.RevokeAttendance(act.ID, rec.ID, revokeAttReason, revokeAttProof)
		return err
	}); err != nil {
		t.Fatalf("valid RevokeAttendance: %v", err)
	}

	// 4. RevokeOrganizer requires bound proof.
	// 4. 撤销负责人强制核验绑定证明。
	revOrgReason := "Handover finished"
	if err := authz.RunActivityWrite(ctx, adminTok2, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		return tx.RevokeOrganizer(act.ID, orgID, revOrgReason, "")
	}); !errors.Is(err, authorization.ErrStepUp) {
		t.Fatalf("RevokeOrganizer missing proof: expected ErrStepUp, got %v", err)
	}
	revOrgBind, _ := domain.BindOrganizer("revoke", act.ID, orgID, revOrgReason)
	revOrgProof := issueOTPProof(t, pk, adminTok2, "activity_organizer", revOrgBind)
	if err := authz.RunActivityWrite(ctx, adminTok2, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID, TargetUsers: []string{orgID},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		return tx.RevokeOrganizer(act.ID, orgID, revOrgReason, revOrgProof)
	}); err != nil {
		t.Fatalf("valid RevokeOrganizer: %v", err)
	}

	// 5. CancelActivity & ArchiveActivity bind exact expectedVersion and reason.
	// 5. 取消与归档活动严格绑定版本号与原因，篡改版本号或缺失证明均拒绝。
	cancelReason := "Venue closed"
	wrongVerCancelBind, _ := domain.BindCancel(act.ID, act.Version+1, cancelReason)
	wrongVerCancelProof := issueOTPProof(t, pk, adminTok3, "activity_cancel", wrongVerCancelBind)
	if err := authz.RunActivityWrite(ctx, adminTok3, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.CancelActivity(act.ID, act.Version, cancelReason, wrongVerCancelProof)
		return err
	}); !errors.Is(err, passkey.ErrPasskeyInvalidStepUp) {
		t.Fatalf("CancelActivity wrong version binding: expected passkey.ErrPasskeyInvalidStepUp, got %v", err)
	}
	cancelBind, _ := domain.BindCancel(act.ID, act.Version, cancelReason)
	cancelProof := issueOTPProof(t, pk, adminTok3, "activity_cancel", cancelBind)
	if err := authz.RunActivityWrite(ctx, adminTok3, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		act, err = tx.CancelActivity(act.ID, act.Version, cancelReason, cancelProof)
		return err
	}); err != nil {
		t.Fatalf("valid CancelActivity: %v", err)
	}

	archiveReason := "Season closed"
	if err := authz.RunActivityWrite(ctx, adminTok3, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.ArchiveActivity(act.ID, act.Version, archiveReason, "")
		return err
	}); !errors.Is(err, authorization.ErrStepUp) {
		t.Fatalf("ArchiveActivity missing proof: expected ErrStepUp, got %v", err)
	}
	archiveBind, _ := domain.BindArchive(act.ID, act.Version, archiveReason)
	archiveProof := issueOTPProof(t, pk, adminTok3, "activity_archive", archiveBind)
	if err := authz.RunActivityWrite(ctx, adminTok3, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		act, err = tx.ArchiveActivity(act.ID, act.Version, archiveReason, archiveProof)
		return err
	}); err != nil {
		t.Fatalf("valid ArchiveActivity: %v", err)
	}

	// CompleteActivity and PublishActivity MUST reject archived activities too.
	// CompleteActivity 与 PublishActivity 对已归档活动同样返回 ErrConflict。
	if err := authz.RunActivityWrite(ctx, adminTok3, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: act.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.CompleteActivity(act.ID, act.Version)
		return err
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("CompleteActivity on archived: expected ErrConflict, got %v", err)
	}

	// Verify CompleteActivity closes live Pulse sessions cleanly on a published activity.
	// 验证 CompleteActivity 将已发布活动流转为已完成并同步关闭活跃签到会话。
	completeDraft := draft
	completeDraft.Slug = "stepup-complete-act"
	completeDraft.Title = "StepUp Complete Activity"
	var compAct domain.ActivityDetail
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		compAct, err = tx.CreateActivity(completeDraft)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: compAct.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		compAct, err = tx.PublishActivity(compAct.ID, compAct.Version)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var pulseKey [32]byte
	_, _ = rand.Read(pulseKey[:])
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityAttendanceManage, ActivityID: compAct.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		_, err := tx.OpenPulseSession(pulseKey[:], "http://localhost:4112", compAct.ID, compAct.Checkpoints[0].ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := authz.RunActivityWrite(ctx, adminTok, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityPublish, ActivityID: compAct.ID,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		compAct, err = tx.CompleteActivity(compAct.ID, compAct.Version)
		return err
	}); err != nil || compAct.Status != domain.StatusCompleted {
		t.Fatalf("valid CompleteActivity: status=%q err=%v", compAct.Status, err)
	}
	var liveSessions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM activity_checkin_sessions WHERE activity_id = $1 AND status IN ('open', 'paused')`, compAct.ID).Scan(&liveSessions); err != nil || liveSessions != 0 {
		t.Fatalf("expected CompleteActivity to close live pulse sessions, got %d (%v)", liveSessions, err)
	}

	// Verify audit rows captured exact attributed reasons for cancel & archive.
	// 校验审计事件记录了精确的取消与归档原因。
	var attributed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM activity_audit_events WHERE activity_id = $1 AND reason IN ($2, $3)`,
		act.ID, cancelReason, archiveReason).Scan(&attributed); err != nil || attributed != 2 {
		t.Fatalf("expected 2 attributed cancel/archive audit events, got %d (%v)", attributed, err)
	}
}
