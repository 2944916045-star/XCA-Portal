package activity

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
)

func TestActivityCategoryValidation(t *testing.T) {
	start := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	in := ActivityInput{
		Slug: "category-test", Title: "Category test", Format: FormatOffline,
		Visibility: VisibilityPublic, Eligibility: EligibilityAuthenticated,
		StartsAt: start, EndsAt: start.Add(time.Hour),
	}
	for i := range 12 {
		in.Categories = append(in.Categories, fmt.Sprintf("cat_%d", i))
	}
	if err := ValidateInput(&in, true); err != nil {
		t.Fatalf("12 distinct codes: %v", err)
	}
	for _, codes := range [][]string{
		nil, {}, {""}, {"bad code"}, {"workshop", "other", "workshop"}, append(in.Categories, "other"),
	} {
		in.Categories = codes
		if err := ValidateInput(&in, true); err != ErrInvalid {
			t.Fatalf("categories %v: %v", codes, err)
		}
	}

	limit := strings.Repeat("研", 48)
	names := ActivityCategoryInput{NameZH: "　" + limit + " ", NameEN: "   Seminar  "}
	if err := names.Validate(); err != nil || names.NameZH != limit || names.NameEN != "Seminar" {
		t.Fatalf("trimmed Unicode names: %+v, %v", names, err)
	}
	for _, invalid := range []string{"", "　 ", "line\nbreak", limit + "讨"} {
		for _, names := range []ActivityCategoryInput{{NameZH: invalid, NameEN: "Seminar"}, {NameZH: "研讨", NameEN: invalid}} {
			if err := names.Validate(); err != ErrInvalid {
				t.Fatalf("preset names %+v: %v", names, err)
			}
		}
	}
}

