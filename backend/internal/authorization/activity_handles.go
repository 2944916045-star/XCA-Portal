package authorization

import (
	"context"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization/internal/activitysql"
	"github.com/jackc/pgx/v5"
)

// ActivityPublicTx exposes strictly read-only public and optional-auth activity queries.
// ActivityPublicTx 仅暴露公开及可选登录态下的受限活动只读操作。
type ActivityPublicTx interface {
	ListCategories() ([]domain.ActivityCategoryPreset, error)
	ListPublic(f domain.PublicFilter) ([]domain.ActivitySummary, error)
	GetPublicBySlug(slug string) (domain.ActivityDetail, error)
	ResolveScanContext(pulseKey []byte, slug, checkpointID, qrToken, code string) (domain.PulseScanContext, bool, error)
}

// ActivityProjectionTx exposes strictly read-only projection display lookup bound to a display token.
// ActivityProjectionTx 仅暴露与投影显示令牌绑定的只读投影查询。
type ActivityProjectionTx interface {
	LookupProjectionDisplay(pulseKey []byte, publicOrigin, displayToken, activityID, checkpointID string) (domain.PulseDisplayState, error)
}

// ActivityMemberReadTx exposes authenticated self-service reads bound to the caller's account.
// ActivityMemberReadTx 暴露绑定至当前登录账户的个人档案、凭证及可管理活动列表读取。
type ActivityMemberReadTx interface {
	ListManageable(f domain.AdminFilter) ([]domain.ActivitySummary, error)
	GetPassport() (domain.PassportSummary, error)
	GetActivityPass(activityID string) (domain.ActivityPass, error)
}

// ActivityMemberWriteTx exposes participant self-service writes strictly bound to the caller and activity.
// ActivityMemberWriteTx 暴露严格绑定至当前账户与单个活动的报名、取消及签到写入操作。
type ActivityMemberWriteTx interface {
	Register(activityID string) (domain.Registration, error)
	CancelRegistration(activityID string) (domain.Registration, error)
	ResolveCheckInChallenge(pulseKey []byte, publicOrigin, activityID, checkpointID, qrToken, code string) (string, bool, error)
	CheckIn(pulseKey []byte, publicOrigin string, req domain.CheckInRequest) (domain.ActivityPass, bool, error)
}

// ActivityAdminReadTx exposes authorized activity management reads bound to the checked permission and activity.
// ActivityAdminReadTx 暴露受本次核验权限与活动范围约束的管理端只读操作。
type ActivityAdminReadTx interface {
	GetAdminDetail(activityID string) (domain.ActivityDetail, error)
	ListRegistrations(activityID, statusFilter string) ([]domain.AdminRegistration, error)
	LoadPulseConsole(pulseKey []byte, publicOrigin, activityID, checkpointID string) (domain.PulseConsoleState, error)
	LoadPulseDisplay(pulseKey []byte, publicOrigin, activityID, checkpointID string) (domain.PulseDisplayState, error)
	ListAudit(activityID, operation string, limit int) (domain.AuditPage, error)
}

// ActivityAdminWriteTx exposes authorized activity management writes bound to the checked permission, activity, and target users.
// High-risk operations enforce target-bound step-up verification directly inside the handle boundary.
// ActivityAdminWriteTx 暴露受本次核验权限、活动资源与目标账户约束的管理端写入操作，高风险操作在句柄边界内强制校验目标绑定二次认证。
type ActivityAdminWriteTx interface {
	SaveCategory(code string, in domain.ActivityCategoryInput) (domain.ActivityCategoryPreset, error)
	CreateActivity(in domain.ActivityInput) (domain.ActivityDetail, error)
	UpdateActivity(activityID string, expectedVersion int64, in domain.ActivityInput) (domain.ActivityDetail, error)
	PublishActivity(activityID string, expectedVersion int64) (domain.ActivityDetail, error)
	CompleteActivity(activityID string, expectedVersion int64) (domain.ActivityDetail, error)
	CancelActivity(activityID string, expectedVersion int64, reason, proof string) (domain.ActivityDetail, error)
	ArchiveActivity(activityID string, expectedVersion int64, reason, proof string) (domain.ActivityDetail, error)
	AddOrganizer(activityID, targetUserID, reason, proof string) (domain.Organizer, error)
	RevokeOrganizer(activityID, targetUserID, reason, proof string) error
	UpsertCheckpoint(activityID, checkpointID string, in domain.CheckpointInput) (domain.Checkpoint, error)
	DeleteCheckpoint(activityID, checkpointID string) error
	AdjustRegistration(activityID, targetUserID, targetStatus, reason string) (domain.AdminRegistration, error)
	OpenPulseSession(pulseKey []byte, publicOrigin, activityID, checkpointID string) (domain.PulseSession, error)
	TransitionPulseSession(pulseKey []byte, publicOrigin, activityID, checkpointID, action string) (domain.PulseSession, error)
	RotateProjectionToken(activityID string, ttl time.Duration) (domain.ProjectionTokenIssued, error)
	RevokeProjectionToken(activityID string) error
	ManualCheckIn(activityID, checkpointID, targetUserID string, isLate bool, reason, proof string) (domain.AttendanceRecord, error)
	RevokeAttendance(activityID, attendanceID, reason, proof string) (domain.AttendanceRecord, error)
	ExportCSV(activityID, kind string) (string, []byte, error)
}

