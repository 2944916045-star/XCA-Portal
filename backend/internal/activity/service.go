package activity

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

// Service orchestrates activity and XCA Pulse business workflows strictly through authorization's restricted handles.
// Service 仅通过 authorization 受限事务句柄编排活动与 XCA Pulse 业务，不直接持有数据库连接或原始事务。
type Service struct {
	authz        *authorization.Service
	pulseKey     []byte
	publicOrigin string
	limiter      *pulseLimiter
}

func New(authz *authorization.Service, hmacKey []byte, publicOrigin string) *Service {
	var key []byte
	if len(hmacKey) > 0 {
		key = domain.DerivePulseKey(hmacKey)
	}
	return &Service{
		authz:        authz,
		pulseKey:     key,
		publicOrigin: strings.TrimRight(publicOrigin, "/"),
		limiter:      newPulseLimiter(),
	}
}

func mapAuthzErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, authorization.ErrUnauthenticated):
		return ErrUnauthenticated
	case errors.Is(err, authorization.ErrForbidden):
		return ErrForbidden
	case errors.Is(err, authorization.ErrInvalid):
		return ErrInvalid
	case errors.Is(err, authorization.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, authorization.ErrConflict):
		return ErrConflict
	case errors.Is(err, authorization.ErrStepUp):
		return ErrStepUp
	case errors.Is(err, authorization.ErrUnavailable):
		return ErrUnavailable
	default:
		return err
	}
}

func (s *Service) admitPulse(ctx context.Context, token string, spec pulseAttemptSpec) ([]authorization.PulseRateRule, int, error) {
	if token != "" {
		spec.UserID = s.authz.ResolveActiveSessionUser(ctx, token)
	}
	if retry := s.limiter.AdmitAttempt(spec, time.Now()); retry > 0 {
		return nil, retry, ErrRateLimited
	}
	rules := buildFailureRules(spec)
	if spec.HasChallenge || spec.UserID == "" {
		retry, err := s.authz.CheckPulseFailureBudget(ctx, s.pulseKey, rules)
		if err != nil {
			return nil, 0, ErrUnavailable
		}
		if retry > 0 {
			return nil, retry, ErrRateLimited
		}
	}
	return rules, 0, nil
}

func (s *Service) ListCategories(ctx context.Context) ([]ActivityCategoryPreset, error) {
	var items []ActivityCategoryPreset
	err := s.authz.RunOptionalRead(ctx, "", func(tx authorization.ActivityPublicTx) error {
		var err error
		items, err = tx.ListCategories()
		return err
	})
	return items, mapAuthzErr(err)
}

func (s *Service) SaveCategory(ctx context.Context, token, code string, in ActivityCategoryInput) (ActivityCategoryPreset, error) {
	var preset ActivityCategoryPreset
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		preset, err = tx.SaveCategory(code, in)
		return err
	})
	return preset, mapAuthzErr(err)
}

func (s *Service) ListPublic(ctx context.Context, token string, f PublicFilter) ([]ActivitySummary, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 100 || len(f.Q) > 64 {
		return nil, ErrInvalid
	}
	if f.Category != "" && !ValidCategory(f.Category) {
		return nil, ErrInvalid
	}
	switch f.Scope {
	case "", "all", "upcoming", "ongoing", "past":
	default:
		return nil, ErrInvalid
	}
	switch f.Sort {
	case "", "starts_asc", "starts_desc":
	default:
		return nil, ErrInvalid
	}
	var items []ActivitySummary
	err := s.authz.RunOptionalRead(ctx, token, func(tx authorization.ActivityPublicTx) error {
		var err error
		items, err = tx.ListPublic(f)
		return err
	})
	return items, mapAuthzErr(err)
}

