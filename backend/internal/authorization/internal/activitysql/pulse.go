package activitysql

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/jackc/pgx/v5"
)

type pulseSessionRow struct {
	crypto   domain.PulseSessionCrypto
	openedAt time.Time
	pausedAt *time.Time
	closedAt *time.Time
}

func (r pulseSessionRow) public() *domain.PulseSession {
	return &domain.PulseSession{
		ID:              r.crypto.ID,
		ActivityID:      r.crypto.ActivityID,
		CheckpointID:    r.crypto.CheckpointID,
		Status:          r.crypto.Status,
		RotationSeconds: r.crypto.RotationSeconds,
		GraceSeconds:    r.crypto.GraceSeconds,
		OpenedAt:        r.openedAt,
		PausedAt:        r.pausedAt,
		ClosedAt:        r.closedAt,
	}
}

func CloseActivityPulseSessions(ctx context.Context, tx pgx.Tx, activityID, actorID string) error {
	if _, err := tx.Exec(ctx, `UPDATE activity_checkin_challenges SET revoked_at = clock_timestamp()
		WHERE activity_id = $1 AND revoked_at IS NULL`, activityID); err != nil {
		return domain.ErrUnavailable
	}
	if _, err := tx.Exec(ctx, `UPDATE activity_checkin_sessions SET
		status = 'closed', closed_by = $2, closed_at = clock_timestamp(), updated_at = clock_timestamp(),
		resume_generation = resume_generation + 1
	WHERE activity_id = $1 AND status IN ('open', 'paused')`, activityID, actorID); err != nil {
		return domain.ErrUnavailable
	}
	return nil
}

func ensureChallengeSlot(ctx context.Context, tx pgx.Tx, pulseKey []byte, publicOrigin string, row pulseSessionRow, slug string, seq int64, issuedAt, expiresAt, graceUntil time.Time) (string, domain.PulseLiveChallenge, error) {
	derived := domain.DeriveChallenge(pulseKey, row.crypto.ActivityID, row.crypto.CheckpointID, row.crypto.ID, row.crypto.ResumeGen, seq, row.crypto.EpochSalt)
	var challengeID string
	err := tx.QueryRow(ctx, `INSERT INTO activity_checkin_challenges (
		session_id, activity_id, checkpoint_id, resume_generation, sequence_no,
		qr_token_digest, code_hmac, issued_at, expires_at, grace_until
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	ON CONFLICT (session_id, resume_generation, sequence_no) DO UPDATE SET sequence_no = EXCLUDED.sequence_no
	RETURNING id::text`,
		row.crypto.ID, row.crypto.ActivityID, row.crypto.CheckpointID, row.crypto.ResumeGen, seq,
		derived.QRTokenDigest, derived.CodeHMAC, issuedAt, expiresAt, graceUntil,
	).Scan(&challengeID)
	if err != nil {
		return "", domain.PulseLiveChallenge{}, domain.ErrUnavailable
	}
	qrURL := publicOrigin + "/activities/" + slug + "/checkin#pulse=" + derived.QRToken
	return challengeID, domain.PulseLiveChallenge{
		SequenceNo:   seq,
		QRURL:        qrURL,
		ManualCode:   derived.FormattedCode,
		IssuedAt:     issuedAt,
		ExpiresAt:    expiresAt,
		GraceUntil:   graceUntil,
		RotationSecs: row.crypto.RotationSeconds,
	}, nil
}

func loadLatestCheckpointSession(ctx context.Context, tx pgx.Tx, aid, cid string) (*pulseSessionRow, error) {
	var row pulseSessionRow
	err := tx.QueryRow(ctx, `SELECT id::text, activity_id::text, checkpoint_id::text, status, epoch_salt,
		resume_generation, resumed_at, rotation_seconds, grace_seconds, opened_at, paused_at, closed_at
		FROM activity_checkin_sessions
		WHERE activity_id = $1 AND checkpoint_id = $2
		ORDER BY CASE status WHEN 'open' THEN 0 WHEN 'paused' THEN 1 ELSE 2 END, opened_at DESC, id DESC LIMIT 1`, aid, cid).Scan(
		&row.crypto.ID, &row.crypto.ActivityID, &row.crypto.CheckpointID, &row.crypto.Status, &row.crypto.EpochSalt,
		&row.crypto.ResumeGen, &row.crypto.ResumedAt, &row.crypto.RotationSeconds, &row.crypto.GraceSeconds,
		&row.openedAt, &row.pausedAt, &row.closedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	return &row, nil
}

func OpenPulseSession(ctx context.Context, tx pgx.Tx, pulseKey []byte, publicOrigin, actorID, activityID, checkpointID string) (domain.PulseSession, error) {
	var out domain.PulseSession
	var status, slug string
	if err := tx.QueryRow(ctx, `SELECT status, slug FROM activities WHERE id = $1`, activityID).Scan(&status, &slug); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, domain.ErrUnavailable
	}
	if status != domain.StatusPublished {
		return out, domain.ErrConflict
	}
	var rot, grace int
	if err := tx.QueryRow(ctx, `SELECT rotation_seconds, grace_seconds FROM activity_current_checkpoints WHERE id = $1 AND activity_id = $2 FOR UPDATE`, checkpointID, activityID).Scan(&rot, &grace); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, domain.ErrUnavailable
	}
	var salt [32]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return out, domain.ErrUnavailable
	}
	var row pulseSessionRow
	var now time.Time
	err := tx.QueryRow(ctx, `INSERT INTO activity_checkin_sessions (
		activity_id, checkpoint_id, status, epoch_salt, rotation_seconds, grace_seconds, opened_by
	) VALUES ($1, $2, 'open', $3, $4, $5, $6)
	RETURNING id::text, activity_id::text, checkpoint_id::text, status, epoch_salt,
		resume_generation, resumed_at, rotation_seconds, grace_seconds, opened_at, paused_at, closed_at, clock_timestamp()`,
		activityID, checkpointID, salt[:], rot, grace, actorID,
	).Scan(&row.crypto.ID, &row.crypto.ActivityID, &row.crypto.CheckpointID, &row.crypto.Status, &row.crypto.EpochSalt,
		&row.crypto.ResumeGen, &row.crypto.ResumedAt, &row.crypto.RotationSeconds, &row.crypto.GraceSeconds,
		&row.openedAt, &row.pausedAt, &row.closedAt, &now)
	if IsPgCode(err, "23505") {
		return out, domain.ErrConflict
	}
	if err != nil {
		return out, domain.ErrUnavailable
	}
	seq, issuedAt, expiresAt, graceUntil := domain.SlotForTime(row.crypto.ResumedAt, row.crypto.RotationSeconds, row.crypto.GraceSeconds, now)
	if _, _, err := ensureChallengeSlot(ctx, tx, pulseKey, publicOrigin, row, slug, seq, issuedAt, expiresAt, graceUntil); err != nil {
		return out, err
	}
	return *row.public(), nil
}

