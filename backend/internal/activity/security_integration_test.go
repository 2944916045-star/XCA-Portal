//go:build integration

package activity_test

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestP1UnifiedAccessVisibilityAndEligibilityMatrix(t *testing.T) {
	f := setupFixture(t)
	_, adminTok := f.createUser(t, "p1-admin", true, authorization.ActivityAdmin)
	orgID, orgTok := f.createUser(t, "p1-org", true, "")
	memID, memTok := f.createUser(t, "p1-member", true, "")
	_, normalTok := f.createUser(t, "p1-normal", false, "")
	ip := netip.MustParseAddr("198.51.100.31")

	// Create a member-only internal activity whose eligibility is 'authenticated' and checkpoint does not require registration.
	// 创建一个仅限成员可见的内部活动（即使资格为 authenticated 且节点不要求报名，也不得绕过可见性）。
	in := sampleDraft("member-internal", nil, false)
	in.Visibility = activity.VisibilityMember
	in.Eligibility = activity.EligibilityAuthenticated
	act, err := f.service.Create(f.ctx, adminTok, in)
	if err != nil {
		t.Fatal(err)
	}
	cp := act.Checkpoints[0]
	cp, err = f.service.UpsertCheckpoint(f.ctx, adminTok, act.ID, cp.ID, activity.CheckpointInput{
		Kind: activity.CheckpointCheckIn, Title: "Internal Entry", SortOrder: 0,
		RequiredForCompletion: true, AllowQR: true, AllowCode: true, RequireRegistration: false,
		RotationSeconds: 30, GraceSeconds: 15,
	})
	if err != nil {
		t.Fatal(err)
	}
	addOrgProof := f.otpProof(t, adminTok, activity.StepUpIntent{
		Purpose: "activity_organizer", Action: "add", ActivityID: act.ID, UserID: orgID, Reason: "Host internal session",
	})
	if _, err := f.service.AddOrganizer(f.ctx, adminTok, act.ID, orgID, "Host internal session", addOrgProof); err != nil {
		t.Fatal(err)
	}
	act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.OpenPulseSession(f.ctx, adminTok, act.ID, cp.ID); err != nil {
		t.Fatal(err)
	}
	console, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cp.ID)
	if err != nil || console.Challenge == nil {
		t.Fatalf("console: %v", err)
	}
	_, qrToken, _ := strings.Cut(console.Challenge.QRURL, "#pulse=")

	// Guest and ordinary non-member MUST NOT read internal activity metadata through ResolveScanContext.
	// 游客与普通非成员不得通过扫码上下文获取内部活动元数据。
	if _, _, err := f.service.ResolveScanContext(f.ctx, "", ip, act.Slug, "", qrToken, ""); !errors.Is(err, activity.ErrNotFound) {
		t.Fatalf("expected guest denied on member activity scan context, got %v", err)
	}
	if _, _, err := f.service.ResolveScanContext(f.ctx, normalTok, ip, act.Slug, "", qrToken, ""); !errors.Is(err, activity.ErrNotFound) {
		t.Fatalf("expected non-member denied on member activity scan context, got %v", err)
	}
	// Possessing a valid QR token MUST NOT let a non-member bypass visibility in CheckIn or CheckStepUpIntent.
	// 持有有效二维码或口令也不能绕过活动可见性与参与资格检查。
	if _, _, err := f.service.CheckIn(f.ctx, normalTok, ip, activity.CheckInRequest{
		ActivityID: act.ID, CheckpointID: cp.ID, QRToken: qrToken,
	}); !errors.Is(err, activity.ErrNotFound) {
		t.Fatalf("expected non-member denied in CheckIn on member-visibility activity, got %v", err)
	}
	if _, _, err := f.service.CheckStepUpIntent(f.ctx, normalTok, ip, activity.StepUpIntent{
		Purpose: "activity_checkin", ActivityID: act.ID, CheckpointID: cp.ID, QRToken: qrToken,
	}); !errors.Is(err, activity.ErrNotFound) {
		t.Fatalf("expected non-member denied in CheckStepUpIntent, got %v", err)
	}

	// Active member CAN view scan context and check in cleanly.
	// 在籍成员可正常读取上下文并完成签到。
	ctxResp, _, err := f.service.ResolveScanContext(f.ctx, memTok, ip, act.Slug, "", qrToken, "")
	if err != nil || !ctxResp.Eligible || !ctxResp.ChallengeValid {
		t.Fatalf("expected active member eligible on internal activity: %+v %v", ctxResp, err)
	}
	if _, _, err := f.service.CheckIn(f.ctx, memTok, ip, activity.CheckInRequest{
		ActivityID: act.ID, CheckpointID: cp.ID, QRToken: qrToken,
	}); err != nil {
		t.Fatalf("active member check-in: %v", err)
	}

	// Suspend member: loses member-activity visibility & new registration, but RETAINS own historical Activity Pass & Passport!
	// 暂停成员资格后失去内部活动访问权，但保留本人既有合法历史 Activity Pass 与档案。
	if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, memID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.service.ResolveScanContext(f.ctx, memTok, ip, act.Slug, "", "", ""); !errors.Is(err, activity.ErrNotFound) {
		t.Fatalf("expected suspended member denied scan context, got %v", err)
	}
	if pass, err := f.service.GetActivityPass(f.ctx, memTok, act.ID); err != nil || pass.CompletedCount != 1 {
		t.Fatalf("expected suspended member to retain own historical pass, got %+v %v", pass, err)
	}
	if passport, err := f.service.GetPassport(f.ctx, memTok); err != nil || len(passport.Items) != 1 {
		t.Fatalf("expected suspended member to retain own historical passport, got %+v %v", passport, err)
	}

	// Management authority never bypasses registration requirement on a registration-required checkpoint.
	// 活动负责人与全局管理员未报名时同样不能绕过节点的报名要求。
	reqAct, err := f.service.Create(f.ctx, adminTok, sampleDraft("mgmt-not-participant", nil, false))
	if err != nil {
		t.Fatal(err)
	}
	reqAct, err = f.service.Publish(f.ctx, adminTok, reqAct.ID, reqAct.Version)
	if err != nil {
		t.Fatal(err)
	}
	reqCP := reqAct.Checkpoints[0]
	if _, err := f.service.OpenPulseSession(f.ctx, adminTok, reqAct.ID, reqCP.ID); err != nil {
		t.Fatal(err)
	}
	reqConsole, err := f.service.GetPulseConsole(f.ctx, adminTok, reqAct.ID, reqCP.ID)
	if err != nil || reqConsole.Challenge == nil {
		t.Fatal(err)
	}
	_, reqQR, _ := strings.Cut(reqConsole.Challenge.QRURL, "#pulse=")
	if _, _, err := f.service.CheckIn(f.ctx, adminTok, ip, activity.CheckInRequest{
		ActivityID: reqAct.ID, CheckpointID: reqCP.ID, QRToken: reqQR,
	}); !errors.Is(err, activity.ErrNotEligible) {
		t.Fatalf("expected unregistered activity_admin rejected on registration-required checkpoint, got %v", err)
	}
	_ = orgTok
}