func (s *Service) GetPublicBySlug(ctx context.Context, token, slug string) (ActivityDetail, error) {
	var detail ActivityDetail
	if !ValidSlug(slug) {
		return detail, ErrNotFound
	}
	err := s.authz.RunOptionalRead(ctx, token, func(tx authorization.ActivityPublicTx) error {
		var err error
		detail, err = tx.GetPublicBySlug(slug)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) ListAdmin(ctx context.Context, token string, f AdminFilter) ([]ActivitySummary, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 100 || len(f.Q) > 64 {
		return nil, ErrInvalid
	}
	if f.Status != "" && f.Status != StatusDraft && f.Status != StatusPublished && f.Status != StatusCompleted && f.Status != StatusCancelled && f.Status != StatusArchived {
		return nil, ErrInvalid
	}
	if f.Category != "" && !ValidCategory(f.Category) {
		return nil, ErrInvalid
	}
	var items []ActivitySummary
	err := s.authz.RunMemberRead(ctx, token, func(tx authorization.ActivityMemberReadTx) error {
		var err error
		items, err = tx.ListManageable(f)
		return err
	})
	return items, mapAuthzErr(err)
}

func (s *Service) GetAdminByID(ctx context.Context, token, activityID string) (ActivityDetail, error) {
	var detail ActivityDetail
	id, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return detail, ErrInvalid
	}
	err := s.authz.RunActivityRead(ctx, token, id, authorization.ActivityManage, true, func(tx authorization.ActivityAdminReadTx) error {
		var err error
		detail, err = tx.GetAdminDetail(id)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) Create(ctx context.Context, token string, in ActivityInput) (ActivityDetail, error) {
	var detail ActivityDetail
	if err := ValidateInput(&in, true); err != nil {
		return detail, err
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		detail, err = tx.CreateActivity(in)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) Update(ctx context.Context, token, activityID string, expectedVersion int64, in ActivityInput) (ActivityDetail, error) {
	var detail ActivityDetail
	id, ok := domain.CanonicalUUID(activityID)
	if !ok || expectedVersion < 1 {
		return detail, ErrInvalid
	}
	if err := ValidateInput(&in, false); err != nil {
		return detail, err
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityManage,
		AllowOrganizer: true,
		ActivityID:     id,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		detail, err = tx.UpdateActivity(id, expectedVersion, in)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) Publish(ctx context.Context, token, activityID string, expectedVersion int64) (ActivityDetail, error) {
	var detail ActivityDetail
	id, ok := domain.CanonicalUUID(activityID)
	if !ok || expectedVersion < 1 {
		return detail, ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityPublish,
		AllowOrganizer: true,
		ActivityID:     id,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		detail, err = tx.PublishActivity(id, expectedVersion)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) Complete(ctx context.Context, token, activityID string, expectedVersion int64) (ActivityDetail, error) {
	var detail ActivityDetail
	id, ok := domain.CanonicalUUID(activityID)
	if !ok || expectedVersion < 1 {
		return detail, ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityPublish,
		AllowOrganizer: true,
		ActivityID:     id,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		detail, err = tx.CompleteActivity(id, expectedVersion)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) Cancel(ctx context.Context, token, activityID string, expectedVersion int64, reason, stepUpID string) (ActivityDetail, error) {
	var detail ActivityDetail
	if _, err := BindCancel(activityID, expectedVersion, reason); err != nil {
		return detail, err
	}
	id, _ := domain.CanonicalUUID(activityID)
	trimmedReason, _ := ValidReason(reason)
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityPublish,
		AllowOrganizer: true,
		ActivityID:     id,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		detail, err = tx.CancelActivity(id, expectedVersion, trimmedReason, stepUpID)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) Archive(ctx context.Context, token, activityID string, expectedVersion int64, reason, stepUpID string) (ActivityDetail, error) {
	var detail ActivityDetail
	if _, err := BindArchive(activityID, expectedVersion, reason); err != nil {
		return detail, err
	}
	id, _ := domain.CanonicalUUID(activityID)
	trimmedReason, _ := ValidReason(reason)
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission: authorization.ActivityManage,
		ActivityID: id,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		detail, err = tx.ArchiveActivity(id, expectedVersion, trimmedReason, stepUpID)
		return err
	})
	return detail, mapAuthzErr(err)
}

func (s *Service) AddOrganizer(ctx context.Context, token, activityID, targetUserID, reason, stepUpID string) (Organizer, error) {
	var org Organizer
	if _, err := BindOrganizer("add", activityID, targetUserID, reason); err != nil {
		return org, err
	}
	aid, _ := domain.CanonicalUUID(activityID)
	uid, _ := domain.CanonicalUUID(targetUserID)
	trimmedReason, _ := ValidReason(reason)
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:  authorization.ActivityManage,
		ActivityID:  aid,
		TargetUsers: []string{uid},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		org, err = tx.AddOrganizer(aid, uid, trimmedReason, stepUpID)
		return err
	})
	return org, mapAuthzErr(err)
}

func (s *Service) RevokeOrganizer(ctx context.Context, token, activityID, targetUserID, reason, stepUpID string) error {
	if _, err := BindOrganizer("revoke", activityID, targetUserID, reason); err != nil {
		return err
	}
	aid, _ := domain.CanonicalUUID(activityID)
	uid, _ := domain.CanonicalUUID(targetUserID)
	trimmedReason, _ := ValidReason(reason)
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:  authorization.ActivityManage,
		ActivityID:  aid,
		TargetUsers: []string{uid},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		return tx.RevokeOrganizer(aid, uid, trimmedReason, stepUpID)
	})
	return mapAuthzErr(err)
}

func (s *Service) UpsertCheckpoint(ctx context.Context, token, activityID, checkpointID string, in CheckpointInput) (Checkpoint, error) {
	var cp Checkpoint
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return cp, ErrInvalid
	}
	var cid string
	if checkpointID != "" {
		var cok bool
		if cid, cok = domain.CanonicalUUID(checkpointID); !cok {
			return cp, ErrInvalid
		}
	}
	if err := ValidateCheckpointInput(&in); err != nil {
		return cp, err
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityManage,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		cp, err = tx.UpsertCheckpoint(aid, cid, in)
		return err
	})
	return cp, mapAuthzErr(err)
}