func TransitionPulseSession(ctx context.Context, tx pgx.Tx, pulseKey []byte, publicOrigin, actorID, activityID, checkpointID, action string) (domain.PulseSession, error) {
	var out domain.PulseSession
	var slug string
	if err := tx.QueryRow(ctx, `SELECT slug FROM activities WHERE id = $1`, activityID).Scan(&slug); err != nil {
		return out, domain.ErrNotFound
	}
	var row pulseSessionRow
	err := tx.QueryRow(ctx, `SELECT id::text, activity_id::text, checkpoint_id::text, status, epoch_salt,
		resume_generation, resumed_at, rotation_seconds, grace_seconds, opened_at, paused_at, closed_at
		FROM activity_checkin_sessions
		WHERE activity_id = $1 AND checkpoint_id = $2 AND status IN ('open', 'paused') FOR UPDATE`, activityID, checkpointID).Scan(
		&row.crypto.ID, &row.crypto.ActivityID, &row.crypto.CheckpointID, &row.crypto.Status, &row.crypto.EpochSalt,
		&row.crypto.ResumeGen, &row.crypto.ResumedAt, &row.crypto.RotationSeconds, &row.crypto.GraceSeconds,
		&row.openedAt, &row.pausedAt, &row.closedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, domain.ErrNotFound
	}
	if err != nil {
		return out, domain.ErrUnavailable
	}
	switch action {
	case "pause":
		if row.crypto.Status != domain.PulseOpen {
			return out, domain.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE activity_checkin_challenges SET revoked_at = clock_timestamp()
			WHERE session_id = $1 AND revoked_at IS NULL`, row.crypto.ID); err != nil {
			return out, domain.ErrUnavailable
		}
		if err := tx.QueryRow(ctx, `UPDATE activity_checkin_sessions SET
			status = 'paused', paused_at = clock_timestamp(), resume_generation = resume_generation + 1, updated_at = clock_timestamp()
			WHERE id = $1 RETURNING status, paused_at, closed_at`, row.crypto.ID).Scan(&row.crypto.Status, &row.pausedAt, &row.closedAt); err != nil {
			return out, domain.ErrUnavailable
		}
	case "resume":
		if row.crypto.Status != domain.PulsePaused {
			return out, domain.ErrConflict
		}
		var actStatus string
		if err := tx.QueryRow(ctx, `SELECT status FROM activities WHERE id = $1`, activityID).Scan(&actStatus); err != nil || actStatus != domain.StatusPublished {
			return out, domain.ErrConflict
		}
		var now time.Time
		if err := tx.QueryRow(ctx, `UPDATE activity_checkin_sessions SET
			status = 'open', resumed_at = clock_timestamp(), paused_at = NULL, updated_at = clock_timestamp()
			WHERE id = $1 RETURNING status, resumed_at, paused_at, closed_at, clock_timestamp()`, row.crypto.ID).Scan(
			&row.crypto.Status, &row.crypto.ResumedAt, &row.pausedAt, &row.closedAt, &now); err != nil {
			return out, domain.ErrUnavailable
		}
		seq, issuedAt, expiresAt, graceUntil := domain.SlotForTime(row.crypto.ResumedAt, row.crypto.RotationSeconds, row.crypto.GraceSeconds, now)
		if _, _, err := ensureChallengeSlot(ctx, tx, pulseKey, publicOrigin, row, slug, seq, issuedAt, expiresAt, graceUntil); err != nil {
			return out, err
		}
	case "close":
		if _, err := tx.Exec(ctx, `UPDATE activity_checkin_challenges SET revoked_at = clock_timestamp()
			WHERE session_id = $1 AND revoked_at IS NULL`, row.crypto.ID); err != nil {
			return out, domain.ErrUnavailable
		}
		if err := tx.QueryRow(ctx, `UPDATE activity_checkin_sessions SET
			status = 'closed', closed_by = $2, closed_at = clock_timestamp(),
			resume_generation = resume_generation + 1, updated_at = clock_timestamp()
			WHERE id = $1 RETURNING status, paused_at, closed_at`, row.crypto.ID, actorID).Scan(&row.crypto.Status, &row.pausedAt, &row.closedAt); err != nil {
			return out, domain.ErrUnavailable
		}
	default:
		return out, domain.ErrInvalid
	}
	return *row.public(), nil
}

// LoadPulseStats computes exact bounded-cohort attendance statistics with pending vs. final absence separation.
// LoadPulseStats 计算准确的签到统计指标，区分待签到与最终缺席，避免伪造开放节点的分母与百分比。
func LoadPulseStats(ctx context.Context, tx pgx.Tx, aid, cid string) (domain.PulseStats, error) {
	var reqReg bool
	var closesAt *time.Time
	var actStatus string
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT c.require_registration, c.closes_at, a.status, statement_timestamp()
		FROM activity_current_checkpoints c JOIN activities a ON a.id = c.activity_id
		WHERE c.id = $1 AND c.activity_id = $2`, cid, aid).Scan(&reqReg, &closesAt, &actStatus, &now); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.PulseStats{}, domain.ErrNotFound
		}
		return domain.PulseStats{}, domain.ErrUnavailable
	}
	var sessionStatus string
	_ = tx.QueryRow(ctx, `SELECT status FROM activity_checkin_sessions
		WHERE activity_id = $1 AND checkpoint_id = $2
		ORDER BY CASE status WHEN 'open' THEN 0 WHEN 'paused' THEN 1 ELSE 2 END, opened_at DESC, id DESC LIMIT 1`, aid, cid).Scan(&sessionStatus)

	var in domain.PulseStatsInput
	in.RequireRegistration = reqReg
	in.ActivityStatus = actStatus
	in.SessionStatus = sessionStatus
	in.CheckpointClosesAt = closesAt
	in.Now = now

	if err := tx.QueryRow(ctx, `WITH eligible_reg AS (
		SELECT r.user_id
		FROM activity_registrations r
		JOIN activities a ON a.id = r.activity_id
		JOIN users u ON u.id = r.user_id
		LEFT JOIN memberships m ON m.user_id = r.user_id AND m.status = 'active'
		WHERE r.activity_id = $1 AND r.status = 'registered' AND u.status = 'active'
		  AND ((a.visibility <> 'member' AND a.eligibility = 'authenticated') OR m.user_id IS NOT NULL)
	)
	SELECT
		(SELECT count(*)::int FROM activity_registrations WHERE activity_id = $1 AND status = 'registered'),
		(SELECT count(*)::int FROM eligible_reg),
		(SELECT count(*)::int FROM activity_attendance WHERE activity_id = $1 AND checkpoint_id = $2 AND status = 'valid'),
		(SELECT count(*)::int FROM activity_attendance att JOIN eligible_reg er ON er.user_id = att.user_id
			WHERE att.activity_id = $1 AND att.checkpoint_id = $2 AND att.status = 'valid'),
		(SELECT count(*)::int FROM activity_attendance WHERE activity_id = $1 AND checkpoint_id = $2 AND status = 'valid' AND is_late),
		(SELECT count(*)::int FROM activity_attendance WHERE activity_id = $1 AND checkpoint_id = $2 AND status = 'revoked')`,
		aid, cid).Scan(
		&in.RegisteredCount, &in.EligibleRegistered, &in.CheckedInCount,
		&in.EligibleCheckedIn, &in.LateCount, &in.RevokedCount,
	); err != nil {
		return domain.PulseStats{}, domain.ErrUnavailable
	}
	return domain.ComputePulseStats(in), nil
}

