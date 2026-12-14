package domain

import (
	"math"
	"strings"
	"time"
)

// SanitizeCSVCell neutralizes spreadsheet formula injection for untrusted text fields.
// SanitizeCSVCell 对可能触发电子表格公式注入的字段进行安全转义。
func SanitizeCSVCell(raw string) string {
	cleaned := strings.ReplaceAll(raw, "\r\n", " ")
	cleaned = strings.ReplaceAll(cleaned, "\r", " ")
	cleaned = strings.ReplaceAll(cleaned, "\n", " ")
	trimmed := strings.TrimLeft(cleaned, " \t")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + cleaned
		}
	}
	if cleaned != "" && (cleaned[0] == '\t' || cleaned[0] == '\r') {
		return "'" + cleaned
	}
	return cleaned
}

// Viewer captures the caller's verified identity, membership, and management posture for policy evaluation.
// Viewer 表示调用方经验证的身份、成员资格与管理角色状态，用于统一权限与资格判定。
type Viewer struct {
	Authenticated  bool
	IsActiveMember bool
	IsGlobalAdmin  bool
	IsOrganizer    bool
}

// CanViewActivity decides whether a viewer may read an activity's metadata and scan context.
// CanViewActivity 统一判断调用方是否可查看活动信息与扫码上下文，阻止未授权读取内部或草稿活动。
func CanViewActivity(visibility, status string, v Viewer) bool {
	if v.Authenticated && (v.IsGlobalAdmin || (v.IsOrganizer && v.IsActiveMember)) {
		return true
	}
	if status == StatusDraft {
		return false
	}
	switch visibility {
	case VisibilityPublic:
		return true
	case VisibilityAuthenticated:
		return v.Authenticated
	case VisibilityMember:
		return v.Authenticated && v.IsActiveMember
	default:
		return false
	}
}

// CanParticipate checks ordinary participant eligibility; management authority never grants participation.
// CanParticipate 校验普通参与资格，活动管理权限不会自动等同于活动参与资格。
func CanParticipate(visibility, eligibility string, v Viewer) bool {
	if !v.Authenticated {
		return false
	}
	if visibility == VisibilityMember || eligibility == EligibilityActiveMember {
		return v.IsActiveMember
	}
	return visibility == VisibilityPublic || visibility == VisibilityAuthenticated
}

// VisibilityRank orders visibility from broadest (0) to strictest (2) for narrowing detection.
// VisibilityRank 按开放程度对可见性排序，用于检测活动可见性收窄。
func VisibilityRank(v string) int {
	switch v {
	case VisibilityPublic:
		return 0
	case VisibilityAuthenticated:
		return 1
	case VisibilityMember:
		return 2
	default:
		return 3
	}
}

// CanSeeOnlineURL gates online meeting links strictly after activity visibility is satisfied.
// CanSeeOnlineURL 在满足活动可见性的前提下按策略控制线上入口的返回范围。
func CanSeeOnlineURL(visibility, status, policy string, v Viewer, regStatus *string) bool {
	if !CanViewActivity(visibility, status, v) {
		return false
	}
	if v.Authenticated && (v.IsGlobalAdmin || (v.IsOrganizer && v.IsActiveMember)) {
		return true
	}
	switch policy {
	case OnlineAccessPublic:
		return true
	case OnlineAccessAuthenticated:
		return v.Authenticated
	case OnlineAccessRegistered:
		return v.Authenticated && regStatus != nil && *regStatus == RegRegistered
	default:
		return false
	}
}

// IsRegistrationOpen evaluates server-time registration windows for a published activity.
// IsRegistrationOpen 基于服务端时间判断已发布活动当前是否开放报名。
func IsRegistrationOpen(now time.Time, status string, startsAt, endsAt time.Time, opensAt, closesAt *time.Time) bool {
	if status != StatusPublished {
		return false
	}
	if !now.Before(endsAt) {
		return false
	}
	if opensAt != nil && now.Before(*opensAt) {
		return false
	}
	if closesAt != nil && now.After(*closesAt) {
		return false
	}
	_ = startsAt
	return true
}