func (s *Service) DeleteCheckpoint(ctx context.Context, token, activityID, checkpointID string) error {
	aid, ok := domain.CanonicalUUID(activityID)
	cid, cok := domain.CanonicalUUID(checkpointID)
	if !ok || !cok {
		return ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityManage,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		return tx.DeleteCheckpoint(aid, cid)
	})
	return mapAuthzErr(err)
}

func (s *Service) Register(ctx context.Context, token, activityID string) (Registration, error) {
	var reg Registration
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return reg, ErrInvalid
	}
	err := s.authz.RunMemberWrite(ctx, token, aid, func(tx authorization.ActivityMemberWriteTx) error {
		var err error
		reg, err = tx.Register(aid)
		return err
	})
	return reg, mapAuthzErr(err)
}

func (s *Service) CancelRegistration(ctx context.Context, token, activityID string) (Registration, error) {
	var reg Registration
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return reg, ErrInvalid
	}
	err := s.authz.RunMemberWrite(ctx, token, aid, func(tx authorization.ActivityMemberWriteTx) error {
		var err error
		reg, err = tx.CancelRegistration(aid)
		return err
	})
	return reg, mapAuthzErr(err)
}

func (s *Service) ListRegistrations(ctx context.Context, token, activityID, statusFilter string) ([]AdminRegistration, error) {
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return nil, ErrInvalid
	}
	if statusFilter != "" && statusFilter != RegRegistered && statusFilter != RegWaitlisted && statusFilter != RegCancelled && statusFilter != RegRejected {
		return nil, ErrInvalid
	}
	var items []AdminRegistration
	err := s.authz.RunActivityRead(ctx, token, aid, authorization.ActivityRegistrationManage, true, func(tx authorization.ActivityAdminReadTx) error {
		var err error
		items, err = tx.ListRegistrations(aid, statusFilter)
		return err
	})
	return items, mapAuthzErr(err)
}