func LoadPulseConsole(ctx context.Context, tx pgx.Tx, pulseKey []byte, publicOrigin, aid, cid string) (domain.PulseConsoleState, error) {
	var out domain.PulseConsoleState
	if err := tx.QueryRow(ctx, `SELECT id::text, slug, title, status,
		(SELECT p.expires_at FROM activity_projection_tokens p
			WHERE p.activity_id = a.id AND p.revoked_at IS NULL AND p.expires_at > statement_timestamp() LIMIT 1),
		statement_timestamp()
		FROM activities a WHERE id = $1`, aid).Scan(
		&out.ActivityID, &out.ActivitySlug, &out.ActivityTitle, &out.ActivityStatus, &out.ProjectionExpiresAt, &out.ServerNow); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, domain.ErrUnavailable
	}
	out.HasProjectionToken = out.ProjectionExpiresAt != nil
	out.Checkpoints = []domain.Checkpoint{}
	cpRows, err := tx.Query(ctx, `SELECT
		c.id::text, c.activity_id::text, c.kind, c.title, c.sort_order, c.required_for_completion,
		c.allow_qr, c.allow_code, c.require_passkey, c.require_registration,
		c.rotation_seconds, c.grace_seconds, c.opens_at, c.closes_at, c.late_after,
		(SELECT s.status FROM activity_checkin_sessions s WHERE s.checkpoint_id = c.id AND s.status IN ('open', 'paused') LIMIT 1)
	FROM activity_current_checkpoints c WHERE c.activity_id = $1 ORDER BY c.sort_order ASC, c.created_at ASC, c.id ASC`, aid)
	if err != nil {
		return out, domain.ErrUnavailable
	}
	defer cpRows.Close()
	for cpRows.Next() {
		var cp domain.Checkpoint
		if err := cpRows.Scan(&cp.ID, &cp.ActivityID, &cp.Kind, &cp.Title, &cp.SortOrder, &cp.RequiredForCompletion,
			&cp.AllowQR, &cp.AllowCode, &cp.RequirePasskey, &cp.RequireRegistration,
			&cp.RotationSeconds, &cp.GraceSeconds, &cp.OpensAt, &cp.ClosesAt, &cp.LateAfter, &cp.SessionStatus); err != nil {
			return out, domain.ErrUnavailable
		}
		out.Checkpoints = append(out.Checkpoints, cp)
	}
	if cpRows.Err() != nil {
		return out, domain.ErrUnavailable
	}
	selected := cid
	if selected == "" && len(out.Checkpoints) > 0 {
		selected = out.Checkpoints[0].ID
		for _, cp := range out.Checkpoints {
			if cp.SessionStatus != nil && *cp.SessionStatus == domain.PulseOpen {
				selected = cp.ID
				break
			}
		}
	}
	out.ActiveCheckpointID = selected
	if selected != "" {
		stats, err := LoadPulseStats(ctx, tx, aid, selected)
		if err != nil {
			return out, err
		}
		out.Stats = stats
		row, err := loadLatestCheckpointSession(ctx, tx, aid, selected)
		if err != nil {
			return out, err
		}
		if row != nil {
			out.Session = row.public()
			if row.crypto.Status == domain.PulseOpen {
				seq, issuedAt, expiresAt, graceUntil := domain.SlotForTime(row.crypto.ResumedAt, row.crypto.RotationSeconds, row.crypto.GraceSeconds, out.ServerNow)
				derived := domain.DeriveChallenge(pulseKey, row.crypto.ActivityID, row.crypto.CheckpointID, row.crypto.ID, row.crypto.ResumeGen, seq, row.crypto.EpochSalt)
				out.Challenge = &domain.PulseLiveChallenge{
					SequenceNo:   seq,
					QRURL:        publicOrigin + "/activities/" + out.ActivitySlug + "/checkin#pulse=" + derived.QRToken,
					ManualCode:   derived.FormattedCode,
					IssuedAt:     issuedAt,
					ExpiresAt:    expiresAt,
					GraceUntil:   graceUntil,
					RotationSecs: row.crypto.RotationSeconds,
				}
			}
		}
	}
	out.Attendance = []domain.AttendanceRecord{}
	attRows, err := tx.Query(ctx, `SELECT
		att.id::text, att.activity_id::text, att.checkpoint_id::text, cp.title, cp.kind,
		att.user_id::text, u.login_name, u.display_name, att.status, att.verification_method,
		att.is_late, att.checked_in_at, att.override_reason, att.revoked_at, att.revoke_reason, att.supersedes_id::text
	FROM activity_attendance att
	JOIN activity_current_checkpoints cp ON cp.id = att.checkpoint_id
	JOIN users u ON u.id = att.user_id
	WHERE att.activity_id = $1 AND ($2 = '' OR att.checkpoint_id = $2::uuid)
	ORDER BY att.checked_in_at DESC, att.id DESC LIMIT 200`, aid, selected)
	if err != nil {
		return out, domain.ErrUnavailable
	}
	defer attRows.Close()
	for attRows.Next() {
		var rec domain.AttendanceRecord
		if err := attRows.Scan(&rec.ID, &rec.ActivityID, &rec.CheckpointID, &rec.CheckpointTitle, &rec.CheckpointKind,
			&rec.UserID, &rec.LoginName, &rec.DisplayName, &rec.Status, &rec.VerificationMethod,
			&rec.IsLate, &rec.CheckedInAt, &rec.OverrideReason, &rec.RevokedAt, &rec.RevokeReason, &rec.SupersedesID); err != nil {
			return out, domain.ErrUnavailable
		}
		out.Attendance = append(out.Attendance, rec)
	}
	if attRows.Err() != nil {
		return out, domain.ErrUnavailable
	}
	return out, nil
}