type activityPublicRead struct{ lease *activityLease }
type activityProjectionRead struct{ lease *activityLease }
type activityMemberRead struct{ lease *activityLease }
type activityMemberWrite struct{ lease *activityLease }
type activityAdminRead struct{ lease *activityLease }
type activityAdminWrite struct{ lease *activityLease }

func (h activityPublicRead) ListCategories() ([]domain.ActivityCategoryPreset, error) {
	var out []domain.ActivityCategoryPreset
	err := h.lease.runPublic(func(ctx context.Context, tx pgx.Tx, _ domain.Viewer, _ *string) error {
		var err error
		out, err = activitysql.ListCategories(ctx, tx)
		return err
	})
	return out, err
}

func (h activityPublicRead) ListPublic(f domain.PublicFilter) ([]domain.ActivitySummary, error) {
	var out []domain.ActivitySummary
	err := h.lease.runPublic(func(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, uid *string) error {
		var err error
		out, err = activitysql.ListPublic(ctx, tx, viewer, uid, f)
		return err
	})
	return out, err
}

func (h activityPublicRead) GetPublicBySlug(slug string) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runPublic(func(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, uid *string) error {
		var err error
		out, err = activitysql.LoadDetail(ctx, tx, "a.slug = $1", slug, viewer, uid, false)
		return err
	})
	return out, err
}

func (h activityPublicRead) ResolveScanContext(pulseKey []byte, slug, checkpointID, qrToken, code string) (domain.PulseScanContext, bool, error) {
	var out domain.PulseScanContext
	var failed bool
	err := h.lease.runPublic(func(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, uid *string) error {
		var err error
		out, failed, err = activitysql.ResolveScanContext(ctx, tx, pulseKey, viewer, uid, slug, checkpointID, qrToken, code)
		return err
	})
	return out, failed, err
}

func (h activityProjectionRead) LookupProjectionDisplay(pulseKey []byte, publicOrigin, displayToken, activityID, checkpointID string) (domain.PulseDisplayState, error) {
	var out domain.PulseDisplayState
	err := h.lease.runPublic(func(ctx context.Context, tx pgx.Tx, _ domain.Viewer, _ *string) error {
		var err error
		out, err = activitysql.LookupProjectionDisplay(ctx, tx, pulseKey, publicOrigin, displayToken, activityID, checkpointID)
		return err
	})
	return out, err
}

func (h activityMemberRead) ListManageable(f domain.AdminFilter) ([]domain.ActivitySummary, error) {
	var out []domain.ActivitySummary
	err := h.lease.runMember(false, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.ListManageable(ctx, tx, p.UserID, p.IsGlobalAdmin, p.IsActiveMember, f)
		return err
	})
	return out, err
}

func (h activityMemberRead) GetPassport() (domain.PassportSummary, error) {
	var out domain.PassportSummary
	err := h.lease.runMember(false, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.GetPassport(ctx, tx, p.UserID)
		return err
	})
	return out, err
}

func (h activityMemberRead) GetActivityPass(activityID string) (domain.ActivityPass, error) {
	var out domain.ActivityPass
	err := h.lease.runMember(false, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.GetActivityPass(ctx, tx, activityID, p.UserID)
		return err
	})
	return out, err
}

