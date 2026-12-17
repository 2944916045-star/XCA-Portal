package activitysql

import (
	"context"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/jackc/pgx/v5"
)

// Register creates or reactivates a registration while honoring waitlist ordering and capacity limits.
// Register 在锁定活动行的单事务内校验资格、时间与容量，优先递补已有合法候补后再接纳新报名。
func Register(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, userID, activityID string) (domain.Registration, error) {
	var reg domain.Registration
	var status, visibility, eligibility string
	var startsAt, endsAt time.Time
	var opensAt, closesAt *time.Time
	var capacity *int
	var waitlistEnabled bool
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT status, visibility, eligibility, starts_at, ends_at,
		registration_opens_at, registration_closes_at, capacity, waitlist_enabled, clock_timestamp()
		FROM activities WHERE id = $1`, activityID).Scan(
		&status, &visibility, &eligibility, &startsAt, &endsAt,
		&opensAt, &closesAt, &capacity, &waitlistEnabled, &now,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return reg, domain.ErrNotFound
		}
		return reg, domain.ErrUnavailable
	}
	if err := domain.EvaluateRegistrationAccess(status, visibility, eligibility, now, startsAt, endsAt, opensAt, closesAt, viewer); err != nil {
		return reg, err
	}

	var existingID, existingStatus string
	err := tx.QueryRow(ctx, `SELECT id::text, status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2 FOR UPDATE`, activityID, userID).Scan(&existingID, &existingStatus)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return reg, domain.ErrUnavailable
	}
	if err == nil {
		switch existingStatus {
		case domain.RegRegistered, domain.RegWaitlisted:
			return reg, domain.ErrConflict
		case domain.RegRejected:
			return reg, domain.ErrNotEligible
		}
	}

	// Drain any eligible waitlisted entries into available seats before admitting a newcomer.
	// 新报名者进入前先按既定顺序递补已有合法候补人员，禁止新报名越过既有候补队列。
	if waitlistEnabled {
		if err := PromoteEligibleWaitlisted(ctx, tx, activityID, capacity); err != nil {
			return reg, err
		}
	}

	var registeredCount int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM activity_registrations WHERE activity_id = $1 AND status = 'registered'`, activityID).Scan(&registeredCount); err != nil {
		return reg, domain.ErrUnavailable
	}

	targetStatus := domain.RegRegistered
	var waitlistSeq *int64
	if capacity != nil && registeredCount >= *capacity {
		if !waitlistEnabled {
			return reg, domain.ErrCapacityFull
		}
		targetStatus = domain.RegWaitlisted
		var seq int64
		if err := tx.QueryRow(ctx, `SELECT nextval('activity_registration_waitlist_seq')`).Scan(&seq); err != nil {
			return reg, domain.ErrUnavailable
		}
		waitlistSeq = &seq
	}

	if existingID == "" {
		if _, err := tx.Exec(ctx, `INSERT INTO activity_registrations (
			activity_id, user_id, status, waitlist_seq, registered_at, updated_at, updated_by
		) VALUES ($1, $2, $3, $4, clock_timestamp(), clock_timestamp(), $2)`,
			activityID, userID, targetStatus, waitlistSeq); err != nil {
			if IsPgCode(err, "23505") {
				return reg, domain.ErrConflict
			}
			return reg, domain.ErrUnavailable
		}
	} else {
		if _, err := tx.Exec(ctx, `UPDATE activity_registrations SET
			status = $2, waitlist_seq = $3, registered_at = clock_timestamp(),
			promoted_at = NULL, cancelled_at = NULL, updated_at = clock_timestamp(),
			updated_by = $4, note = NULL
		WHERE id = $1`, existingID, targetStatus, waitlistSeq, userID); err != nil {
			return reg, domain.ErrUnavailable
		}
	}
	loaded, err := LoadUserRegistration(ctx, tx, activityID, userID)
	if err != nil || loaded == nil {
		return reg, domain.ErrUnavailable
	}
	return *loaded, nil
}