func (s *Service) AdjustRegistration(ctx context.Context, token, activityID, targetUserID, targetStatus, reason string) (AdminRegistration, error) {
	var out AdminRegistration
	aid, ok1 := domain.CanonicalUUID(activityID)
	uid, ok2 := domain.CanonicalUUID(targetUserID)
	trimmedReason, rok := ValidReason(reason)
	if !ok1 || !ok2 || !rok || (targetStatus != RegRegistered && targetStatus != RegWaitlisted && targetStatus != RegCancelled && targetStatus != RegRejected) {
		return out, ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityRegistrationManage,
		AllowOrganizer: true,
		ActivityID:     aid,
		TargetUsers:    []string{uid},
		Reason:         trimmedReason,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		out, err = tx.AdjustRegistration(aid, uid, targetStatus, trimmedReason)
		return err
	})
	return out, mapAuthzErr(err)
}

func (s *Service) OpenPulseSession(ctx context.Context, token, activityID, checkpointID string) (PulseSession, error) {
	var out PulseSession
	aid, ok1 := domain.CanonicalUUID(activityID)
	cid, ok2 := domain.CanonicalUUID(checkpointID)
	if !ok1 || !ok2 {
		return out, ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityAttendanceManage,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		out, err = tx.OpenPulseSession(s.pulseKey, s.publicOrigin, aid, cid)
		return err
	})
	return out, mapAuthzErr(err)
}

func (s *Service) TransitionPulseSession(ctx context.Context, token, activityID, checkpointID, action string) (PulseSession, error) {
	var out PulseSession
	aid, ok1 := domain.CanonicalUUID(activityID)
	cid, ok2 := domain.CanonicalUUID(checkpointID)
	if !ok1 || !ok2 || (action != "pause" && action != "resume" && action != "close") {
		return out, ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityAttendanceManage,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		out, err = tx.TransitionPulseSession(s.pulseKey, s.publicOrigin, aid, cid, action)
		return err
	})
	return out, mapAuthzErr(err)
}

func (s *Service) GetPulseConsole(ctx context.Context, token, activityID, checkpointID string) (PulseConsoleState, error) {
	var state PulseConsoleState
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return state, ErrInvalid
	}
	cid := ""
	if checkpointID != "" {
		var cok bool
		if cid, cok = domain.CanonicalUUID(checkpointID); !cok {
			return state, ErrInvalid
		}
	}
	err := s.authz.RunActivityRead(ctx, token, aid, authorization.ActivityAttendanceManage, true, func(tx authorization.ActivityAdminReadTx) error {
		var err error
		state, err = tx.LoadPulseConsole(s.pulseKey, s.publicOrigin, aid, cid)
		return err
	})
	return state, mapAuthzErr(err)
}

func (s *Service) RotateProjectionToken(ctx context.Context, token, activityID string) (ProjectionTokenIssued, error) {
	var issued ProjectionTokenIssued
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return issued, ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityAttendanceManage,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		issued, err = tx.RotateProjectionToken(aid, DefaultProjectionTokenTTL)
		return err
	})
	return issued, mapAuthzErr(err)
}

func (s *Service) RevokeProjectionToken(ctx context.Context, token, activityID string) error {
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return ErrInvalid
	}
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityAttendanceManage,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		return tx.RevokeProjectionToken(aid)
	})
	return mapAuthzErr(err)
}

func (s *Service) GetPulseDisplay(ctx context.Context, sessionToken, displayToken, activityRef, checkpointID string) (PulseDisplayState, error) {
	var out PulseDisplayState
	cid := ""
	if checkpointID != "" {
		var cok bool
		if cid, cok = domain.CanonicalUUID(checkpointID); !cok {
			return out, ErrInvalid
		}
	}
	if displayToken != "" {
		ref, isUUID := domain.CanonicalUUID(activityRef)
		if !isUUID {
			if !ValidSlug(activityRef) {
				return out, ErrInvalid
			}
			ref = activityRef
		}
		err := s.authz.RunProjectionRead(ctx, func(tx authorization.ActivityProjectionTx) error {
			var err error
			out, err = tx.LookupProjectionDisplay(s.pulseKey, s.publicOrigin, displayToken, ref, cid)
			return err
		})
		return out, mapAuthzErr(err)
	}
	aid, ok := domain.CanonicalUUID(activityRef)
	if !ok {
		return out, ErrInvalid
	}
	err := s.authz.RunActivityRead(ctx, sessionToken, aid, authorization.ActivityAttendanceManage, true, func(tx authorization.ActivityAdminReadTx) error {
		var err error
		out, err = tx.LoadPulseDisplay(s.pulseKey, s.publicOrigin, aid, cid)
		return err
	})
	return out, mapAuthzErr(err)
}