func (h activityMemberWrite) Register(activityID string) (domain.Registration, error) {
	var out domain.Registration
	err := h.lease.runMember(true, activityID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.Register(ctx, tx, p.viewer(), p.UserID, activityID)
		return err
	})
	return out, err
}

func (h activityMemberWrite) CancelRegistration(activityID string) (domain.Registration, error) {
	var out domain.Registration
	err := h.lease.runMember(true, activityID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.CancelRegistration(ctx, tx, p.UserID, activityID)
		return err
	})
	return out, err
}

func (h activityMemberWrite) ResolveCheckInChallenge(pulseKey []byte, publicOrigin, activityID, checkpointID, qrToken, code string) (string, bool, error) {
	var id string
	var failed bool
	err := h.lease.runMember(true, activityID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		id, failed, err = activitysql.ResolveCheckInChallenge(ctx, tx, pulseKey, publicOrigin, p.viewer(), p.UserID, activityID, checkpointID, qrToken, code)
		return err
	})
	return id, failed, err
}

func (h activityMemberWrite) CheckIn(pulseKey []byte, publicOrigin string, req domain.CheckInRequest) (domain.ActivityPass, bool, error) {
	var pass domain.ActivityPass
	var failed bool
	err := h.lease.runMember(true, req.ActivityID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		pass, failed, err = activitysql.ExecuteCheckIn(ctx, tx, pulseKey, publicOrigin, p.viewer(), p.UserID, req, h.lease.confirmStepUp)
		return err
	})
	return pass, failed, err
}

func (h activityAdminRead) GetAdminDetail(activityID string) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runAdmin(false, false, ActivityManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		uid := p.UserID
		var err error
		out, err = activitysql.LoadDetail(ctx, tx, "a.id = $1::uuid", activityID, p.viewer(), &uid, true)
		return err
	})
	return out, err
}

func (h activityAdminRead) ListRegistrations(activityID, statusFilter string) ([]domain.AdminRegistration, error) {
	var out []domain.AdminRegistration
	err := h.lease.runAdmin(false, false, ActivityRegistrationManage, activityID, "", func(ctx context.Context, tx pgx.Tx, _ ActivityPrincipal) error {
		var err error
		out, err = activitysql.ListRegistrations(ctx, tx, activityID, statusFilter)
		return err
	})
	return out, err
}

func (h activityAdminRead) LoadPulseConsole(pulseKey []byte, publicOrigin, activityID, checkpointID string) (domain.PulseConsoleState, error) {
	var out domain.PulseConsoleState
	err := h.lease.runAdmin(false, false, ActivityAttendanceManage, activityID, "", func(ctx context.Context, tx pgx.Tx, _ ActivityPrincipal) error {
		var err error
		out, err = activitysql.LoadPulseConsole(ctx, tx, pulseKey, publicOrigin, activityID, checkpointID)
		return err
	})
	return out, err
}

func (h activityAdminRead) LoadPulseDisplay(pulseKey []byte, publicOrigin, activityID, checkpointID string) (domain.PulseDisplayState, error) {
	var out domain.PulseDisplayState
	err := h.lease.runAdmin(false, false, ActivityAttendanceManage, activityID, "", func(ctx context.Context, tx pgx.Tx, _ ActivityPrincipal) error {
		var err error
		out, err = activitysql.LoadPulseDisplay(ctx, tx, pulseKey, publicOrigin, activityID, checkpointID)
		return err
	})
	return out, err
}

func (h activityAdminRead) ListAudit(activityID, operation string, limit int) (domain.AuditPage, error) {
	var out domain.AuditPage
	err := h.lease.runAdmin(false, false, ActivityAuditRead, activityID, "", func(ctx context.Context, tx pgx.Tx, _ ActivityPrincipal) error {
		var err error
		out, err = activitysql.ListAudit(ctx, tx, activityID, operation, limit)
		return err
	})
	return out, err
}

func (h activityAdminWrite) SaveCategory(code string, in domain.ActivityCategoryInput) (domain.ActivityCategoryPreset, error) {
	var out domain.ActivityCategoryPreset
	err := h.lease.runAdmin(true, true, ActivityManage, "", "", func(ctx context.Context, tx pgx.Tx, _ ActivityPrincipal) error {
		if code != "" && !domain.ValidCategory(code) {
			return domain.ErrInvalid
		}
		if err := in.Validate(); err != nil {
			return err
		}
		var err error
		out, err = activitysql.SaveCategory(ctx, tx, code, in)
		return err
	})
	return out, err
}