func TestValidationAndBindings(t *testing.T) {
	if !ValidSlug("spring-workshop-2026") || ValidSlug("Bad_Slug") || ValidSlug("ab") {
		t.Fatal("unexpected slug validation")
	}
	goodCover := "/activities/hero.webp"
	goodHTTPS := "https://cdn.example.com/cover.png"
	badJS := "javascript:alert(1)"
	badHTTP := "http://example.com/cover.png"
	badTraversal := "/activities/../secret.png"
	if !ValidCoverURL(&goodCover) || !ValidCoverURL(&goodHTTPS) || ValidCoverURL(&badJS) || ValidCoverURL(&badHTTP) || ValidCoverURL(&badTraversal) {
		t.Fatal("unexpected cover URL validation")
	}

	code, ok := NormalizeManualCode("a2b-3cd")
	if !ok || code != "A2B3CD" {
		t.Fatalf("NormalizeManualCode failed: %q %v", code, ok)
	}
	for _, ambiguous := range []string{"0AB234", "OAB234", "1AB234", "IAB234", "LAB234", "AB23", "AB23456"} {
		if _, ok := NormalizeManualCode(ambiguous); ok {
			t.Fatalf("expected ambiguous or wrong-length code %q to be rejected", ambiguous)
		}
	}

	for _, tc := range []struct{ in, want string }{
		{"=HYPERLINK(\"http://evil\")", "'=HYPERLINK(\"http://evil\")"},
		{"+1+1", "'+1+1"},
		{"-2+3", "'-2+3"},
		{"@SUM(A1:A2)", "'@SUM(A1:A2)"},
		{"  =cmd|' /C calc'!A0", "'  =cmd|' /C calc'!A0"},
		{"Normal Name", "Normal Name"},
	} {
		if got := SanitizeCSVCell(tc.in); got != tc.want {
			t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Verify deterministic Pulse challenge derivation, non-reusability, and full grace-window lookback.
	// 验证 Pulse 挑战派生确定性、跨节点隔离以及 grace_seconds > rotation_seconds 时的完整容错窗口。
	key := domain.DerivePulseKey([]byte("0123456789abcdef0123456789abcdef"))
	salt := []byte("0123456789abcdef0123456789abcdef")
	c1 := domain.DeriveChallenge(key, "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", 1, 1, salt)
	c2 := domain.DeriveChallenge(key, "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333", 2, 1, salt)
	c3 := domain.DeriveChallenge(key, "11111111-1111-4111-8111-111111111111", "44444444-4444-4444-8444-444444444444", "33333333-3333-4333-8333-333333333333", 1, 1, salt)
	if len(c1.QRToken) != 43 || len(c1.ManualCode) != 6 || !strings.Contains(c1.FormattedCode, "-") {
		t.Fatalf("unexpected derived challenge format: %+v", c1)
	}
	if c1.QRToken == c2.QRToken || c1.QRToken == c3.QRToken {
		t.Fatal("derived challenges must differ across generations and checkpoints")
	}

	// Verify 15s rotation with 30s grace accepts slot 1 at t=+40s (2 slots back) and rejects at t=+46s.
	// 验证 15 秒轮换配合 30 秒容错时，第 1 片在 +40 秒仍有效而在 +46 秒过期拒绝。
	resumedAt := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	sess := domain.PulseSessionCrypto{
		ID: "33333333-3333-4333-8333-333333333333", ActivityID: "11111111-1111-4111-8111-111111111111",
		CheckpointID: "22222222-2222-4222-8222-222222222222", Status: PulseOpen,
		EpochSalt: salt, ResumeGen: 1, ResumedAt: resumedAt, RotationSeconds: 15, GraceSeconds: 30,
	}
	if seq, _, _, _, ok := domain.MatchDerivedChallenge(key, sess, c1.QRToken, "", resumedAt.Add(40*time.Second)); !ok || seq != 1 {
		t.Fatalf("expected slot 1 still within 30s grace at +40s, got seq=%d ok=%v", seq, ok)
	}
	if _, _, _, _, ok := domain.MatchDerivedChallenge(key, sess, c1.QRToken, "", resumedAt.Add(46*time.Second)); ok {
		t.Fatal("expected slot 1 expired at +46s")
	}
}

func TestCheckpointRotationAndGrace(t *testing.T) {
	for _, tc := range []struct {
		rotation, grace, wantRotation int
		wantErr                       error
	}{
		{0, 0, 30, nil},
		{7, 0, 0, ErrInvalid},
		{8, 0, 8, nil},
		{8, 30, 8, nil},
		{8, -1, 0, ErrInvalid},
		{8, 31, 0, ErrInvalid},
		{13, 17, 13, nil},
		{15, 30, 15, nil},
		{120, 30, 120, nil},
		{121, 0, 0, ErrInvalid},
	} {
		in := CheckpointInput{
			Kind: CheckpointCheckIn, Title: "Entrance", AllowQR: true, AllowCode: true,
			RotationSeconds: tc.rotation, GraceSeconds: tc.grace,
		}
		err := ValidateCheckpointInput(&in)
		if err != tc.wantErr || (err == nil && (in.RotationSeconds != tc.wantRotation || in.GraceSeconds != tc.grace)) {
			t.Errorf("rotation=%d grace=%d: got (%d, %d, %v), want (%d, %d, %v)",
				tc.rotation, tc.grace, in.RotationSeconds, in.GraceSeconds, err, tc.wantRotation, tc.grace, tc.wantErr)
		}
	}
}

func TestPulseFourSlotGraceWindow(t *testing.T) {
	key := domain.DerivePulseKey([]byte("0123456789abcdef0123456789abcdef"))
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	sess := domain.PulseSessionCrypto{
		ID: "33333333-3333-4333-8333-333333333333", ActivityID: "11111111-1111-4111-8111-111111111111",
		CheckpointID: "22222222-2222-4222-8222-222222222222", Status: PulseOpen,
		EpochSalt: []byte("0123456789abcdef0123456789abcdef"), ResumeGen: 1, ResumedAt: start,
		RotationSeconds: 8, GraceSeconds: 30,
	}
	now := start.Add(38 * time.Second)
	seq, issued, expires, until := domain.SlotForTime(start, sess.RotationSeconds, sess.GraceSeconds, now)
	if seq != 5 || !issued.Equal(start.Add(32*time.Second)) || !expires.Equal(start.Add(40*time.Second)) || !until.Equal(start.Add(70*time.Second)) {
		t.Fatalf("unexpected current slot at +38s: %d %v %v %v", seq, issued, expires, until)
	}

	// Slot 1 reaches its grace deadline inside slot 5, before the next rotation.
	// 第 1 个时间片的容错期在第 5 个时间片内截止，早于下一次轮换。
	for slot := int64(1); slot <= 5; slot++ {
		ch := domain.DeriveChallenge(key, sess.ActivityID, sess.CheckpointID, sess.ID, sess.ResumeGen, slot, sess.EpochSalt)
		for _, input := range []struct{ method, qr, code string }{
			{"QR", ch.QRToken, ""},
			{"code", "", ch.FormattedCode},
		} {
			got, _, _, _, ok := domain.MatchDerivedChallenge(key, sess, input.qr, input.code, now)
			if !ok || got != slot {
				t.Errorf("%s slot %d at +38s: got slot %d, valid=%v", input.method, slot, got, ok)
			}
			got, _, _, _, ok = domain.MatchDerivedChallenge(key, sess, input.qr, input.code, now.Add(time.Nanosecond))
			if ok != (slot != 1) || (ok && got != slot) {
				t.Errorf("%s slot %d after first grace deadline: got slot %d, valid=%v", input.method, slot, got, ok)
			}
		}
	}
}

func TestUnifiedPolicyAndPulseStatsSemantics(t *testing.T) {
	guest := domain.Viewer{}
	normal := domain.Viewer{Authenticated: true}
	member := domain.Viewer{Authenticated: true, IsActiveMember: true}
	admin := domain.Viewer{Authenticated: true, IsActiveMember: true, IsGlobalAdmin: true}

	if domain.CanViewActivity(VisibilityMember, StatusPublished, guest) ||
		domain.CanViewActivity(VisibilityMember, StatusPublished, normal) ||
		!domain.CanViewActivity(VisibilityMember, StatusPublished, member) {
		t.Fatal("member visibility must exclude guests and non-members")
	}
	if domain.CanViewActivity(VisibilityAuthenticated, StatusPublished, guest) ||
		!domain.CanViewActivity(VisibilityAuthenticated, StatusPublished, normal) {
		t.Fatal("authenticated visibility must exclude guests")
	}
	if domain.CanViewActivity(VisibilityPublic, StatusDraft, member) ||
		!domain.CanViewActivity(VisibilityPublic, StatusDraft, admin) {
		t.Fatal("drafts must only be visible to admins/organizers")
	}

	// Admin privilege never bypasses registration requirement for check-in.
	// 活动管理权限不能替代普通参与或报名要求。
	err := domain.EvaluateCheckInAccess(domain.CheckInPolicyInput{
		ActivityStatus: StatusPublished, Visibility: VisibilityPublic, Eligibility: EligibilityActiveMember,
		AllowQR: true, AllowCode: true, RequireRegistration: true, Now: time.Now(), Viewer: admin, HasQR: true,
	})
	if err != ErrNotEligible {
		t.Fatalf("expected ErrNotEligible for unregistered admin, got %v", err)
	}

	// Open-access checkpoint (require_registration=false) must leave eligible_count/rate nil.
	// 不要求报名的开放节点不伪造资格分母和签到率百分比。
	openStats := domain.ComputePulseStats(domain.PulseStatsInput{
		RequireRegistration: false, RegisteredCount: 2, CheckedInCount: 5, LateCount: 1, RevokedCount: 1,
		ActivityStatus: StatusPublished, SessionStatus: PulseOpen, Now: time.Now(),
	})
	if openStats.EligibleCount != nil || openStats.PendingCount != nil || openStats.AbsentCount != nil || openStats.AttendanceRate != nil {
		t.Fatalf("expected nil bounded fields for open checkpoint, got %+v", openStats)
	}

	// Bounded checkpoint while open counts unattended as pending, not absent; once closed counts as absent.
	// 要求报名的节点在开放中计为待签到而非缺席，结束后才计为最终缺席。
	liveStats := domain.ComputePulseStats(domain.PulseStatsInput{
		RequireRegistration: true, RegisteredCount: 10, EligibleRegistered: 8, CheckedInCount: 5, EligibleCheckedIn: 4,
		ActivityStatus: StatusPublished, SessionStatus: PulseOpen, Now: time.Now(),
	})
	if liveStats.EligibleCount == nil || *liveStats.EligibleCount != 8 ||
		liveStats.PendingCount == nil || *liveStats.PendingCount != 4 ||
		liveStats.AbsentCount == nil || *liveStats.AbsentCount != 0 ||
		liveStats.AttendanceRate == nil || *liveStats.AttendanceRate != 50.0 {
		t.Fatalf("unexpected live bounded stats: %+v", liveStats)
	}
	closedStats := domain.ComputePulseStats(domain.PulseStatsInput{
		RequireRegistration: true, RegisteredCount: 10, EligibleRegistered: 8, CheckedInCount: 5, EligibleCheckedIn: 4,
		ActivityStatus: StatusCompleted, SessionStatus: PulseClosed, Now: time.Now(),
	})
	if closedStats.PendingCount == nil || *closedStats.PendingCount != 0 ||
		closedStats.AbsentCount == nil || *closedStats.AbsentCount != 4 {
		t.Fatalf("unexpected concluded bounded stats: %+v", closedStats)
	}
}

func TestUnifiedLimiterBoundedMemoryAndCampusNAT(t *testing.T) {
	limiter := newPulseLimiter()
	limiter.maxBuckets = 32
	now := time.Now()
	campusIP := netip.MustParseAddr("192.0.2.10")

	// Switching checkpoints or omitting checkpoint_id cannot bypass per-account manual-code budget.
	// 切换节点或省略节点 ID 均无法绕过账户级手动口令统一限流。
	for i := range 6 {
		cp := fmt.Sprintf("cp-%d", i)
		if i == 0 {
			cp = ""
		}
		if retry := limiter.AdmitAttempt(pulseAttemptSpec{
			UserID: "attacker", ActivityRef: "act-1", CheckpointID: cp, IP: campusIP, HasChallenge: true, IsCode: true,
		}, now); retry != 0 {
			t.Fatalf("attempt %d unexpectedly blocked: retry=%d", i, retry)
		}
	}
	if retry := limiter.AdmitAttempt(pulseAttemptSpec{
		UserID: "attacker", ActivityRef: "act-other", CheckpointID: "cp-new", IP: campusIP, HasChallenge: true, IsCode: true,
	}, now); retry == 0 {
		t.Fatal("expected 7th cross-target manual-code attempt to be rate limited")
	}

	// Honest attendees sharing the campus NAT IP still succeed.
	// 同一校园网出口下的正常参与者不受单个爆破账户影响。
	for i := range 40 {
		if retry := limiter.AdmitAttempt(pulseAttemptSpec{
			UserID: fmt.Sprintf("student-%d", i), ActivityRef: "act-1", CheckpointID: "cp-1", IP: campusIP, HasChallenge: true, IsCode: false,
		}, now); retry != 0 {
			t.Fatalf("honest student %d blocked on shared campus NAT: retry=%d", i, retry)
		}
	}
	if len(limiter.buckets) > limiter.maxBuckets {
		t.Fatalf("expected limiter memory bounded at %d, got %d", limiter.maxBuckets, len(limiter.buckets))
	}
}