// ResolveScanContext enforces unified challenge throttling and strict visibility before returning read-only check-in context.
// ResolveScanContext 执行统一挑战限流与活动可见性校验后，只读返回签到上下文。
func (s *Service) ResolveScanContext(ctx context.Context, token string, ip netip.Addr, slug, checkpointID, qrToken, code string) (PulseScanContext, int, error) {
	var out PulseScanContext
	hasChallenge := qrToken != "" || code != ""
	rules, retry, err := s.admitPulse(ctx, token, pulseAttemptSpec{
		ActivityRef:  strings.ToLower(strings.TrimSpace(slug)),
		CheckpointID: checkpointID,
		IP:           ip,
		HasChallenge: hasChallenge,
		IsCode:       code != "",
	})
	if err != nil {
		return out, retry, err
	}
	if !ValidSlug(slug) {
		if hasChallenge {
			s.authz.RecordPulseFailure(ctx, s.pulseKey, rules)
		}
		return out, 0, ErrNotFound
	}
	cid := ""
	if checkpointID != "" {
		var ok bool
		if cid, ok = domain.CanonicalUUID(checkpointID); !ok {
			if hasChallenge {
				s.authz.RecordPulseFailure(ctx, s.pulseKey, rules)
			}
			return out, 0, ErrInvalid
		}
	}
	var challengeFailed bool
	err = s.authz.RunOptionalRead(ctx, token, func(tx authorization.ActivityPublicTx) error {
		var err error
		out, challengeFailed, err = tx.ResolveScanContext(s.pulseKey, slug, cid, qrToken, code)
		return err
	})
	if challengeFailed {
		s.authz.RecordPulseFailure(ctx, s.pulseKey, rules)
	}
	return out, 0, mapAuthzErr(err)
}

// CheckIn validates rate budgets and performs single-transaction eligibility, challenge, and Passkey check-in.
// CheckIn 执行统一限流并在单事务内完成资格、挑战与 Passkey 绑定核验及唯一签到写入。
func (s *Service) CheckIn(ctx context.Context, token string, ip netip.Addr, req CheckInRequest) (ActivityPass, int, error) {
	var pass ActivityPass
	aid, ok1 := domain.CanonicalUUID(req.ActivityID)
	cid, ok2 := domain.CanonicalUUID(req.CheckpointID)
	rules, retry, limitErr := s.admitPulse(ctx, token, pulseAttemptSpec{
		ActivityRef:  aid,
		CheckpointID: cid,
		IP:           ip,
		HasChallenge: true,
		IsCode:       req.Code != "",
	})
	if limitErr != nil {
		return pass, retry, limitErr
	}
	if !ok1 || !ok2 || (req.QRToken == "" && req.Code == "") || (req.QRToken != "" && req.Code != "") {
		s.authz.RecordPulseFailure(ctx, s.pulseKey, rules)
		return pass, 0, ErrInvalid
	}
	req.ActivityID = aid
	req.CheckpointID = cid
	var challengeFailed bool
	err := s.authz.RunMemberWrite(ctx, token, aid, func(tx authorization.ActivityMemberWriteTx) error {
		var err error
		pass, challengeFailed, err = tx.CheckIn(s.pulseKey, s.publicOrigin, req)
		return err
	})
	if challengeFailed {
		s.authz.RecordPulseFailure(ctx, s.pulseKey, rules)
	}
	return pass, 0, mapAuthzErr(err)
}