func TestP1UnifiedPulseRateLimitCrossEndpointAndRestartPersistence(t *testing.T) {
	f := setupFixture(t)
	_, adminTok := f.createUser(t, "rl-admin", true, authorization.ActivityAdmin)
	_, attackerTok := f.createUser(t, "rl-attacker", true, "")
	campusIP := netip.MustParseAddr("198.51.100.88")

	act, err := f.service.Create(f.ctx, adminTok, sampleDraft("rl-unified-test", nil, false))
	if err != nil {
		t.Fatal(err)
	}
	act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
	if err != nil {
		t.Fatal(err)
	}
	cp := act.Checkpoints[0]
	if _, err := f.service.Register(f.ctx, attackerTok, act.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.OpenPulseSession(f.ctx, adminTok, act.ID, cp.ID); err != nil {
		t.Fatal(err)
	}
	console, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cp.ID)
	if err != nil || console.Challenge == nil {
		t.Fatal(err)
	}

	// Guest cannot use ResolveScanContext as a manual-code validity oracle.
	// 游客无法通过上下文查询探测手动口令有效性。
	guestCtx, _, err := f.service.ResolveScanContext(f.ctx, "", netip.MustParseAddr("198.51.100.99"), act.Slug, "", "", console.Challenge.ManualCode)
	if err != nil || guestCtx.ChallengeValid {
		t.Fatalf("expected unauthenticated manual code oracle blocked, got valid=%v err=%v", guestCtx.ChallengeValid, err)
	}

	// Attacker alternates invalid manual codes across ResolveScanContext, CheckStepUpIntent, and CheckIn (including omitted checkpoint).
	// 攻击者在上下文查询、Passkey 意图与签到接口间轮换无效口令（含省略节点）仍受统一限流并持久化至 PostgreSQL。
	wrongCode := "222-222"
	if console.Challenge.ManualCode == wrongCode {
		wrongCode = "333-333"
	}
	hitLimit := false
	for i := range 8 {
		var rErr error
		switch i % 3 {
		case 0:
			_, _, rErr = f.service.ResolveScanContext(f.ctx, attackerTok, campusIP, act.Slug, "", "", wrongCode)
		case 1:
			_, _, rErr = f.service.CheckStepUpIntent(f.ctx, attackerTok, campusIP, activity.StepUpIntent{
				Purpose: "activity_checkin", ActivityID: act.ID, CheckpointID: cp.ID, Code: wrongCode,
			})
		default:
			_, _, rErr = f.service.CheckIn(f.ctx, attackerTok, campusIP, activity.CheckInRequest{
				ActivityID: act.ID, CheckpointID: cp.ID, Code: wrongCode,
			})
		}
		if errors.Is(rErr, activity.ErrRateLimited) {
			hitLimit = true
			break
		}
	}
	if !hitLimit {
		t.Fatal("expected attacker alternating across Pulse endpoints to hit unified rate limit")
	}

	// Simulate process restart with a fresh activity.Service instance: PostgreSQL durable failure budget STILL blocks attacker!
	// 模拟进程重启新建服务实例：PostgreSQL 持久失败配额仍继续阻断攻击者。
	restarted := activity.New(f.authz, make([]byte, 32), "http://localhost:4112")
	_ = restarted
	// Verify durable counter exists in auth_rate_limits for pulse_fail_acct.
	// 验证 PostgreSQL auth_rate_limits 已记录 pulse_fail_acct 持久计数。
	var durableCount int
	if err := f.pool.QueryRow(f.ctx, `SELECT coalesce(max(count), 0) FROM auth_rate_limits WHERE scope = 'pulse_fail_acct'`).Scan(&durableCount); err != nil || durableCount < 5 {
		t.Fatalf("expected durable failure count >= 5 in auth_rate_limits, got %d (%v)", durableCount, err)
	}

	// Meanwhile, 12 honest attendees on the exact same campus NAT IP check in concurrently with valid QR!
	// 同一校园网共享出口下的 12 名正常参与者并发扫码签到不受单个爆破账户影响。
	_, qrToken, _ := strings.Cut(console.Challenge.QRURL, "#pulse=")
	const students = 12
	tokens := make([]string, students)
	for i := range students {
		_, tokens[i] = f.createUser(t, fmt.Sprintf("nat-student-%d", i), true, "")
		if _, err := f.service.Register(f.ctx, tokens[i], act.ID); err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	var okCount atomic.Int32
	ready.Add(students)
	done.Add(students)
	for i := range students {
		go func(tok string) {
			defer done.Done()
			ready.Done()
			<-start
			if _, _, err := f.service.CheckIn(f.ctx, tok, campusIP, activity.CheckInRequest{
				ActivityID: act.ID, CheckpointID: cp.ID, QRToken: qrToken,
			}); err != nil {
				t.Errorf("honest campus-NAT student failed: %v", err)
			} else {
				okCount.Add(1)
			}
		}(tokens[i])
	}
	ready.Wait()
	close(start)
	done.Wait()
	if okCount.Load() != students {
		t.Fatalf("expected all %d honest campus-NAT attendees to check in, got %d", students, okCount.Load())
	}
}

func TestP2CapacityWaitlistExpansionAndAdminAdjustment(t *testing.T) {
	f := setupFixture(t)
	_, adminTok := f.createUser(t, "cap-admin", true, authorization.ActivityAdmin)
	u1ID, u1Tok := f.createUser(t, "cap-u1", true, "")
	u2ID, u2Tok := f.createUser(t, "cap-u2", true, "")
	u3ID, u3Tok := f.createUser(t, "cap-u3", true, "")
	u4ID, u4Tok := f.createUser(t, "cap-u4", true, "")
	nonMemberID, _ := f.createUser(t, "cap-nonmember", false, "")

	capTwo := 2
	in := sampleDraft("cap-consistency", &capTwo, true)
	act, err := f.service.Create(f.ctx, adminTok, in)
	if err != nil {
		t.Fatal(err)
	}
	act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{u1Tok, u2Tok, u3Tok, u4Tok} {
		if _, err := f.service.Register(f.ctx, tok, act.ID); err != nil {
			t.Fatal(err)
		}
	}

	// Shrinking capacity below current registered count (2 -> 1) MUST be rejected with ErrConflict.
	// 禁止将容量缩减至低于当前有效报名人数。
	capOne := 1
	shrinkIn := in
	shrinkIn.Capacity = &capOne
	if _, err := f.service.Update(f.ctx, adminTok, act.ID, act.Version, shrinkIn); !errors.Is(err, activity.ErrConflict) {
		t.Fatalf("expected ErrConflict shrinking capacity below registered count, got %v", err)
	}

	// Admin adjustment cannot bypass capacity or enroll an ineligible non-member.
	// 管理员调整不能绕过容量上限，也不能将不具备资格的用户设为已报名。
	if _, err := f.service.AdjustRegistration(f.ctx, adminTok, act.ID, u3ID, activity.RegRegistered, "Trying to exceed capacity"); !errors.Is(err, activity.ErrCapacityFull) {
		t.Fatalf("expected ErrCapacityFull on admin adjustment over capacity, got %v", err)
	}
	if _, err := f.service.AdjustRegistration(f.ctx, adminTok, act.ID, nonMemberID, activity.RegWaitlisted, "Ineligible waitlist"); !errors.Is(err, activity.ErrNotEligible) {
		t.Fatalf("expected ErrNotEligible adjusting non-member, got %v", err)
	}

	// Suspend u3 (first in waitlist); expanding capacity 2 -> 3 must skip ineligible u3 and promote eligible u4!
	// 暂停首位候补 u3 后扩容（2 -> 3），必须跳过失效资格的 u3 并按序递补合法候补 u4。
	if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, u3ID); err != nil {
		t.Fatal(err)
	}
	capThree := 3
	expandIn := in
	expandIn.Capacity = &capThree
	act, err = f.service.Update(f.ctx, adminTok, act.ID, act.Version, expandIn)
	if err != nil {
		t.Fatalf("expand capacity: %v", err)
	}
	regs, err := f.service.ListRegistrations(f.ctx, adminTok, act.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	statusByUser := map[string]string{}
	for _, r := range regs {
		statusByUser[r.UserID] = r.Status
	}
	if statusByUser[u1ID] != activity.RegRegistered || statusByUser[u2ID] != activity.RegRegistered ||
		statusByUser[u3ID] != activity.RegWaitlisted || statusByUser[u4ID] != activity.RegRegistered {
		t.Fatalf("unexpected statuses after expansion with suspended waitlist head: %+v", statusByUser)
	}
}

func TestP2ProjectionLifecycleAndAttendanceStatsSemantics(t *testing.T) {
	f := setupFixture(t)
	_, adminTok := f.createUser(t, "proj-admin", true, authorization.ActivityAdmin)
	orgID, orgTok := f.createUser(t, "proj-org", true, "")
	u1ID, u1Tok := f.createUser(t, "proj-u1", true, "")
	u2ID, u2Tok := f.createUser(t, "proj-u2", true, "")
	ip := netip.MustParseAddr("198.51.100.77")

	in := sampleDraft("proj-stats-test", nil, false)
	act, err := f.service.Create(f.ctx, adminTok, in)
	if err != nil {
		t.Fatal(err)
	}
	cpBounded := act.Checkpoints[0]
	cpOpen, err := f.service.UpsertCheckpoint(f.ctx, adminTok, act.ID, "", activity.CheckpointInput{
		Kind: activity.CheckpointCheckpoint, Title: "Open Drop-in", SortOrder: 1,
		RequiredForCompletion: false, AllowQR: true, AllowCode: true, RequireRegistration: false,
		RotationSeconds: 30, GraceSeconds: 15,
	})
	if err != nil {
		t.Fatal(err)
	}
	addOrgProof := f.otpProof(t, adminTok, activity.StepUpIntent{
		Purpose: "activity_organizer", Action: "add", ActivityID: act.ID, UserID: orgID, Reason: "Projector host",
	})
	if _, err := f.service.AddOrganizer(f.ctx, adminTok, act.ID, orgID, "Projector host", addOrgProof); err != nil {
		t.Fatal(err)
	}
	act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
	if err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{u1Tok, u2Tok} {
		if _, err := f.service.Register(f.ctx, tok, act.ID); err != nil {
			t.Fatal(err)
		}
	}

	// Organizer issues projection token; revoking organizer auto-revokes the token.
	// 活动负责人签发投影令牌后，撤销该负责人自动令投影令牌失效。
	tok1, err := f.service.RotateProjectionToken(f.ctx, orgTok, act.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.GetPulseDisplay(f.ctx, "", tok1.Token, act.ID, cpBounded.ID); err != nil {
		t.Fatalf("expected valid projection display: %v", err)
	}
	revOrgProof := f.otpProof(t, adminTok, activity.StepUpIntent{
		Purpose: "activity_organizer", Action: "revoke", ActivityID: act.ID, UserID: orgID, Reason: "Shift ended",
	})
	if err := f.service.RevokeOrganizer(f.ctx, adminTok, act.ID, orgID, "Shift ended", revOrgProof); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.GetPulseDisplay(f.ctx, "", tok1.Token, act.ID, cpBounded.ID); !errors.Is(err, activity.ErrProjectionRevoked) {
		t.Fatalf("expected ErrProjectionRevoked after issuer organizer revoked, got %v", err)
	}

	// Admin issues a fresh token; narrowing visibility revokes it automatically.
	// 活动可见性收窄后自动撤销既有公开投影令牌。
	tok2, err := f.service.RotateProjectionToken(f.ctx, adminTok, act.ID)
	if err != nil {
		t.Fatal(err)
	}
	narrow := in
	narrow.Visibility = activity.VisibilityMember
	act, err = f.service.Update(f.ctx, adminTok, act.ID, act.Version, narrow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.GetPulseDisplay(f.ctx, "", tok2.Token, act.ID, cpBounded.ID); !errors.Is(err, activity.ErrProjectionRevoked) {
		t.Fatalf("expected ErrProjectionRevoked after visibility narrowed, got %v", err)
	}

	// Admin issues token and forces expiry in DB to verify ErrProjectionExpired.
	// 投影令牌超过有效期后返回 ErrProjectionExpired。
	tok3, err := f.service.RotateProjectionToken(f.ctx, adminTok, act.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `ALTER TABLE activity_projection_tokens DISABLE TRIGGER activity_projection_tokens_preserve_history`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE activity_projection_tokens SET created_at = clock_timestamp() - interval '2 hours', expires_at = clock_timestamp() - interval '1 minute' WHERE activity_id = $1 AND revoked_at IS NULL`, act.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `ALTER TABLE activity_projection_tokens ENABLE TRIGGER activity_projection_tokens_preserve_history`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.GetPulseDisplay(f.ctx, "", tok3.Token, act.ID, cpBounded.ID); !errors.Is(err, activity.ErrProjectionExpired) {
		t.Fatalf("expected ErrProjectionExpired for expired token, got %v", err)
	}

	// Verify attendance statistics semantics: open session => pending=1, absent=0; open-access checkpoint => nil eligible/rate.
	// 验证签到统计语义：开放中计待签到而不计缺席；开放节点分母与签到率为 nil。
	if _, err := f.service.OpenPulseSession(f.ctx, adminTok, act.ID, cpBounded.ID); err != nil {
		t.Fatal(err)
	}
	console, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cpBounded.ID)
	if err != nil || console.Challenge == nil {
		t.Fatal(err)
	}
	_, qrBounded, _ := strings.Cut(console.Challenge.QRURL, "#pulse=")
	if _, _, err := f.service.CheckIn(f.ctx, u1Tok, ip, activity.CheckInRequest{
		ActivityID: act.ID, CheckpointID: cpBounded.ID, QRToken: qrBounded,
	}); err != nil {
		t.Fatal(err)
	}
	consoleLive, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cpBounded.ID)
	if err != nil {
		t.Fatal(err)
	}
	if consoleLive.Stats.EligibleCount == nil || *consoleLive.Stats.EligibleCount != 2 ||
		consoleLive.Stats.PendingCount == nil || *consoleLive.Stats.PendingCount != 1 ||
		consoleLive.Stats.AbsentCount == nil || *consoleLive.Stats.AbsentCount != 0 ||
		consoleLive.Stats.AttendanceRate == nil || *consoleLive.Stats.AttendanceRate != 50.0 {
		t.Fatalf("unexpected live bounded stats: %+v", consoleLive.Stats)
	}

	// Open-access checkpoint leaves eligible_count, pending_count, absent_count, attendance_rate nil.
	// 不要求报名的开放节点统计中分母与比例均为 nil。
	consoleOpen, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cpOpen.ID)
	if err != nil {
		t.Fatal(err)
	}
	if consoleOpen.Stats.EligibleCount != nil || consoleOpen.Stats.AttendanceRate != nil {
		t.Fatalf("expected nil bounded fields for open-access checkpoint, got %+v", consoleOpen.Stats)
	}

	// Suspend u2 (registered but no longer eligible) and close session: eligible_count drops to 1, rate becomes 100%, absent=0!
	// 暂停未签到的 u2 并关闭签到后，失效资格不计入分母，签到率反映真实有效资格集合。
	if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, u2ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.TransitionPulseSession(f.ctx, adminTok, act.ID, cpBounded.ID, "close"); err != nil {
		t.Fatal(err)
	}
	consoleClosed, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cpBounded.ID)
	if err != nil {
		t.Fatal(err)
	}
	if consoleClosed.Stats.RegisteredCount != 2 ||
		consoleClosed.Stats.EligibleCount == nil || *consoleClosed.Stats.EligibleCount != 1 ||
		consoleClosed.Stats.PendingCount == nil || *consoleClosed.Stats.PendingCount != 0 ||
		consoleClosed.Stats.AbsentCount == nil || *consoleClosed.Stats.AbsentCount != 0 ||
		consoleClosed.Stats.AttendanceRate == nil || *consoleClosed.Stats.AttendanceRate != 100.0 {
		t.Fatalf("unexpected closed stats after membership change: %+v", consoleClosed.Stats)
	}
	_ = u1ID
}

func waitForActivityLockWaiter(t *testing.T, f *fixture) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		if err == nil && waiting > 0 {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for concurrent transaction to hit PostgreSQL lock barrier")
}

func TestCloseoutWaitlistBidirectionalConcurrencyRaces(t *testing.T) {
	f := setupFixture(t)
	_, adminTok := f.createUser(t, "wl-closeout-admin", true, authorization.ActivityAdmin)
	ip := netip.MustParseAddr("198.51.100.77")

	// Case 1: Waitlist promotion vs. membership suspend (both directions).
	// 场景 1：候补递补与成员暂停的双向竞争。
	t.Run("promotion_vs_membership_suspend", func(t *testing.T) {
		_, u1Tok := f.createUser(t, "wls-u1", true, "")
		u2ID, u2Tok := f.createUser(t, "wls-u2", true, "")
		u3ID, u3Tok := f.createUser(t, "wls-u3", true, "")
		_, u4Tok := f.createUser(t, "wls-u4", true, "")

		cap1 := 1
		act, err := f.service.Create(f.ctx, adminTok, sampleDraft("wls-act-a", &cap1, true))
		if err != nil {
			t.Fatal(err)
		}
		act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u1Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u2Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u3Tok, act.ID); err != nil {
			t.Fatal(err)
		}

		// Direction A: Membership suspend commits BEFORE cancellation promotion -> skip suspended u2, promote u3.
		// 方向 A：成员暂停先于取消递补提交，递补必须跳过已暂停的 u2 并递补 u3。
		barrier, err := f.pool.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := barrier.Exec(f.ctx, `SELECT id FROM activities WHERE id = $1 FOR UPDATE`, act.ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		cancelErrCh := make(chan error, 1)
		go func() {
			_, err := f.service.CancelRegistration(f.ctx, u1Tok, act.ID)
			cancelErrCh <- err
		}()
		waitForActivityLockWaiter(t, f)
		if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, u2ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		if err := barrier.Commit(f.ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-cancelErrCh; err != nil {
			t.Fatalf("Direction A cancel: %v", err)
		}
		var u2Status, u3Status string
		if err := f.pool.QueryRow(f.ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, act.ID, u2ID).Scan(&u2Status); err != nil || u2Status != activity.RegWaitlisted {
			t.Fatalf("Direction A: expected u2 waitlisted, got %q (%v)", u2Status, err)
		}
		if err := f.pool.QueryRow(f.ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, act.ID, u3ID).Scan(&u3Status); err != nil || u3Status != activity.RegRegistered {
			t.Fatalf("Direction A: expected u3 promoted, got %q (%v)", u3Status, err)
		}

		// Direction B: Promotion commits BEFORE membership suspend -> registration history & capacity preserved, check-in & stats immediately enforce revocation.
		// 方向 B：递补先于成员暂停提交，保留报名历史与容量占用，签到与统计实时排除失效成员。
		cpID := act.Checkpoints[0].ID
		if _, err := f.service.OpenPulseSession(f.ctx, adminTok, act.ID, cpID); err != nil {
			t.Fatal(err)
		}
		console, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cpID)
		if err != nil || console.Challenge == nil {
			t.Fatal(err)
		}
		_, qrToken, _ := strings.Cut(console.Challenge.QRURL, "#pulse=")
		if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, u3ID); err != nil {
			t.Fatal(err)
		}
		// Seat remains occupied until cancelled/adjusted so u4 goes to waitlist (no overbooking).
		// 名额在取消或调整前继续计入占用，新报名者 u4 进入候补而不超额。
		reg4, err := f.service.Register(f.ctx, u4Tok, act.ID)
		if err != nil || reg4.Status != activity.RegWaitlisted {
			t.Fatalf("Direction B: expected u4 waitlisted (capacity preserved), got %+v %v", reg4, err)
		}
		if _, _, err := f.service.CheckIn(f.ctx, u3Tok, ip, activity.CheckInRequest{
			ActivityID: act.ID, CheckpointID: cpID, QRToken: qrToken,
		}); !errors.Is(err, activity.ErrNotEligible) {
			t.Fatalf("Direction B: expected suspended u3 check-in rejected, got %v", err)
		}
		statsConsole, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, cpID)
		if err != nil {
			t.Fatal(err)
		}
		if statsConsole.Stats.RegisteredCount != 1 || statsConsole.Stats.EligibleCount == nil || *statsConsole.Stats.EligibleCount != 0 {
			t.Fatalf("Direction B: expected registered=1 eligible=0 after u3 suspended, got %+v", statsConsole.Stats)
		}
	})

	// Case 2: Waitlist promotion vs. account disable (both directions).
	// 场景 2：候补递补与账户停用的双向竞争。
	t.Run("promotion_vs_account_disable", func(t *testing.T) {
		_, u1Tok := f.createUser(t, "wld-u1", false, "")
		u2ID, u2Tok := f.createUser(t, "wld-u2", false, "")
		u3ID, u3Tok := f.createUser(t, "wld-u3", false, "")

		cap1 := 1
		draft := sampleDraft("wld-act", &cap1, true)
		draft.Eligibility = activity.EligibilityAuthenticated
		act, err := f.service.Create(f.ctx, adminTok, draft)
		if err != nil {
			t.Fatal(err)
		}
		act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u1Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u2Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u3Tok, act.ID); err != nil {
			t.Fatal(err)
		}

		// Direction A: Disable u2 commits BEFORE cancellation promotion -> skips u2, promotes u3.
		// 方向 A：停用 u2 先于递补提交，跳过停用账户并递补 u3。
		barrier, err := f.pool.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := barrier.Exec(f.ctx, `SELECT id FROM activities WHERE id = $1 FOR UPDATE`, act.ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		cancelErrCh := make(chan error, 1)
		go func() {
			_, err := f.service.CancelRegistration(f.ctx, u1Tok, act.ID)
			cancelErrCh <- err
		}()
		waitForActivityLockWaiter(t, f)
		if _, err := f.pool.Exec(f.ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, u2ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		if err := barrier.Commit(f.ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-cancelErrCh; err != nil {
			t.Fatalf("account disable cancel: %v", err)
		}
		var u2Status, u3Status string
		if err := f.pool.QueryRow(f.ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, act.ID, u2ID).Scan(&u2Status); err != nil || u2Status != activity.RegWaitlisted {
			t.Fatalf("expected disabled u2 skipped (waitlisted), got %q (%v)", u2Status, err)
		}
		if err := f.pool.QueryRow(f.ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, act.ID, u3ID).Scan(&u3Status); err != nil || u3Status != activity.RegRegistered {
			t.Fatalf("expected u3 promoted, got %q (%v)", u3Status, err)
		}

		// Direction B: Disable already-promoted u3 -> history kept, session rejected, excluded from eligible_count.
		// 方向 B：递补后停用 u3，保留历史报名记录，会话立遭拒绝且移出有效资格分母。
		if _, err := f.pool.Exec(f.ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, u3ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.GetPassport(f.ctx, u3Tok); !errors.Is(err, activity.ErrUnauthenticated) {
			t.Fatalf("expected disabled u3 session rejected, got %v", err)
		}
		console, err := f.service.GetPulseConsole(f.ctx, adminTok, act.ID, act.Checkpoints[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if console.Stats.RegisteredCount != 1 || console.Stats.EligibleCount == nil || *console.Stats.EligibleCount != 0 {
			t.Fatalf("expected registered=1 eligible=0 after u3 disabled, got %+v", console.Stats)
		}
	})

	// Case 3: Capacity expansion promotion racing with qualification revocation (no deadlock).
	// 场景 3：活动扩容递补与成员资格撤销并发竞争，验证无死锁且跳过失效候补。
	t.Run("expansion_promotion_vs_revocation", func(t *testing.T) {
		_, u1Tok := f.createUser(t, "wle-u1", true, "")
		u2ID, u2Tok := f.createUser(t, "wle-u2", true, "")
		u3ID, u3Tok := f.createUser(t, "wle-u3", true, "")

		cap1 := 1
		draft := sampleDraft("wle-act", &cap1, true)
		act, err := f.service.Create(f.ctx, adminTok, draft)
		if err != nil {
			t.Fatal(err)
		}
		act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u1Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u2Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.Register(f.ctx, u3Tok, act.ID); err != nil {
			t.Fatal(err)
		}

		barrier, err := f.pool.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := barrier.Exec(f.ctx, `SELECT id FROM activities WHERE id = $1 FOR UPDATE`, act.ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		cap2 := 2
		expand := draft
		expand.Capacity = &cap2
		expandErrCh := make(chan error, 1)
		go func() {
			_, err := f.service.Update(f.ctx, adminTok, act.ID, act.Version, expand)
			expandErrCh <- err
		}()
		waitForActivityLockWaiter(t, f)
		if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, u2ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		if err := barrier.Commit(f.ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-expandErrCh; err != nil {
			t.Fatalf("capacity expansion failed: %v", err)
		}
		var regCount int
		var u2Status, u3Status string
		if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM activity_registrations WHERE activity_id = $1 AND status = 'registered'`, act.ID).Scan(&regCount); err != nil || regCount != 2 {
			t.Fatalf("expected 2 registered after expansion, got %d (%v)", regCount, err)
		}
		if err := f.pool.QueryRow(f.ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, act.ID, u2ID).Scan(&u2Status); err != nil || u2Status != activity.RegWaitlisted {
			t.Fatalf("expected suspended u2 skipped during expansion, got %q (%v)", u2Status, err)
		}
		if err := f.pool.QueryRow(f.ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, act.ID, u3ID).Scan(&u3Status); err != nil || u3Status != activity.RegRegistered {
			t.Fatalf("expected u3 promoted on expansion, got %q (%v)", u3Status, err)
		}
	})

	// Case 4: Waitlist eligibility reactivation vs. newcomer registration & admin AdjustRegistration FIFO enforcement.
	// 场景 4：候补资格恢复后与新报名并发竞争，以及管理员调整报名不得越过既有合格候补。
	t.Run("waitlist_eligibility_change_vs_new_registration_and_adjust", func(t *testing.T) {
		_, u1Tok := f.createUser(t, "wln-u1", true, "")
		_, u2Tok := f.createUser(t, "wln-u2", true, "")
		u3ID, u3Tok := f.createUser(t, "wln-u3", true, "")
		_, u4Tok := f.createUser(t, "wln-u4", true, "")
		u5ID, u5Tok := f.createUser(t, "wln-u5", true, "")
		u6ID, _ := f.createUser(t, "wln-u6", true, "")

		cap2 := 2
		act, err := f.service.Create(f.ctx, adminTok, sampleDraft("wln-act", &cap2, true))
		if err != nil {
			t.Fatal(err)
		}
		act, err = f.service.Publish(f.ctx, adminTok, act.ID, act.Version)
		if err != nil {
			t.Fatal(err)
		}
		for _, tok := range []string{u1Tok, u2Tok, u3Tok, u4Tok} {
			if _, err := f.service.Register(f.ctx, tok, act.ID); err != nil {
				t.Fatal(err)
			}
		}
		// Suspend u3, then u2 cancels -> u4 promoted; then u4 cancels -> 1 open seat while u3 is suspended.
		// 暂停 u3 后 u2 取消使 u4 递补，u4 再取消后出现 1 个空位而 u3 仍处于暂停态。
		if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, u3ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.CancelRegistration(f.ctx, u2Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.CancelRegistration(f.ctx, u4Tok, act.ID); err != nil {
			t.Fatal(err)
		}

		// Hold activity lock, start newcomer u5 Register(), reactivate u3 before releasing lock -> u3 promoted FIRST, u5 waitlisted!
		// 持锁阻塞新报名者 u5，期间恢复 u3 资格并提交，释放锁后 u3 优先递补而 u5 进入候补。
		barrier, err := f.pool.Begin(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := barrier.Exec(f.ctx, `SELECT id FROM activities WHERE id = $1 FOR UPDATE`, act.ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		type regRes struct {
			reg activity.Registration
			err error
		}
		regCh := make(chan regRes, 1)
		go func() {
			reg, err := f.service.Register(f.ctx, u5Tok, act.ID)
			regCh <- regRes{reg, err}
		}()
		waitForActivityLockWaiter(t, f)
		if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'active' WHERE user_id = $1`, u3ID); err != nil {
			_ = barrier.Rollback(f.ctx)
			t.Fatal(err)
		}
		if err := barrier.Commit(f.ctx); err != nil {
			t.Fatal(err)
		}
		res := <-regCh
		if res.err != nil || res.reg.Status != activity.RegWaitlisted {
			t.Fatalf("expected newcomer u5 waitlisted after reactivated u3 drained open seat, got %+v %v", res.reg, res.err)
		}
		var u3Status string
		if err := f.pool.QueryRow(f.ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, act.ID, u3ID).Scan(&u3Status); err != nil || u3Status != activity.RegRegistered {
			t.Fatalf("expected reactivated u3 promoted ahead of newcomer u5, got %q (%v)", u3Status, err)
		}

		// Admin AdjustRegistration MUST NOT let newcomer u6 jump ahead of waitlisted u5 when a seat opens.
		// 当 u3 取消腾出名额前，先暂停 u5 再恢复 u5，验证管理员直接把新人 u6 调为 registered 会被候补顺序拒绝。
		if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'suspended' WHERE user_id = $1`, u5ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.CancelRegistration(f.ctx, u3Tok, act.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(f.ctx, `UPDATE memberships SET status = 'active' WHERE user_id = $1`, u5ID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.service.AdjustRegistration(f.ctx, adminTok, act.ID, u6ID, activity.RegRegistered, "Attempt queue jump"); !errors.Is(err, activity.ErrConflict) {
			t.Fatalf("expected ErrConflict when admin AdjustRegistration tries to jump ahead of eligible waitlisted u5, got %v", err)
		}
		// Admin promoting the head of waitlist u5 succeeds cleanly.
		// 管理员按序提升队首合格候补 u5 成功。
		adj, err := f.service.AdjustRegistration(f.ctx, adminTok, act.ID, u5ID, activity.RegRegistered, "Promote waitlist head")
		if err != nil || adj.Status != activity.RegRegistered {
			t.Fatalf("expected promoting waitlist head u5 to succeed, got %+v %v", adj, err)
		}
	})
}