// CancelRegistration cancels the caller's active registration and deterministically promotes eligible waitlisted users.
// CancelRegistration 取消本人报名，并在同一事务内按稳定顺序递补符合资格的候补参与者。
func CancelRegistration(ctx context.Context, tx pgx.Tx, userID, activityID string) (domain.Registration, error) {
	var reg domain.Registration
	var status string
	var capacity *int
	var waitlistEnabled bool
	if err := tx.QueryRow(ctx, `SELECT status, capacity, waitlist_enabled FROM activities WHERE id = $1`, activityID).Scan(&status, &capacity, &waitlistEnabled); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return reg, domain.ErrNotFound
		}
		return reg, domain.ErrUnavailable
	}
	if status == domain.StatusCompleted || status == domain.StatusArchived {
		return reg, domain.ErrConflict
	}
	var regID, regStatus string
	err := tx.QueryRow(ctx, `SELECT id::text, status FROM activity_registrations WHERE activity_id = $1 AND user_id = $2 FOR UPDATE`, activityID, userID).Scan(&regID, &regStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return reg, domain.ErrNotFound
	}
	if err != nil {
		return reg, domain.ErrUnavailable
	}
	if regStatus != domain.RegRegistered && regStatus != domain.RegWaitlisted {
		return reg, domain.ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE activity_registrations SET
		status = 'cancelled', waitlist_seq = NULL, cancelled_at = clock_timestamp(),
		updated_at = clock_timestamp(), updated_by = $2
	WHERE id = $1`, regID, userID); err != nil {
		return reg, domain.ErrUnavailable
	}
	if regStatus == domain.RegRegistered && waitlistEnabled && status == domain.StatusPublished {
		if err := PromoteEligibleWaitlisted(ctx, tx, activityID, capacity); err != nil {
			return reg, err
		}
	}
	loaded, err := LoadUserRegistration(ctx, tx, activityID, userID)
	if err != nil || loaded == nil {
		return reg, domain.ErrUnavailable
	}
	return *loaded, nil
}

// PromoteEligibleWaitlisted fills all open capacity slots with currently eligible waitlisted accounts in strict FIFO order.
// PromoteEligibleWaitlisted 按候补顺序重新核验账户、成员与活动可见性资格，依次递补空余名额。
func PromoteEligibleWaitlisted(ctx context.Context, tx pgx.Tx, activityID string, capacity *int) error {
	slots := -1
	if capacity != nil {
		var current int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM activity_registrations WHERE activity_id = $1 AND status = 'registered'`, activityID).Scan(&current); err != nil {
			return domain.ErrUnavailable
		}
		slots = *capacity - current
		if slots <= 0 {
			return nil
		}
	}

	// Lock candidate registration rows in deterministic waitlist order without inverting the users -> activities lock hierarchy.
	// 仅对候补报名行加锁并核验当前有效账户、成员及可见性资格，避免反向锁定 users 导致死锁。
	var rows pgx.Rows
	var err error
	if slots < 0 {
		rows, err = tx.Query(ctx, `SELECT r.id::text FROM activity_registrations r
			JOIN users u ON u.id = r.user_id
			JOIN activities a ON a.id = r.activity_id
			LEFT JOIN memberships m ON m.user_id = r.user_id AND m.status = 'active'
			WHERE r.activity_id = $1 AND r.status = 'waitlisted' AND a.status = 'published' AND u.status = 'active'
			  AND ((a.visibility <> 'member' AND a.eligibility = 'authenticated') OR m.user_id IS NOT NULL)
			ORDER BY r.waitlist_seq ASC, r.id ASC FOR UPDATE OF r`, activityID)
	} else {
		rows, err = tx.Query(ctx, `SELECT r.id::text FROM activity_registrations r
			JOIN users u ON u.id = r.user_id
			JOIN activities a ON a.id = r.activity_id
			LEFT JOIN memberships m ON m.user_id = r.user_id AND m.status = 'active'
			WHERE r.activity_id = $1 AND r.status = 'waitlisted' AND a.status = 'published' AND u.status = 'active'
			  AND ((a.visibility <> 'member' AND a.eligibility = 'authenticated') OR m.user_id IS NOT NULL)
			ORDER BY r.waitlist_seq ASC, r.id ASC LIMIT $2 FOR UPDATE OF r`, activityID, slots)
	}
	if err != nil {
		return domain.ErrUnavailable
	}
	var promoteIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return domain.ErrUnavailable
		}
		promoteIDs = append(promoteIDs, id)
	}
	if rows.Err() != nil {
		rows.Close()
		return domain.ErrUnavailable
	}
	rows.Close()

	for _, id := range promoteIDs {
		if _, err := tx.Exec(ctx, `UPDATE activity_registrations SET
			status = 'registered', waitlist_seq = NULL, promoted_at = clock_timestamp(), updated_at = clock_timestamp()
		WHERE id = $1`, id); err != nil {
			return domain.ErrUnavailable
		}
	}
	return nil
}