func (s *Service) ManualCheckIn(ctx context.Context, token, activityID, checkpointID, targetUserID string, isLate bool, reason, stepUpID string) (AttendanceRecord, error) {
	var rec AttendanceRecord
	if _, err := BindAttendanceOverride("manual", activityID, checkpointID, targetUserID, &isLate, reason); err != nil {
		return rec, err
	}
	aid, _ := domain.CanonicalUUID(activityID)
	cid, _ := domain.CanonicalUUID(checkpointID)
	uid, _ := domain.CanonicalUUID(targetUserID)
	trimmedReason, _ := ValidReason(reason)
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityAttendanceManage,
		AllowOrganizer: true,
		ActivityID:     aid,
		TargetUsers:    []string{uid},
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		rec, err = tx.ManualCheckIn(aid, cid, uid, isLate, trimmedReason, stepUpID)
		return err
	})
	return rec, mapAuthzErr(err)
}

func (s *Service) RevokeAttendance(ctx context.Context, token, activityID, attendanceID, reason, stepUpID string) (AttendanceRecord, error) {
	var rec AttendanceRecord
	if _, err := BindAttendanceOverride("revoke", activityID, "", attendanceID, nil, reason); err != nil {
		return rec, err
	}
	aid, _ := domain.CanonicalUUID(activityID)
	attID, _ := domain.CanonicalUUID(attendanceID)
	trimmedReason, _ := ValidReason(reason)
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     authorization.ActivityAttendanceManage,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		rec, err = tx.RevokeAttendance(aid, attID, trimmedReason, stepUpID)
		return err
	})
	return rec, mapAuthzErr(err)
}

func (s *Service) GetActivityPass(ctx context.Context, token, activityID string) (ActivityPass, error) {
	var pass ActivityPass
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok {
		return pass, ErrInvalid
	}
	err := s.authz.RunMemberRead(ctx, token, func(tx authorization.ActivityMemberReadTx) error {
		var err error
		pass, err = tx.GetActivityPass(aid)
		return err
	})
	return pass, mapAuthzErr(err)
}

func (s *Service) GetPassport(ctx context.Context, token string) (PassportSummary, error) {
	var summary PassportSummary
	err := s.authz.RunMemberRead(ctx, token, func(tx authorization.ActivityMemberReadTx) error {
		var err error
		summary, err = tx.GetPassport()
		return err
	})
	return summary, mapAuthzErr(err)
}

func (s *Service) ExportCSV(ctx context.Context, token, activityID, kind string) (string, []byte, error) {
	aid, ok := domain.CanonicalUUID(activityID)
	if !ok || (kind != "registrations" && kind != "attendance" && kind != "summary") {
		return "", nil, ErrInvalid
	}
	perm := authorization.ActivityRegistrationManage
	if kind == "attendance" {
		perm = authorization.ActivityAttendanceManage
	}
	var filename string
	var data []byte
	err := s.authz.RunActivityWrite(ctx, token, authorization.ActivityWriteSpec{
		Permission:     perm,
		AllowOrganizer: true,
		ActivityID:     aid,
	}, func(tx authorization.ActivityAdminWriteTx) error {
		var err error
		filename, data, err = tx.ExportCSV(aid, kind)
		return err
	})
	return filename, data, mapAuthzErr(err)
}

func (s *Service) ListAudit(ctx context.Context, token string, f AuditFilter) (AuditPage, error) {
	var page AuditPage
	if f.Limit <= 0 {
		f.Limit = 50
	}
	if f.Limit > 100 {
		return page, ErrInvalid
	}
	aid := ""
	if f.ActivityID != "" {
		var ok bool
		if aid, ok = domain.CanonicalUUID(f.ActivityID); !ok {
			return page, ErrInvalid
		}
	}
	allowOrg := aid != ""
	err := s.authz.RunActivityRead(ctx, token, aid, authorization.ActivityAuditRead, allowOrg, func(tx authorization.ActivityAdminReadTx) error {
		var err error
		page, err = tx.ListAudit(aid, f.Operation, f.Limit)
		return err
	})
	return page, mapAuthzErr(err)
}

