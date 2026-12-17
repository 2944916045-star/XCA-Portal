package activitysql

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/jackc/pgx/v5"
)

func marshalArray[T any](items []T) string {
	if items == nil {
		return "[]"
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func SaveCategory(ctx context.Context, tx pgx.Tx, code string, in domain.ActivityCategoryInput) (domain.ActivityCategoryPreset, error) {
	var row pgx.Row
	if code == "" {
		row = tx.QueryRow(ctx, `INSERT INTO activity_categories (name_zh, name_en)
			VALUES ($1, $2) RETURNING code, name_zh, name_en`, in.NameZH, in.NameEN)
	} else {
		row = tx.QueryRow(ctx, `UPDATE activity_categories SET name_zh = $1, name_en = $2
			WHERE code = $3 RETURNING code, name_zh, name_en`, in.NameZH, in.NameEN, code)
	}
	var out domain.ActivityCategoryPreset
	if err := row.Scan(&out.Code, &out.NameZH, &out.NameEN); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, activityWriteError(err)
	}
	return out, nil
}

func CreateActivity(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, actorID string, in domain.ActivityInput) (domain.ActivityDetail, error) {
	var detail domain.ActivityDetail
	speakersJSON := marshalArray(in.Speakers)
	agendaJSON := marshalArray(in.Agenda)
	resourcesJSON := marshalArray(in.Resources)

	var id string
	err := tx.QueryRow(ctx, `INSERT INTO activities (
		slug, title, summary, description_md, cover_url, categories, department_slug,
		organizer_label, speakers, format, location, online_url, online_access_policy,
		starts_at, ends_at, registration_opens_at, registration_closes_at,
		visibility, eligibility, featured, capacity, waitlist_enabled,
		agenda, resources, recap_md, status, created_by, updated_by
	) VALUES (
		$1, $2, $3, $4, $5, $6, $7,
		$8, $9::jsonb, $10, $11, $12, $13,
		$14, $15, $16, $17,
		$18, $19, $20, $21, $22,
		$23::jsonb, $24::jsonb, $25, 'draft', $26, $26
	) RETURNING id::text`,
		in.Slug, in.Title, in.Summary, in.DescriptionMD, in.CoverURL, in.Categories, in.DepartmentSlug,
		in.OrganizerLabel, string(speakersJSON), in.Format, in.Location, in.OnlineURL, in.OnlineAccessPolicy,
		in.StartsAt, in.EndsAt, in.RegistrationOpensAt, in.RegistrationClosesAt,
		in.Visibility, in.Eligibility, in.Featured, in.Capacity, in.WaitlistEnabled,
		string(agendaJSON), string(resourcesJSON), in.RecapMD, actorID,
	).Scan(&id)
	if err != nil {
		return detail, activityWriteError(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO activity_checkpoints (
		activity_id, kind, title, sort_order, required_for_completion, allow_qr, allow_code, require_registration
	) VALUES ($1, 'check_in', '入场签到 / Check-in', 0, true, true, true, true)`, id); err != nil {
		return detail, domain.ErrUnavailable
	}
	return LoadDetail(ctx, tx, "a.id = $1::uuid", id, viewer, &actorID, true)
}

// UpdateActivity enforces optimistic versioning, forbids shrinking capacity below active registrations,
// promotes eligible waitlisted users on expansion, and revokes projection tokens when visibility narrows.
// UpdateActivity 执行乐观锁校验，禁止将容量缩减至低于有效报名人数，扩容时递补候补，并在可见性收窄时撤销投影令牌。
func UpdateActivity(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, actorID, activityID string, expectedVersion int64, in domain.ActivityInput) (domain.ActivityDetail, error) {
	var detail domain.ActivityDetail
	var currentVersion int64
	var currentStatus, currentSlug, currentVisibility string
	if err := tx.QueryRow(ctx, `SELECT version, status, slug, visibility FROM activities WHERE id = $1`, activityID).Scan(
		&currentVersion, &currentStatus, &currentSlug, &currentVisibility,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return detail, domain.ErrNotFound
		}
		return detail, domain.ErrUnavailable
	}
	if currentVersion != expectedVersion {
		return detail, domain.ErrVersionConflict
	}
	if currentStatus == domain.StatusArchived {
		return detail, domain.ErrConflict
	}
	slug := in.Slug
	if slug == "" {
		slug = currentSlug
	}
	if currentStatus != domain.StatusDraft && slug != currentSlug {
		return detail, domain.ErrConflict
	}

	var registeredCount int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM activity_registrations WHERE activity_id = $1 AND status = 'registered'`, activityID).Scan(&registeredCount); err != nil {
		return detail, domain.ErrUnavailable
	}
	if in.Capacity != nil && *in.Capacity < registeredCount {
		return detail, domain.ErrConflict
	}

	speakersJSON := marshalArray(in.Speakers)
	agendaJSON := marshalArray(in.Agenda)
	resourcesJSON := marshalArray(in.Resources)

	tag, err := tx.Exec(ctx, `UPDATE activities SET
		slug = $2, title = $3, summary = $4, description_md = $5, cover_url = $6,
		categories = $7, department_slug = $8, organizer_label = $9, speakers = $10::jsonb,
		format = $11, location = $12, online_url = $13, online_access_policy = $14,
		starts_at = $15, ends_at = $16, registration_opens_at = $17, registration_closes_at = $18,
		visibility = $19, eligibility = $20, featured = $21, capacity = $22, waitlist_enabled = $23,
		agenda = $24::jsonb, resources = $25::jsonb, recap_md = $26, updated_by = $27
	WHERE id = $1 AND version = $28`,
		activityID, slug, in.Title, in.Summary, in.DescriptionMD, in.CoverURL,
		in.Categories, in.DepartmentSlug, in.OrganizerLabel, string(speakersJSON),
		in.Format, in.Location, in.OnlineURL, in.OnlineAccessPolicy,
		in.StartsAt, in.EndsAt, in.RegistrationOpensAt, in.RegistrationClosesAt,
		in.Visibility, in.Eligibility, in.Featured, in.Capacity, in.WaitlistEnabled,
		string(agendaJSON), string(resourcesJSON), in.RecapMD, actorID, expectedVersion)
	if err != nil {
		return detail, activityWriteError(err)
	}
	if tag.RowsAffected() != 1 {
		return detail, domain.ErrVersionConflict
	}

	if domain.VisibilityRank(in.Visibility) > domain.VisibilityRank(currentVisibility) {
		if _, err := tx.Exec(ctx, `UPDATE activity_projection_tokens SET
			revoked_at = clock_timestamp(), revoked_by = $2, revoke_source = 'web'
			WHERE activity_id = $1 AND revoked_at IS NULL`, activityID, actorID); err != nil {
			return detail, domain.ErrUnavailable
		}
	}
	if currentStatus == domain.StatusPublished && in.WaitlistEnabled {
		if err := PromoteEligibleWaitlisted(ctx, tx, activityID, in.Capacity); err != nil {
			return detail, err
		}
	}
	return LoadDetail(ctx, tx, "a.id = $1::uuid", activityID, viewer, &actorID, true)
}

// PublishActivity transitions an activity strictly from draft to published under optimistic version control.
// PublishActivity 在乐观锁约束下仅允许将活动从草稿发布为已发布状态。
func PublishActivity(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, actorID, activityID string, expectedVersion int64) (domain.ActivityDetail, error) {
	return transitionStandardStatus(ctx, tx, viewer, actorID, activityID, expectedVersion, domain.StatusDraft, domain.StatusPublished)
}

// CompleteActivity closes live Pulse sessions and transitions an activity strictly from published to completed.
// CompleteActivity 关闭活动中的活跃签到会话，并在乐观锁约束下仅允许将已发布活动标记为已完成。
func CompleteActivity(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, actorID, activityID string, expectedVersion int64) (domain.ActivityDetail, error) {
	return transitionStandardStatus(ctx, tx, viewer, actorID, activityID, expectedVersion, domain.StatusPublished, domain.StatusCompleted)
}

func transitionStandardStatus(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, actorID, activityID string, expectedVersion int64, fromStatus, toStatus string) (domain.ActivityDetail, error) {
	var detail domain.ActivityDetail
	// Reject any status pair outside publish/complete so cancel and archive can never bypass dedicated step-up handles.
	// 仅放行发布与完成转换，确保取消与归档只能通过强制二次认证专用句柄执行。
	if !((fromStatus == domain.StatusDraft && toStatus == domain.StatusPublished) ||
		(fromStatus == domain.StatusPublished && toStatus == domain.StatusCompleted)) {
		return detail, domain.ErrConflict
	}
	var version int64
	var status string
	if err := tx.QueryRow(ctx, `SELECT version, status FROM activities WHERE id = $1`, activityID).Scan(&version, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return detail, domain.ErrNotFound
		}
		return detail, domain.ErrUnavailable
	}
	if version != expectedVersion {
		return detail, domain.ErrVersionConflict
	}
	if status != fromStatus {
		return detail, domain.ErrConflict
	}
	if toStatus == domain.StatusCompleted {
		if err := CloseActivityPulseSessions(ctx, tx, activityID, actorID); err != nil {
			return detail, err
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE activities SET status = $2, updated_by = $3 WHERE id = $1 AND version = $4`, activityID, toStatus, actorID, expectedVersion)
	if err != nil {
		return detail, domain.ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return detail, domain.ErrVersionConflict
	}
	return LoadDetail(ctx, tx, "a.id = $1::uuid", activityID, viewer, &actorID, true)
}

func CancelActivity(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, actorID, activityID string, expectedVersion int64) (domain.ActivityDetail, error) {
	var detail domain.ActivityDetail
	var version int64
	var status string
	if err := tx.QueryRow(ctx, `SELECT version, status FROM activities WHERE id = $1`, activityID).Scan(&version, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return detail, domain.ErrNotFound
		}
		return detail, domain.ErrUnavailable
	}
	if version != expectedVersion {
		return detail, domain.ErrVersionConflict
	}
	if status != domain.StatusPublished {
		return detail, domain.ErrConflict
	}
	if err := CloseActivityPulseSessions(ctx, tx, activityID, actorID); err != nil {
		return detail, err
	}
	if _, err := tx.Exec(ctx, `UPDATE activity_registrations SET
		status = 'cancelled', waitlist_seq = NULL, cancelled_at = clock_timestamp(),
		updated_at = clock_timestamp(), updated_by = $2, note = 'activity cancelled'
	WHERE activity_id = $1 AND status IN ('registered', 'waitlisted')`, activityID, actorID); err != nil {
		return detail, domain.ErrUnavailable
	}
	tag, err := tx.Exec(ctx, `UPDATE activities SET status = 'cancelled', updated_by = $2 WHERE id = $1 AND version = $3`, activityID, actorID, expectedVersion)
	if err != nil {
		return detail, domain.ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return detail, domain.ErrVersionConflict
	}
	return LoadDetail(ctx, tx, "a.id = $1::uuid", activityID, viewer, &actorID, true)
}

func ArchiveActivity(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, actorID, activityID string, expectedVersion int64) (domain.ActivityDetail, error) {
	var detail domain.ActivityDetail
	var version int64
	var status string
	if err := tx.QueryRow(ctx, `SELECT version, status FROM activities WHERE id = $1`, activityID).Scan(&version, &status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return detail, domain.ErrNotFound
		}
		return detail, domain.ErrUnavailable
	}
	if version != expectedVersion {
		return detail, domain.ErrVersionConflict
	}
	if status != domain.StatusCompleted && status != domain.StatusCancelled {
		return detail, domain.ErrConflict
	}
	tag, err := tx.Exec(ctx, `UPDATE activities SET status = 'archived', updated_by = $2 WHERE id = $1 AND version = $3`, activityID, actorID, expectedVersion)
	if err != nil {
		return detail, domain.ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return detail, domain.ErrVersionConflict
	}
	return LoadDetail(ctx, tx, "a.id = $1::uuid", activityID, viewer, &actorID, true)
}

func AddOrganizer(ctx context.Context, tx pgx.Tx, actorID, activityID, targetUserID string) (domain.Organizer, error) {
	var org domain.Organizer
	var eligible bool
	var loginName, displayName string
	err := tx.QueryRow(ctx, `SELECT u.status = 'active' AND COALESCE(m.status = 'active', false), u.login_name, u.display_name
		FROM users u LEFT JOIN memberships m ON m.user_id = u.id WHERE u.id = $1`, targetUserID).Scan(&eligible, &loginName, &displayName)
	if errors.Is(err, pgx.ErrNoRows) {
		return org, domain.ErrNotFound
	}
	if err != nil {
		return org, domain.ErrUnavailable
	}
	if !eligible {
		return org, domain.ErrNotEligible
	}
	err = tx.QueryRow(ctx, `INSERT INTO activity_organizers (activity_id, user_id, assigned_by)
		VALUES ($1, $2, $3) RETURNING id::text, assigned_at`, activityID, targetUserID, actorID).Scan(&org.ID, &org.AssignedAt)
	if IsPgCode(err, "23505") {
		return org, domain.ErrConflict
	}
	if err != nil {
		return org, domain.ErrUnavailable
	}
	org.UserID = targetUserID
	org.LoginName = loginName
	org.DisplayName = displayName
	return org, nil
}

func RevokeOrganizer(ctx context.Context, tx pgx.Tx, actorID, activityID, targetUserID, reason string) error {
	tag, err := tx.Exec(ctx, `UPDATE activity_organizers SET
		revoked_at = clock_timestamp(), revoked_by = $3, revoke_source = 'web', revoke_reason = $4
	WHERE activity_id = $1 AND user_id = $2 AND revoked_at IS NULL`, activityID, targetUserID, actorID, reason)
	if err != nil {
		return domain.ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

// Closed sessions and revoked manual marks still refer to the checkpoint's original rules.
// 已关闭的场次和已撤销的补签仍关联节点的原始规则。
const checkpointHasHistory = `(EXISTS (
	SELECT FROM activity_checkin_sessions s WHERE s.activity_id = c.activity_id AND s.checkpoint_id = c.id
) OR EXISTS (
	SELECT FROM activity_attendance m WHERE m.activity_id = c.activity_id AND m.checkpoint_id = c.id
))`

// RunActivityWrite holds the activity lock across validation and mutation, including concurrent session opens.
// RunActivityWrite 持有活动行锁，校验与写入期间其他事务不能开启签到场次。
func checkpointWriteState(ctx context.Context, tx pgx.Tx, activityID, checkpointID string, deleting bool) (bool, error) {
	var status string
	var history, active, last bool
	err := tx.QueryRow(ctx, `SELECT a.status,
		c.id IS NOT NULL AND `+checkpointHasHistory+`,
		$3::boolean AND EXISTS (SELECT FROM activity_checkin_sessions s WHERE s.checkpoint_id = c.id AND s.status IN ('open', 'paused')),
		$3::boolean AND NOT EXISTS (SELECT FROM activity_current_checkpoints other WHERE other.activity_id = a.id AND other.id <> c.id)
	FROM activities a
	LEFT JOIN activity_current_checkpoints c ON c.activity_id = a.id AND c.id = NULLIF($2, '')::uuid
	WHERE a.id = $1 AND ($2 = '' OR c.id IS NOT NULL)`, activityID, checkpointID, deleting).Scan(&status, &history, &active, &last)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	if err != nil {
		return false, domain.ErrUnavailable
	}
	if status == domain.StatusArchived || status == domain.StatusCancelled {
		return false, domain.ErrConflict
	}
	if active {
		return false, domain.ErrCheckpointActive
	}
	if last {
		return false, domain.ErrLastCheckpoint
	}
	return history, nil
}

func DeleteCheckpoint(ctx context.Context, tx pgx.Tx, activityID, checkpointID string) error {
	history, err := checkpointWriteState(ctx, tx, activityID, checkpointID, true)
	if err != nil {
		return err
	}
	query := `DELETE FROM activity_checkpoints WHERE id = $1 AND activity_id = $2`
	if history {
		query = `UPDATE activity_checkpoints SET deleted_at = clock_timestamp(), updated_at = clock_timestamp()
			WHERE id = $1 AND activity_id = $2 AND deleted_at IS NULL`
	}
	tag, err := tx.Exec(ctx, query, checkpointID, activityID)
	if err != nil {
		return domain.ErrUnavailable
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func UpsertCheckpoint(ctx context.Context, tx pgx.Tx, activityID, checkpointID string, in domain.CheckpointInput) (domain.Checkpoint, error) {
	var cp domain.Checkpoint
	history, err := checkpointWriteState(ctx, tx, activityID, checkpointID, false)
	if err != nil {
		return cp, err
	}
	if checkpointID == "" {
		err := tx.QueryRow(ctx, `INSERT INTO activity_checkpoints (
			activity_id, kind, title, sort_order, required_for_completion,
			allow_qr, allow_code, require_passkey, require_registration,
			rotation_seconds, grace_seconds, opens_at, closes_at, late_after
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		RETURNING id::text, activity_id::text, kind, title, sort_order, required_for_completion,
			allow_qr, allow_code, require_passkey, require_registration,
			rotation_seconds, grace_seconds, opens_at, closes_at, late_after`,
			activityID, in.Kind, in.Title, in.SortOrder, in.RequiredForCompletion,
			in.AllowQR, in.AllowCode, in.RequirePasskey, in.RequireRegistration,
			in.RotationSeconds, in.GraceSeconds, in.OpensAt, in.ClosesAt, in.LateAfter,
		).Scan(&cp.ID, &cp.ActivityID, &cp.Kind, &cp.Title, &cp.SortOrder, &cp.RequiredForCompletion,
			&cp.AllowQR, &cp.AllowCode, &cp.RequirePasskey, &cp.RequireRegistration,
			&cp.RotationSeconds, &cp.GraceSeconds, &cp.OpensAt, &cp.ClosesAt, &cp.LateAfter)
		if err != nil {
			return cp, domain.ErrUnavailable
		}
		return cp, nil
	}
	err = tx.QueryRow(ctx, `UPDATE activity_checkpoints SET
		kind = $3, title = $4, sort_order = $5, required_for_completion = $6,
		allow_qr = $7, allow_code = $8, require_passkey = $9, require_registration = $10,
		rotation_seconds = $11, grace_seconds = $12, opens_at = $13, closes_at = $14, late_after = $15,
		updated_at = clock_timestamp()
	WHERE id = $1 AND activity_id = $2 AND (NOT $16 OR
		(kind, title, sort_order, required_for_completion, allow_qr, allow_code, require_passkey,
			require_registration, grace_seconds, opens_at, closes_at, late_after)
		IS NOT DISTINCT FROM ($3, $4, $5, $6, $7, $8, $9, $10, $12, $13, $14, $15))
	RETURNING id::text, activity_id::text, kind, title, sort_order, required_for_completion,
		allow_qr, allow_code, require_passkey, require_registration,
		rotation_seconds, grace_seconds, opens_at, closes_at, late_after`,
		checkpointID, activityID, in.Kind, in.Title, in.SortOrder, in.RequiredForCompletion,
		in.AllowQR, in.AllowCode, in.RequirePasskey, in.RequireRegistration,
		in.RotationSeconds, in.GraceSeconds, in.OpensAt, in.ClosesAt, in.LateAfter, history,
	).Scan(&cp.ID, &cp.ActivityID, &cp.Kind, &cp.Title, &cp.SortOrder, &cp.RequiredForCompletion,
		&cp.AllowQR, &cp.AllowCode, &cp.RequirePasskey, &cp.RequireRegistration,
		&cp.RotationSeconds, &cp.GraceSeconds, &cp.OpensAt, &cp.ClosesAt, &cp.LateAfter)
	if errors.Is(err, pgx.ErrNoRows) {
		return cp, domain.ErrCheckpointHistory
	}
	if err != nil {
		return cp, domain.ErrUnavailable
	}
	cp.HasHistory = history
	return cp, nil
}