func ListRegistrations(ctx context.Context, tx pgx.Tx, activityID, statusFilter string) ([]domain.AdminRegistration, error) {
	items := []domain.AdminRegistration{}
	rows, err := tx.Query(ctx, `SELECT
		r.id::text, r.activity_id::text, r.user_id::text, r.status,
		CASE WHEN r.status = 'waitlisted' THEN (
			SELECT count(*)::int FROM activity_registrations w
			WHERE w.activity_id = r.activity_id AND w.status = 'waitlisted'
			  AND (w.waitlist_seq < r.waitlist_seq OR (w.waitlist_seq = r.waitlist_seq AND w.id <= r.id))
		) END,
		r.registered_at, r.promoted_at, r.cancelled_at, r.note,
		u.login_name, u.display_name,
		(SELECT count(*)::int FROM activity_current_attendance att WHERE att.activity_id = r.activity_id AND att.user_id = r.user_id AND att.status = 'valid')
	FROM activity_registrations r
	JOIN users u ON u.id = r.user_id
	WHERE r.activity_id = $1 AND ($2 = '' OR r.status = $2)
	ORDER BY CASE r.status WHEN 'registered' THEN 0 WHEN 'waitlisted' THEN 1 WHEN 'cancelled' THEN 2 ELSE 3 END,
		r.waitlist_seq ASC NULLS LAST, r.registered_at ASC, r.id ASC`, activityID, statusFilter)
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.AdminRegistration
		if err := rows.Scan(
			&item.ID, &item.ActivityID, &item.UserID, &item.Status, &item.WaitlistPosition,
			&item.RegisteredAt, &item.PromotedAt, &item.CancelledAt, &item.Note,
			&item.LoginName, &item.DisplayName, &item.AttendanceCount,
		); err != nil {
			return nil, domain.ErrUnavailable
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		return nil, domain.ErrUnavailable
	}
	return items, nil
}