func RotateProjectionToken(ctx context.Context, tx pgx.Tx, actorID, activityID string, ttl time.Duration) (domain.ProjectionTokenIssued, error) {
	var issued domain.ProjectionTokenIssued
	var actStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM activities WHERE id = $1`, activityID).Scan(&actStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return issued, domain.ErrNotFound
		}
		return issued, domain.ErrUnavailable
	}
	if actStatus != domain.StatusPublished {
		return issued, domain.ErrConflict
	}
	if ttl <= 0 {
		ttl = domain.DefaultProjectionTokenTTL
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return issued, domain.ErrUnavailable
	}
	plain := base64.RawURLEncoding.EncodeToString(raw[:])
	digest := domain.HashToken(plain)
	if _, err := tx.Exec(ctx, `UPDATE activity_projection_tokens SET
		revoked_at = clock_timestamp(), revoked_by = $2, revoke_source = 'rotation'
		WHERE activity_id = $1 AND revoked_at IS NULL`, activityID, actorID); err != nil {
		return issued, domain.ErrUnavailable
	}
	var expiresAt time.Time
	if err := tx.QueryRow(ctx, `INSERT INTO activity_projection_tokens (activity_id, token_digest, created_by, expires_at)
		VALUES ($1, $2, $3, clock_timestamp() + ($4::bigint * interval '1 second'))
		RETURNING expires_at`, activityID, digest, actorID, int64(ttl.Seconds())).Scan(&expiresAt); err != nil {
		return issued, domain.ErrUnavailable
	}
	issued.Token = plain
	issued.ExpiresAt = expiresAt
	return issued, nil
}

func RevokeProjectionToken(ctx context.Context, tx pgx.Tx, actorID, activityID string) error {
	tag, err := tx.Exec(ctx, `UPDATE activity_projection_tokens SET
		revoked_at = clock_timestamp(), revoked_by = $2, revoke_source = 'web'
		WHERE activity_id = $1 AND revoked_at IS NULL`, activityID, actorID)
	if err != nil {
		return domain.ErrUnavailable
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// LookupProjectionDisplay validates token digest, expiry, revocation, issuer live authority, and published activity state.
// LookupProjectionDisplay 校验投影令牌摘要、有效期、撤销状态、签发者有效管理权限及活动发布状态。
func LookupProjectionDisplay(ctx context.Context, tx pgx.Tx, pulseKey []byte, publicOrigin, displayToken, activityRef, checkpointID string) (domain.PulseDisplayState, error) {
	var out domain.PulseDisplayState
	var resolvedID string
	var expiresAt time.Time
	var revokedAt *time.Time
	var issuerAuthorized bool
	var actStatus string
	var now time.Time
	whereClause := "p.activity_id = $1::uuid"
	if _, isUUID := domain.CanonicalUUID(activityRef); !isUUID {
		whereClause = "a.slug = $1"
	}
	err := tx.QueryRow(ctx, `SELECT
		p.activity_id::text, p.expires_at, p.revoked_at, a.status, statement_timestamp(),
		(
			u.status = 'active' AND m.status = 'active' AND (
				EXISTS (
					SELECT 1 FROM role_assignments ra
					JOIN role_permissions rp ON rp.role_id = ra.role_id
					WHERE ra.user_id = p.created_by AND ra.scope = 'global'
					  AND ra.revoked_at IS NULL AND rp.permission_id = 'activity.attendance.manage'
				) OR EXISTS (
					SELECT 1 FROM activity_organizers o
					WHERE o.activity_id = p.activity_id AND o.user_id = p.created_by AND o.revoked_at IS NULL
				)
			)
		)
	FROM activity_projection_tokens p
	JOIN activities a ON a.id = p.activity_id
	JOIN users u ON u.id = p.created_by
	LEFT JOIN memberships m ON m.user_id = p.created_by
	WHERE `+whereClause+` AND p.token_digest = $2`, activityRef, domain.HashToken(displayToken)).Scan(
		&resolvedID, &expiresAt, &revokedAt, &actStatus, &now, &issuerAuthorized,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, domain.ErrForbidden
	}
	if err != nil {
		return out, domain.ErrUnavailable
	}
	if revokedAt != nil || !issuerAuthorized || actStatus != domain.StatusPublished {
		return out, domain.ErrProjectionRevoked
	}
	if !expiresAt.After(now) {
		return out, domain.ErrProjectionExpired
	}
	out, err = LoadPulseDisplay(ctx, tx, pulseKey, publicOrigin, resolvedID, checkpointID)
	if err != nil {
		return out, err
	}
	out.TokenExpiresAt = &expiresAt
	return out, nil
}

func LoadPulseDisplay(ctx context.Context, tx pgx.Tx, pulseKey []byte, publicOrigin, aid, cid string) (domain.PulseDisplayState, error) {
	var out domain.PulseDisplayState
	if err := tx.QueryRow(ctx, `SELECT id::text, slug, title, status, categories, location, starts_at, ends_at, statement_timestamp()
		FROM activities WHERE id = $1`, aid).Scan(
		&out.ActivityID, &out.ActivitySlug, &out.ActivityTitle, &out.ActivityStatus, &out.Categories,
		&out.Location, &out.StartsAt, &out.EndsAt, &out.ServerNow); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, domain.ErrUnavailable
	}
	if cid == "" {
		err := tx.QueryRow(ctx, `SELECT c.id::text, c.title, c.kind
			FROM activity_current_checkpoints c
			LEFT JOIN activity_checkin_sessions s ON s.checkpoint_id = c.id AND s.status IN ('open', 'paused')
			WHERE c.activity_id = $1
			ORDER BY CASE s.status WHEN 'open' THEN 0 WHEN 'paused' THEN 1 ELSE 2 END, c.sort_order ASC, c.created_at ASC LIMIT 1`, aid).Scan(
			&out.CheckpointID, &out.CheckpointTitle, &out.CheckpointKind)
		if errors.Is(err, pgx.ErrNoRows) {
			out.SessionStatus = domain.PulseClosed
			return out, nil
		}
		if err != nil {
			return out, domain.ErrUnavailable
		}
	} else {
		if err := tx.QueryRow(ctx, `SELECT id::text, title, kind FROM activity_current_checkpoints WHERE id = $1 AND activity_id = $2`, cid, aid).Scan(
			&out.CheckpointID, &out.CheckpointTitle, &out.CheckpointKind); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return out, domain.ErrNotFound
			}
			return out, domain.ErrUnavailable
		}
	}
	row, err := loadLatestCheckpointSession(ctx, tx, aid, out.CheckpointID)
	if err != nil {
		return out, err
	}
	out.SessionStatus = domain.PulseClosed
	if row != nil {
		out.SessionStatus = row.crypto.Status
		if row.crypto.Status == domain.PulseOpen && out.ActivityStatus == domain.StatusPublished {
			seq, issuedAt, expiresAt, graceUntil := domain.SlotForTime(row.crypto.ResumedAt, row.crypto.RotationSeconds, row.crypto.GraceSeconds, out.ServerNow)
			derived := domain.DeriveChallenge(pulseKey, row.crypto.ActivityID, row.crypto.CheckpointID, row.crypto.ID, row.crypto.ResumeGen, seq, row.crypto.EpochSalt)
			out.Challenge = &domain.PulseLiveChallenge{
				SequenceNo:   seq,
				QRURL:        publicOrigin + "/activities/" + out.ActivitySlug + "/checkin#pulse=" + derived.QRToken,
				ManualCode:   derived.FormattedCode,
				IssuedAt:     issuedAt,
				ExpiresAt:    expiresAt,
				GraceUntil:   graceUntil,
				RotationSecs: row.crypto.RotationSeconds,
			}
		}
	}
	stats, err := LoadPulseStats(ctx, tx, aid, out.CheckpointID)
	if err != nil {
		return out, err
	}
	out.Stats = stats
	return out, nil
}

// ResolveScanContext enforces strict activity visibility and blocks unauthenticated manual-code probing.
// ResolveScanContext 强制校验活动可见性，阻止未授权用户读取内部活动信息或匿名试探口令。
func ResolveScanContext(ctx context.Context, tx pgx.Tx, pulseKey []byte, viewer domain.Viewer, userID *string, slug, checkpointID, qrToken, code string) (domain.PulseScanContext, bool, error) {
	var out domain.PulseScanContext
	var visibility, eligibility string
	if err := tx.QueryRow(ctx, `SELECT id::text, slug, title, status, categories, location, starts_at, ends_at, visibility, eligibility, statement_timestamp()
		FROM activities WHERE slug = $1`, slug).Scan(
		&out.ActivityID, &out.ActivitySlug, &out.ActivityTitle, &out.ActivityStatus, &out.Categories,
		&out.Location, &out.StartsAt, &out.EndsAt, &visibility, &eligibility, &out.ServerNow); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, qrToken != "" || code != "", domain.ErrNotFound
		}
		return out, false, domain.ErrUnavailable
	}
	v := viewer
	if userID != nil {
		out.Authenticated = true
		var display, login string
		if err := tx.QueryRow(ctx, `SELECT display_name, login_name FROM users WHERE id = $1`, *userID).Scan(&display, &login); err == nil {
			out.UserDisplayName = &display
			out.UserLoginName = &login
		}
		if v.IsActiveMember {
			_ = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM activity_organizers WHERE activity_id = $1 AND user_id = $2 AND revoked_at IS NULL)`, out.ActivityID, *userID).Scan(&v.IsOrganizer)
		}
	}
	if !domain.CanViewActivity(visibility, out.ActivityStatus, v) {
		return out, qrToken != "" || code != "", domain.ErrNotFound
	}

	// Guests scanning a QR only see public activity context and sign-in guidance; never expose a manual-code oracle.
	// 游客仅读取公开活动上下文与登录提示，不对未登录用户开放手动口令有效性探测。
	effectiveCode := code
	if !v.Authenticated {
		effectiveCode = ""
	}
	canMatchChallenge := v.Authenticated || qrToken != ""

	var matchedRow *pulseSessionRow
	var matchedExpires *time.Time
	if (qrToken != "" || effectiveCode != "") || checkpointID == "" {
		rows, err := tx.Query(ctx, `SELECT id::text, activity_id::text, checkpoint_id::text, status, epoch_salt,
			resume_generation, resumed_at, rotation_seconds, grace_seconds, opened_at, paused_at, closed_at
			FROM activity_checkin_sessions WHERE activity_id = $1 AND status IN ('open', 'paused')
			ORDER BY CASE status WHEN 'open' THEN 0 ELSE 1 END, opened_at DESC`, out.ActivityID)
		if err != nil {
			return out, false, domain.ErrUnavailable
		}
		var live []pulseSessionRow
		for rows.Next() {
			var r pulseSessionRow
			if err := rows.Scan(&r.crypto.ID, &r.crypto.ActivityID, &r.crypto.CheckpointID, &r.crypto.Status, &r.crypto.EpochSalt,
				&r.crypto.ResumeGen, &r.crypto.ResumedAt, &r.crypto.RotationSeconds, &r.crypto.GraceSeconds,
				&r.openedAt, &r.pausedAt, &r.closedAt); err != nil {
				rows.Close()
				return out, false, domain.ErrUnavailable
			}
			live = append(live, r)
		}
		rows.Close()
		for i := range live {
			r := live[i]
			if checkpointID != "" && r.crypto.CheckpointID != checkpointID {
				continue
			}
			if canMatchChallenge && r.crypto.Status == domain.PulseOpen && (qrToken != "" || effectiveCode != "") {
				if _, _, _, graceUntil, ok := domain.MatchDerivedChallenge(pulseKey, r.crypto, qrToken, effectiveCode, out.ServerNow); ok {
					matchedRow = &r
					matchedExpires = &graceUntil
					checkpointID = r.crypto.CheckpointID
					out.ChallengeValid = true
					break
				}
			}
			if matchedRow == nil && checkpointID == "" {
				matchedRow = &r
			}
		}
		if checkpointID == "" && matchedRow != nil {
			checkpointID = matchedRow.crypto.CheckpointID
		}
	}
	if checkpointID == "" {
		_ = tx.QueryRow(ctx, `SELECT id::text FROM activity_current_checkpoints WHERE activity_id = $1 ORDER BY sort_order ASC, created_at ASC LIMIT 1`, out.ActivityID).Scan(&checkpointID)
	}
	if checkpointID == "" {
		return out, qrToken != "" || code != "", domain.ErrNotFound
	}
	var opensAt, closesAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT id::text, title, kind, allow_qr, allow_code, require_passkey, require_registration, opens_at, closes_at
		FROM activity_current_checkpoints WHERE id = $1 AND activity_id = $2`, checkpointID, out.ActivityID).Scan(
		&out.CheckpointID, &out.CheckpointTitle, &out.CheckpointKind, &out.AllowQR, &out.AllowCode,
		&out.RequirePasskey, &out.RequireRegistration, &opensAt, &closesAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, qrToken != "" || code != "", domain.ErrNotFound
		}
		return out, false, domain.ErrUnavailable
	}
	if matchedRow == nil || matchedRow.crypto.CheckpointID != out.CheckpointID {
		var err error
		matchedRow, err = loadLatestCheckpointSession(ctx, tx, out.ActivityID, out.CheckpointID)
		if err != nil {
			return out, false, err
		}
	}
	out.SessionStatus = domain.PulseClosed
	if matchedRow != nil {
		out.SessionStatus = matchedRow.crypto.Status
		if canMatchChallenge && matchedRow.crypto.Status == domain.PulseOpen && !out.ChallengeValid && (qrToken != "" || effectiveCode != "") {
			if _, _, _, graceUntil, ok := domain.MatchDerivedChallenge(pulseKey, matchedRow.crypto, qrToken, effectiveCode, out.ServerNow); ok {
				out.ChallengeValid = true
				matchedExpires = &graceUntil
			}
		}
	}
	if qrToken != "" && !out.AllowQR {
		out.ChallengeValid = false
	}
	if effectiveCode != "" && !out.AllowCode {
		out.ChallengeValid = false
	}
	if (opensAt != nil && out.ServerNow.Before(*opensAt)) || (closesAt != nil && out.ServerNow.After(*closesAt)) {
		out.ChallengeValid = false
	}
	if out.ActivityStatus != domain.StatusPublished {
		out.ChallengeValid = false
	}
	if !out.ChallengeValid {
		matchedExpires = nil
	}
	out.ExpiresAt = matchedExpires

	if userID != nil {
		_ = tx.QueryRow(ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, out.ActivityID, *userID).Scan(&out.MyRegistrationStatus)
		_ = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM activity_attendance WHERE checkpoint_id = $1 AND user_id = $2 AND status = 'valid')`, out.CheckpointID, *userID).Scan(&out.AlreadyCheckedIn)
		err := domain.EvaluateCheckInAccess(domain.CheckInPolicyInput{
			ActivityStatus:      out.ActivityStatus,
			Visibility:          visibility,
			Eligibility:         eligibility,
			AllowQR:             out.AllowQR,
			AllowCode:           out.AllowCode,
			RequireRegistration: out.RequireRegistration,
			OpensAt:             opensAt,
			ClosesAt:            closesAt,
			Now:                 out.ServerNow,
			Viewer:              domain.Viewer{Authenticated: true, IsActiveMember: v.IsActiveMember},
			RegistrationStatus:  out.MyRegistrationStatus,
		})
		out.Eligible = err == nil
	}

	// Report failed challenge attempts so the service records them against the unified failure budget.
	// 返回无效挑战标志，便于服务层计入统一失败预算。
	challengeFailed := (qrToken != "" || code != "") && !out.ChallengeValid
	return out, challengeFailed, nil
}