// CheckStepUpIntent validates authority and returns the bound 64-hex target digest for step-up ceremonies.
// CheckStepUpIntent 核验操作权限或统一限流下的签到挑战并返回用于二次认证的目标绑定摘要。
func (s *Service) CheckStepUpIntent(ctx context.Context, token string, ip netip.Addr, intent StepUpIntent) (string, int, error) {
	if intent.Purpose != "activity_attendance_override" && intent.IsLate != nil {
		return "", 0, ErrInvalid
	}
	switch intent.Purpose {
	case "activity_cancel":
		binding, err := BindCancel(intent.ActivityID, intent.Version, intent.Reason)
		if err != nil {
			return "", 0, err
		}
		if _, err := s.authz.CheckActivityAccess(ctx, token, intent.ActivityID, authorization.ActivityPublish, true); err != nil {
			return "", 0, mapAuthzErr(err)
		}
		return binding, 0, nil
	case "activity_archive":
		binding, err := BindArchive(intent.ActivityID, intent.Version, intent.Reason)
		if err != nil {
			return "", 0, err
		}
		if _, err := s.authz.CheckActivityAccess(ctx, token, intent.ActivityID, authorization.ActivityManage, false); err != nil {
			return "", 0, mapAuthzErr(err)
		}
		return binding, 0, nil
	case "activity_organizer":
		binding, err := BindOrganizer(intent.Action, intent.ActivityID, intent.UserID, intent.Reason)
		if err != nil {
			return "", 0, err
		}
		if _, err := s.authz.CheckActivityAccess(ctx, token, intent.ActivityID, authorization.ActivityManage, false); err != nil {
			return "", 0, mapAuthzErr(err)
		}
		return binding, 0, nil
	case "activity_attendance_override":
		target := intent.UserID
		if intent.Action == "revoke" {
			target = intent.AttendanceID
		}
		binding, err := BindAttendanceOverride(intent.Action, intent.ActivityID, intent.CheckpointID, target, intent.IsLate, intent.Reason)
		if err != nil {
			return "", 0, err
		}
		if _, err := s.authz.CheckActivityAccess(ctx, token, intent.ActivityID, authorization.ActivityAttendanceManage, true); err != nil {
			return "", 0, mapAuthzErr(err)
		}
		return binding, 0, nil
	case "activity_checkin":
		aid, ok1 := domain.CanonicalUUID(intent.ActivityID)
		cid, ok2 := domain.CanonicalUUID(intent.CheckpointID)
		rules, retry, limitErr := s.admitPulse(ctx, token, pulseAttemptSpec{
			ActivityRef:  aid,
			CheckpointID: cid,
			IP:           ip,
			HasChallenge: true,
			IsCode:       intent.Code != "",
		})
		if limitErr != nil {
			return "", retry, limitErr
		}
		if !ok1 || !ok2 || (intent.QRToken == "" && intent.Code == "") || (intent.QRToken != "" && intent.Code != "") {
			s.authz.RecordPulseFailure(ctx, s.pulseKey, rules)
			return "", 0, ErrInvalid
		}
		var chID string
		var challengeFailed bool
		err := s.authz.RunMemberWrite(ctx, token, aid, func(tx authorization.ActivityMemberWriteTx) error {
			var err error
			chID, challengeFailed, err = tx.ResolveCheckInChallenge(s.pulseKey, s.publicOrigin, aid, cid, intent.QRToken, intent.Code)
			return err
		})
		if challengeFailed {
			s.authz.RecordPulseFailure(ctx, s.pulseKey, rules)
		}
		if err != nil {
			return "", 0, mapAuthzErr(err)
		}
		binding, err := BindPulseCheckIn(aid, cid, chID)
		return binding, 0, err
	default:
		return "", 0, ErrInvalid
	}
}