// EvaluateRegistrationAccess enforces uniform visibility, lifecycle, time window, and participation rules.
// EvaluateRegistrationAccess 统一校验报名所需的可见性、活动状态、时间窗口与参与资格。
func EvaluateRegistrationAccess(status, visibility, eligibility string, now, startsAt, endsAt time.Time, opensAt, closesAt *time.Time, v Viewer) error {
	if status == StatusDraft {
		return ErrNotFound
	}
	if !v.Authenticated {
		return ErrUnauthenticated
	}
	if !CanParticipate(visibility, eligibility, v) {
		return ErrNotEligible
	}
	if !IsRegistrationOpen(now, status, startsAt, endsAt, opensAt, closesAt) {
		return ErrRegistrationClosed
	}
	return nil
}

// CheckInPolicyInput aggregates the activity, checkpoint, registration, and method facts for check-in validation.
// CheckInPolicyInput 汇总活动、签到节点、报名状态与验证方式，用于统一校验签到资格。
type CheckInPolicyInput struct {
	ActivityStatus      string
	Visibility          string
	Eligibility         string
	AllowQR             bool
	AllowCode           bool
	RequireRegistration bool
	OpensAt             *time.Time
	ClosesAt            *time.Time
	Now                 time.Time
	Viewer              Viewer
	RegistrationStatus  *string
	HasQR               bool
	HasCode             bool
}

// EvaluateCheckInAccess applies identical eligibility, visibility, registration, and window checks across check-in and step-up.
// EvaluateCheckInAccess 在签到提交与 Passkey 证明申请间执行一致的可见性、资格、报名与节点窗口校验。
func EvaluateCheckInAccess(in CheckInPolicyInput) error {
	if in.ActivityStatus == StatusDraft {
		return ErrNotFound
	}
	if !in.Viewer.Authenticated {
		return ErrUnauthenticated
	}
	if !CanViewActivity(in.Visibility, in.ActivityStatus, Viewer{Authenticated: true, IsActiveMember: in.Viewer.IsActiveMember}) {
		return ErrNotFound
	}
	if in.ActivityStatus != StatusPublished {
		return ErrChallengeInvalid
	}
	if !CanParticipate(in.Visibility, in.Eligibility, Viewer{Authenticated: true, IsActiveMember: in.Viewer.IsActiveMember}) {
		return ErrNotEligible
	}
	if in.RequireRegistration && (in.RegistrationStatus == nil || *in.RegistrationStatus != RegRegistered) {
		return ErrNotEligible
	}
	if (in.HasQR && !in.AllowQR) || (in.HasCode && !in.AllowCode) {
		return ErrChallengeInvalid
	}
	if (in.OpensAt != nil && in.Now.Before(*in.OpensAt)) || (in.ClosesAt != nil && in.Now.After(*in.ClosesAt)) {
		return ErrChallengeInvalid
	}
	return nil
}

// PulseStatsInput provides exact database counts for deriving consistent attendance metrics.
// PulseStatsInput 提供数据库精确计数以计算一致的签到统计指标。
type PulseStatsInput struct {
	RequireRegistration bool
	RegisteredCount     int
	EligibleRegistered  int
	CheckedInCount      int
	EligibleCheckedIn   int
	LateCount           int
	RevokedCount        int
	ActivityStatus      string
	SessionStatus       string
	CheckpointClosesAt  *time.Time
	Now                 time.Time
}

// ComputePulseStats computes pending vs. final absence and leaves rate/denominator nil when unbounded.
// ComputePulseStats 区分待签到与最终缺席，在无确定参与分母时将统计比例置为不可用（nil）而非伪造百分比。
func ComputePulseStats(in PulseStatsInput) PulseStats {
	st := PulseStats{
		RegisteredCount: in.RegisteredCount,
		CheckedInCount:  in.CheckedInCount,
		LateCount:       in.LateCount,
		RevokedCount:    in.RevokedCount,
	}
	if !in.RequireRegistration {
		return st
	}
	eligible := in.EligibleRegistered
	st.EligibleCount = &eligible

	unattended := max(0, eligible-in.EligibleCheckedIn)
	concluded := in.ActivityStatus == StatusCompleted ||
		in.ActivityStatus == StatusCancelled ||
		in.ActivityStatus == StatusArchived ||
		in.SessionStatus == PulseClosed ||
		(in.CheckpointClosesAt != nil && in.Now.After(*in.CheckpointClosesAt))

	var pending, absent int
	if concluded {
		absent = unattended
	} else {
		pending = unattended
	}
	st.PendingCount = &pending
	st.AbsentCount = &absent

	if eligible > 0 {
		rate := math.Round((float64(in.EligibleCheckedIn)/float64(eligible))*1000) / 10
		st.AttendanceRate = &rate
	}
	return st
}