// ResolveCheckInChallenge verifies eligibility and challenge validity before issuing a Passkey step-up ceremony.
// ResolveCheckInChallenge 在签发 Passkey 增强签到证明前完整核验活动可见性、参与资格与挑战有效性。
func ResolveCheckInChallenge(ctx context.Context, tx pgx.Tx, pulseKey []byte, publicOrigin string, viewer domain.Viewer, userID, activityID, checkpointID, qrToken, code string) (string, bool, error) {
	var slug, actStatus, visibility, eligibility string
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT slug, status, visibility, eligibility, clock_timestamp() FROM activities WHERE id = $1`, activityID).Scan(
		&slug, &actStatus, &visibility, &eligibility, &now); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", true, domain.ErrNotFound
		}
		return "", false, domain.ErrUnavailable
	}
	var allowQR, allowCode, requireReg bool
	var opensAt, closesAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT allow_qr, allow_code, require_registration, opens_at, closes_at
		FROM activity_current_checkpoints WHERE id = $1 AND activity_id = $2 FOR SHARE`, checkpointID, activityID).Scan(
		&allowQR, &allowCode, &requireReg, &opensAt, &closesAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", true, domain.ErrNotFound
		}
		return "", false, domain.ErrUnavailable
	}
	var regStatus *string
	var rawStatus string
	if err := tx.QueryRow(ctx, `SELECT status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2 FOR SHARE`, activityID, userID).Scan(&rawStatus); err == nil {
		regStatus = &rawStatus
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", false, domain.ErrUnavailable
	}
	if err := domain.EvaluateCheckInAccess(domain.CheckInPolicyInput{
		ActivityStatus:      actStatus,
		Visibility:          visibility,
		Eligibility:         eligibility,
		AllowQR:             allowQR,
		AllowCode:           allowCode,
		RequireRegistration: requireReg,
		OpensAt:             opensAt,
		ClosesAt:            closesAt,
		Now:                 now,
		Viewer:              domain.Viewer{Authenticated: true, IsActiveMember: viewer.IsActiveMember},
		RegistrationStatus:  regStatus,
		HasQR:               qrToken != "",
		HasCode:             code != "",
	}); err != nil {
		return "", true, err
	}

	row, err := loadLatestCheckpointSession(ctx, tx, activityID, checkpointID)
	if err != nil {
		return "", false, err
	}
	if row == nil || row.crypto.Status != domain.PulseOpen {
		return "", true, domain.ErrChallengeInvalid
	}
	seq, issuedAt, expiresAt, graceUntil, ok := domain.MatchDerivedChallenge(pulseKey, row.crypto, qrToken, code, now)
	if !ok {
		return "", true, domain.ErrChallengeInvalid
	}
	chID, _, err := ensureChallengeSlot(ctx, tx, pulseKey, publicOrigin, *row, slug, seq, issuedAt, expiresAt, graceUntil)
	if err != nil {
		return "", false, err
	}
	var chValid bool
	if err := tx.QueryRow(ctx, `SELECT revoked_at IS NULL AND grace_until >= clock_timestamp()
		FROM activity_checkin_challenges WHERE id = $1`, chID).Scan(&chValid); err != nil || !chValid {
		return "", true, domain.ErrChallengeInvalid
	}
	return chID, false, nil
}