func (h activityAdminWrite) CreateActivity(in domain.ActivityInput) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runAdmin(true, true, ActivityManage, "", "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.CreateActivity(ctx, tx, p.viewer(), p.UserID, in)
		return err
	})
	return out, err
}

func (h activityAdminWrite) UpdateActivity(activityID string, expectedVersion int64, in domain.ActivityInput) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runAdmin(true, false, ActivityManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.UpdateActivity(ctx, tx, p.viewer(), p.UserID, activityID, expectedVersion, in)
		return err
	})
	return out, err
}

func (h activityAdminWrite) PublishActivity(activityID string, expectedVersion int64) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runAdmin(true, false, ActivityPublish, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.PublishActivity(ctx, tx, p.viewer(), p.UserID, activityID, expectedVersion)
		return err
	})
	return out, err
}

func (h activityAdminWrite) CompleteActivity(activityID string, expectedVersion int64) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runAdmin(true, false, ActivityPublish, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.CompleteActivity(ctx, tx, p.viewer(), p.UserID, activityID, expectedVersion)
		return err
	})
	return out, err
}

func (h activityAdminWrite) CancelActivity(activityID string, expectedVersion int64, reason, proof string) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runAdmin(true, false, ActivityPublish, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		binding, err := domain.BindCancel(activityID, expectedVersion, reason)
		if err != nil {
			return err
		}
		if err := h.lease.confirmBound(proof, "activity_cancel", binding, reason); err != nil {
			return err
		}
		out, err = activitysql.CancelActivity(ctx, tx, p.viewer(), p.UserID, activityID, expectedVersion)
		return err
	})
	return out, err
}

func (h activityAdminWrite) ArchiveActivity(activityID string, expectedVersion int64, reason, proof string) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	err := h.lease.runAdmin(true, true, ActivityManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		binding, err := domain.BindArchive(activityID, expectedVersion, reason)
		if err != nil {
			return err
		}
		if err := h.lease.confirmBound(proof, "activity_archive", binding, reason); err != nil {
			return err
		}
		out, err = activitysql.ArchiveActivity(ctx, tx, p.viewer(), p.UserID, activityID, expectedVersion)
		return err
	})
	return out, err
}

func (h activityAdminWrite) AddOrganizer(activityID, targetUserID, reason, proof string) (domain.Organizer, error) {
	var out domain.Organizer
	err := h.lease.runAdmin(true, true, ActivityManage, activityID, targetUserID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		binding, err := domain.BindOrganizer("add", activityID, targetUserID, reason)
		if err != nil {
			return err
		}
		if err := h.lease.confirmBound(proof, "activity_organizer", binding, reason); err != nil {
			return err
		}
		out, err = activitysql.AddOrganizer(ctx, tx, p.UserID, activityID, targetUserID)
		return err
	})
	return out, err
}

func (h activityAdminWrite) RevokeOrganizer(activityID, targetUserID, reason, proof string) error {
	return h.lease.runAdmin(true, true, ActivityManage, activityID, targetUserID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		binding, err := domain.BindOrganizer("revoke", activityID, targetUserID, reason)
		if err != nil {
			return err
		}
		trimmed, ok := domain.ValidReason(reason)
		if !ok {
			return ErrInvalid
		}
		if err := h.lease.confirmBound(proof, "activity_organizer", binding, trimmed); err != nil {
			return err
		}
		return activitysql.RevokeOrganizer(ctx, tx, p.UserID, activityID, targetUserID, trimmed)
	})
}

func (h activityAdminWrite) UpsertCheckpoint(activityID, checkpointID string, in domain.CheckpointInput) (domain.Checkpoint, error) {
	var out domain.Checkpoint
	err := h.lease.runAdmin(true, false, ActivityManage, activityID, "", func(ctx context.Context, tx pgx.Tx, _ ActivityPrincipal) error {
		var err error
		out, err = activitysql.UpsertCheckpoint(ctx, tx, activityID, checkpointID, in)
		return err
	})
	return out, err
}

func (h activityAdminWrite) DeleteCheckpoint(activityID, checkpointID string) error {
	return h.lease.runAdmin(true, false, ActivityManage, activityID, "", func(ctx context.Context, tx pgx.Tx, _ ActivityPrincipal) error {
		return activitysql.DeleteCheckpoint(ctx, tx, activityID, checkpointID)
	})
}