// AdjustRegistration enforces target eligibility, activity lifecycle, waitlist policy, and strict capacity bounds.
// AdjustRegistration 校验目标用户参与资格、活动状态、候补策略与容量上限，调整释放名额时同步递补候补队列。
func AdjustRegistration(ctx context.Context, tx pgx.Tx, actorID, activityID, targetUserID, targetStatus, reason string) (domain.AdminRegistration, error) {
	var out domain.AdminRegistration
	if _, err := tx.Exec(ctx, `SELECT set_config('xca.activity_admin_registration', '1', true)`); err != nil {
		return out, domain.ErrUnavailable
	}
	var actStatus, visibility, eligibility string
	var capacity *int
	var waitlistEnabled bool
	if err := tx.QueryRow(ctx, `SELECT status, visibility, eligibility, capacity, waitlist_enabled FROM activities WHERE id = $1`, activityID).Scan(
		&actStatus, &visibility, &eligibility, &capacity, &waitlistEnabled,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, domain.ErrUnavailable
	}
	if actStatus == domain.StatusArchived || actStatus == domain.StatusDraft {
		return out, domain.ErrConflict
	}
	if (targetStatus == domain.RegRegistered || targetStatus == domain.RegWaitlisted) && actStatus != domain.StatusPublished {
		return out, domain.ErrConflict
	}
	if targetStatus == domain.RegWaitlisted && !waitlistEnabled {
		return out, domain.ErrConflict
	}

	var loginName, displayName, userStatus string
	var isActiveMember bool
	if err := tx.QueryRow(ctx, `SELECT u.login_name, u.display_name, u.status, COALESCE(m.status = 'active', false)
		FROM users u LEFT JOIN memberships m ON m.user_id = u.id WHERE u.id = $1`, targetUserID).Scan(
		&loginName, &displayName, &userStatus, &isActiveMember,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, domain.ErrNotFound
		}
		return out, domain.ErrUnavailable
	}
	if targetStatus == domain.RegRegistered || targetStatus == domain.RegWaitlisted {
		targetViewer := domain.Viewer{Authenticated: userStatus == "active", IsActiveMember: isActiveMember}
		if !domain.CanParticipate(visibility, eligibility, targetViewer) {
			return out, domain.ErrNotEligible
		}
	}

	var prevID, prevStatus string
	var prevWaitlistSeq *int64
	err := tx.QueryRow(ctx, `SELECT id::text, status, waitlist_seq FROM activity_registrations WHERE activity_id = $1 AND user_id = $2 FOR UPDATE`, activityID, targetUserID).Scan(&prevID, &prevStatus, &prevWaitlistSeq)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, domain.ErrUnavailable
	}
	if targetStatus == domain.RegRegistered && prevStatus != domain.RegRegistered && capacity != nil {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM activity_registrations WHERE activity_id = $1 AND status = 'registered'`, activityID).Scan(&count); err != nil {
			return out, domain.ErrUnavailable
		}
		if count >= *capacity {
			return out, domain.ErrCapacityFull
		}
		// Enforce FIFO waitlist priority so neither a newcomer nor a later waitlisted user jumps ahead of eligible earlier candidates.
		// 校验候补先来后到顺序，禁止新参与者或排在后面的候补人员在名额受限时越过前方合格候补。
		if waitlistEnabled && actStatus == domain.StatusPublished {
			var ahead int
			var aheadErr error
			if prevStatus == domain.RegWaitlisted && prevWaitlistSeq != nil {
				aheadErr = tx.QueryRow(ctx, `SELECT count(*)::int FROM activity_registrations r
					JOIN users u ON u.id = r.user_id
					JOIN activities a ON a.id = r.activity_id
					LEFT JOIN memberships m ON m.user_id = r.user_id AND m.status = 'active'
					WHERE r.activity_id = $1 AND r.status = 'waitlisted' AND r.user_id <> $2
					  AND u.status = 'active'
					  AND ((a.visibility <> 'member' AND a.eligibility = 'authenticated') OR m.user_id IS NOT NULL)
					  AND (r.waitlist_seq < $3 OR (r.waitlist_seq = $3 AND r.id < $4::uuid))`,
					activityID, targetUserID, *prevWaitlistSeq, prevID).Scan(&ahead)
			} else {
				aheadErr = tx.QueryRow(ctx, `SELECT count(*)::int FROM activity_registrations r
					JOIN users u ON u.id = r.user_id
					JOIN activities a ON a.id = r.activity_id
					LEFT JOIN memberships m ON m.user_id = r.user_id AND m.status = 'active'
					WHERE r.activity_id = $1 AND r.status = 'waitlisted' AND r.user_id <> $2
					  AND u.status = 'active'
					  AND ((a.visibility <> 'member' AND a.eligibility = 'authenticated') OR m.user_id IS NOT NULL)`,
					activityID, targetUserID).Scan(&ahead)
			}
			if aheadErr != nil {
				return out, domain.ErrUnavailable
			}
			if count+ahead >= *capacity {
				return out, domain.ErrConflict
			}
		}
	}

	var waitlistSeq *int64
	if targetStatus == domain.RegWaitlisted {
		var seq int64
		if err := tx.QueryRow(ctx, `SELECT nextval('activity_registration_waitlist_seq')`).Scan(&seq); err != nil {
			return out, domain.ErrUnavailable
		}
		waitlistSeq = &seq
	}
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := tx.Exec(ctx, `INSERT INTO activity_registrations (
			activity_id, user_id, status, waitlist_seq, registered_at, updated_at, updated_by, note
		) VALUES ($1, $2, $3, $4, clock_timestamp(), clock_timestamp(), $5, $6)`,
			activityID, targetUserID, targetStatus, waitlistSeq, actorID, reason); err != nil {
			return out, domain.ErrUnavailable
		}
	} else {
		if prevStatus == targetStatus {
			return out, domain.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE activity_registrations SET
			status = $3, waitlist_seq = $4,
			promoted_at = CASE WHEN $3 = 'registered' AND status = 'waitlisted' THEN clock_timestamp() ELSE promoted_at END,
			cancelled_at = CASE WHEN $3 IN ('cancelled', 'rejected') THEN clock_timestamp() ELSE NULL END,
			updated_at = clock_timestamp(), updated_by = $5, note = $6
		WHERE activity_id = $1 AND user_id = $2`,
			activityID, targetUserID, targetStatus, waitlistSeq, actorID, reason); err != nil {
			return out, domain.ErrUnavailable
		}
	}
	if prevStatus == domain.RegRegistered && targetStatus != domain.RegRegistered && waitlistEnabled && actStatus == domain.StatusPublished {
		if err := PromoteEligibleWaitlisted(ctx, tx, activityID, capacity); err != nil {
			return out, err
		}
	}
	loaded, err := LoadUserRegistration(ctx, tx, activityID, targetUserID)
	if err != nil || loaded == nil {
		return out, domain.ErrUnavailable
	}
	out.Registration = *loaded
	out.LoginName = loginName
	out.DisplayName = displayName
	_ = tx.QueryRow(ctx, `SELECT count(*)::int FROM activity_current_attendance WHERE activity_id = $1 AND user_id = $2 AND status = 'valid'`, activityID, targetUserID).Scan(&out.AttendanceCount)
	return out, nil
}