// ExecuteCheckIn validates eligibility, challenge, and bound Passkey proof atomically in one transaction.
// ExecuteCheckIn 在单事务内原子校验可见性、资格、实时挑战与绑定 Passkey 证明并写入唯一签到记录。
func ExecuteCheckIn(
	ctx context.Context,
	tx pgx.Tx,
	pulseKey []byte,
	publicOrigin string,
	viewer domain.Viewer,
	userID string,
	req domain.CheckInRequest,
	confirmStepUp func(proof, purpose, binding string) error,
) (domain.ActivityPass, bool, error) {
	var pass domain.ActivityPass
	var slug, actStatus, visibility, eligibility string
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT slug, status, visibility, eligibility, clock_timestamp() FROM activities WHERE id = $1`, req.ActivityID).Scan(
		&slug, &actStatus, &visibility, &eligibility, &now); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pass, true, domain.ErrNotFound
		}
		return pass, false, domain.ErrUnavailable
	}
	var allowQR, allowCode, requirePasskey, requireReg bool
	var opensAt, closesAt, lateAfter *time.Time
	if err := tx.QueryRow(ctx, `SELECT allow_qr, allow_code, require_passkey, require_registration, opens_at, closes_at, late_after
		FROM activity_current_checkpoints WHERE id = $1 AND activity_id = $2 FOR SHARE`, req.CheckpointID, req.ActivityID).Scan(
		&allowQR, &allowCode, &requirePasskey, &requireReg, &opensAt, &closesAt, &lateAfter); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pass, true, domain.ErrNotFound
		}
		return pass, false, domain.ErrUnavailable
	}

	var regID *string
	var regStatus *string
	var rawRegID, rawRegStatus string
	err := tx.QueryRow(ctx, `SELECT id::text, status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2 FOR SHARE`, req.ActivityID, userID).Scan(&rawRegID, &rawRegStatus)
	if err == nil {
		regID = &rawRegID
		regStatus = &rawRegStatus
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return pass, false, domain.ErrUnavailable
	}

	if err := domain.EvaluateCheckInAccess(domain.CheckInPolicyInput{
		ActivityStatus:      actStatus,
		Visibility:          visibility,
		Eligibility:         eligibility,
		AllowQR:             allowQR,
		AllowCode:           allowCode,
		RequireRegistration: requireReg,
		OpensAt:             opensAt,
		ClosesAt:            closesAt,
		Now:                 now,
		Viewer:              domain.Viewer{Authenticated: true, IsActiveMember: viewer.IsActiveMember},
		RegistrationStatus:  regStatus,
		HasQR:               req.QRToken != "",
		HasCode:             req.Code != "",
	}); err != nil {
		return pass, true, err
	}
	if requirePasskey && req.StepUpID == "" {
		return pass, false, domain.ErrPasskeyRequired
	}

	var row pulseSessionRow
	err = tx.QueryRow(ctx, `SELECT id::text, activity_id::text, checkpoint_id::text, status, epoch_salt,
		resume_generation, resumed_at, rotation_seconds, grace_seconds, opened_at, paused_at, closed_at
		FROM activity_checkin_sessions
		WHERE activity_id = $1 AND checkpoint_id = $2 AND status = 'open' FOR SHARE`, req.ActivityID, req.CheckpointID).Scan(
		&row.crypto.ID, &row.crypto.ActivityID, &row.crypto.CheckpointID, &row.crypto.Status, &row.crypto.EpochSalt,
		&row.crypto.ResumeGen, &row.crypto.ResumedAt, &row.crypto.RotationSeconds, &row.crypto.GraceSeconds,
		&row.openedAt, &row.pausedAt, &row.closedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return pass, true, domain.ErrChallengeInvalid
	}
	if err != nil {
		return pass, false, domain.ErrUnavailable
	}
	seq, issuedAt, expiresAt, graceUntil, matched := domain.MatchDerivedChallenge(pulseKey, row.crypto, req.QRToken, req.Code, now)
	if !matched {
		return pass, true, domain.ErrChallengeInvalid
	}
	challengeID, _, err := ensureChallengeSlot(ctx, tx, pulseKey, publicOrigin, row, slug, seq, issuedAt, expiresAt, graceUntil)
	if err != nil {
		return pass, false, err
	}
	var chValid bool
	if err := tx.QueryRow(ctx, `SELECT revoked_at IS NULL AND grace_until >= clock_timestamp()
		FROM activity_checkin_challenges WHERE id = $1`, challengeID).Scan(&chValid); err != nil || !chValid {
		return pass, true, domain.ErrChallengeInvalid
	}

	// Bind and consume the Passkey proof against the EXACT challenge row consumed in this transaction.
	// 在本事务内核对并一次性消费与实际挑战完全绑定的 Passkey 证明，消除预验证竞争窗口。
	if req.StepUpID != "" {
		binding, err := domain.BindPulseCheckIn(req.ActivityID, req.CheckpointID, challengeID)
		if err != nil {
			return pass, false, err
		}
		if err := confirmStepUp(req.StepUpID, "activity_checkin", binding); err != nil {
			return pass, true, err
		}
	}

	method := domain.MethodQR
	if req.Code != "" {
		method = domain.MethodCode
	}
	if req.StepUpID != "" {
		if method == domain.MethodQR {
			method = domain.MethodQRPasskey
		} else {
			method = domain.MethodCodePasskey
		}
	}
	isLate := lateAfter != nil && now.After(*lateAfter)

	if _, err := tx.Exec(ctx, `INSERT INTO activity_attendance (
		activity_id, checkpoint_id, user_id, registration_id, status, verification_method,
		is_late, checked_in_at, challenge_id, session_id, recorded_by
	) VALUES ($1, $2, $3, $4, 'valid', $5, $6, clock_timestamp(), $7, $8, $3)`,
		req.ActivityID, req.CheckpointID, userID, regID, method, isLate, challengeID, row.crypto.ID); err != nil {
		if IsPgCode(err, "23505") {
			return pass, false, domain.ErrAlreadyCheckedIn
		}
		return pass, false, domain.ErrUnavailable
	}
	pass, err = LoadActivityPass(ctx, tx, req.ActivityID, userID)
	return pass, false, err
}

func ManualCheckIn(ctx context.Context, tx pgx.Tx, actorID, activityID, checkpointID, targetUserID string, isLate bool, reason string) (domain.AttendanceRecord, error) {
	var rec domain.AttendanceRecord
	var cpTitle, cpKind string
	if err := tx.QueryRow(ctx, `SELECT title, kind FROM activity_current_checkpoints WHERE id = $1 AND activity_id = $2`, checkpointID, activityID).Scan(&cpTitle, &cpKind); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return rec, domain.ErrNotFound
		}
		return rec, domain.ErrUnavailable
	}
	var loginName, displayName string
	if err := tx.QueryRow(ctx, `SELECT login_name, display_name FROM users WHERE id = $1`, targetUserID).Scan(&loginName, &displayName); err != nil {
		return rec, domain.ErrNotFound
	}
	var regID *string
	_ = tx.QueryRow(ctx, `SELECT id::text FROM activity_registrations WHERE activity_id = $1 AND user_id = $2`, activityID, targetUserID).Scan(&regID)
	var supersedesID *string
	_ = tx.QueryRow(ctx, `SELECT id::text FROM activity_attendance WHERE checkpoint_id = $1 AND user_id = $2 AND status = 'revoked'
		ORDER BY revoked_at DESC, id DESC LIMIT 1`, checkpointID, targetUserID).Scan(&supersedesID)

	err := tx.QueryRow(ctx, `INSERT INTO activity_attendance (
		activity_id, checkpoint_id, user_id, registration_id, status, verification_method,
		is_late, checked_in_at, recorded_by, override_reason, supersedes_id
	) VALUES ($1, $2, $3, $4, 'valid', 'manual', $5, clock_timestamp(), $6, $7, $8)
	RETURNING id::text, checked_in_at`,
		activityID, checkpointID, targetUserID, regID, isLate, actorID, reason, supersedesID,
	).Scan(&rec.ID, &rec.CheckedInAt)
	if IsPgCode(err, "23505") {
		return rec, domain.ErrAlreadyCheckedIn
	}
	if err != nil {
		return rec, domain.ErrUnavailable
	}
	rec.ActivityID = activityID
	rec.CheckpointID = checkpointID
	rec.CheckpointTitle = cpTitle
	rec.CheckpointKind = cpKind
	rec.UserID = targetUserID
	rec.LoginName = loginName
	rec.DisplayName = displayName
	rec.Status = "valid"
	rec.VerificationMethod = domain.MethodManual
	rec.IsLate = isLate
	rec.OverrideReason = &reason
	rec.SupersedesID = supersedesID
	return rec, nil
}

func RevokeAttendance(ctx context.Context, tx pgx.Tx, actorID, activityID, attendanceID, reason string) (domain.AttendanceRecord, error) {
	var rec domain.AttendanceRecord
	err := tx.QueryRow(ctx, `UPDATE activity_attendance att SET
		status = 'revoked', revoked_at = clock_timestamp(), revoked_by = $3, revoke_reason = $4
	FROM activity_current_checkpoints cp
	WHERE att.id = $1 AND att.activity_id = $2 AND att.status = 'valid' AND cp.id = att.checkpoint_id
	RETURNING att.id::text, att.activity_id::text, att.checkpoint_id::text, att.user_id::text, att.status,
		att.verification_method, att.is_late, att.checked_in_at, att.override_reason, att.revoked_at, att.revoke_reason,
		att.supersedes_id::text, cp.title, cp.kind`,
		attendanceID, activityID, actorID, reason,
	).Scan(&rec.ID, &rec.ActivityID, &rec.CheckpointID, &rec.UserID, &rec.Status,
		&rec.VerificationMethod, &rec.IsLate, &rec.CheckedInAt, &rec.OverrideReason,
		&rec.RevokedAt, &rec.RevokeReason, &rec.SupersedesID, &rec.CheckpointTitle, &rec.CheckpointKind)
	if errors.Is(err, pgx.ErrNoRows) {
		return rec, domain.ErrNotFound
	}
	if err != nil {
		return rec, domain.ErrUnavailable
	}
	_ = tx.QueryRow(ctx, `SELECT login_name, display_name FROM users WHERE id = $1`, rec.UserID).Scan(&rec.LoginName, &rec.DisplayName)
	return rec, nil
}