func (h activityAdminWrite) AdjustRegistration(activityID, targetUserID, targetStatus, reason string) (domain.AdminRegistration, error) {
	var out domain.AdminRegistration
	err := h.lease.runAdmin(true, false, ActivityRegistrationManage, activityID, targetUserID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.AdjustRegistration(ctx, tx, p.UserID, activityID, targetUserID, targetStatus, reason)
		return err
	})
	return out, err
}

func (h activityAdminWrite) OpenPulseSession(pulseKey []byte, publicOrigin, activityID, checkpointID string) (domain.PulseSession, error) {
	var out domain.PulseSession
	err := h.lease.runAdmin(true, false, ActivityAttendanceManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.OpenPulseSession(ctx, tx, pulseKey, publicOrigin, p.UserID, activityID, checkpointID)
		return err
	})
	return out, err
}

func (h activityAdminWrite) TransitionPulseSession(pulseKey []byte, publicOrigin, activityID, checkpointID, action string) (domain.PulseSession, error) {
	var out domain.PulseSession
	err := h.lease.runAdmin(true, false, ActivityAttendanceManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.TransitionPulseSession(ctx, tx, pulseKey, publicOrigin, p.UserID, activityID, checkpointID, action)
		return err
	})
	return out, err
}

func (h activityAdminWrite) RotateProjectionToken(activityID string, ttl time.Duration) (domain.ProjectionTokenIssued, error) {
	var out domain.ProjectionTokenIssued
	err := h.lease.runAdmin(true, false, ActivityAttendanceManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		out, err = activitysql.RotateProjectionToken(ctx, tx, p.UserID, activityID, ttl)
		return err
	})
	return out, err
}

func (h activityAdminWrite) RevokeProjectionToken(activityID string) error {
	return h.lease.runAdmin(true, false, ActivityAttendanceManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		return activitysql.RevokeProjectionToken(ctx, tx, p.UserID, activityID)
	})
}

func (h activityAdminWrite) ManualCheckIn(activityID, checkpointID, targetUserID string, isLate bool, reason, proof string) (domain.AttendanceRecord, error) {
	var out domain.AttendanceRecord
	err := h.lease.runAdmin(true, false, ActivityAttendanceManage, activityID, targetUserID, func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		binding, err := domain.BindAttendanceOverride("manual", activityID, checkpointID, targetUserID, &isLate, reason)
		if err != nil {
			return err
		}
		trimmed, ok := domain.ValidReason(reason)
		if !ok {
			return ErrInvalid
		}
		if err := h.lease.confirmBound(proof, "activity_attendance_override", binding, trimmed); err != nil {
			return err
		}
		out, err = activitysql.ManualCheckIn(ctx, tx, p.UserID, activityID, checkpointID, targetUserID, isLate, trimmed)
		return err
	})
	return out, err
}

func (h activityAdminWrite) RevokeAttendance(activityID, attendanceID, reason, proof string) (domain.AttendanceRecord, error) {
	var out domain.AttendanceRecord
	err := h.lease.runAdmin(true, false, ActivityAttendanceManage, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		binding, err := domain.BindAttendanceOverride("revoke", activityID, "", attendanceID, nil, reason)
		if err != nil {
			return err
		}
		trimmed, ok := domain.ValidReason(reason)
		if !ok {
			return ErrInvalid
		}
		if err := h.lease.confirmBound(proof, "activity_attendance_override", binding, trimmed); err != nil {
			return err
		}
		out, err = activitysql.RevokeAttendance(ctx, tx, p.UserID, activityID, attendanceID, trimmed)
		return err
	})
	return out, err
}

func (h activityAdminWrite) ExportCSV(activityID, kind string) (string, []byte, error) {
	var filename string
	var data []byte
	need := ActivityRegistrationManage
	if kind == "attendance" {
		need = ActivityAttendanceManage
	}
	err := h.lease.runAdmin(true, false, need, activityID, "", func(ctx context.Context, tx pgx.Tx, p ActivityPrincipal) error {
		var err error
		filename, data, err = activitysql.ExportCSV(ctx, tx, p.UserID, activityID, kind)
		return err
	})
	return filename, data, err
}
