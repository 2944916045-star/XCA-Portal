package activitysql

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func IsPgCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}

func activityWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgErr.Code == "23505" {
			return domain.ErrConflict
		}
		if pgErr.ConstraintName == "activities_categories_check" {
			return domain.ErrInvalid
		}
	}
	return domain.ErrUnavailable
}

func ListCategories(ctx context.Context, tx pgx.Tx) ([]domain.ActivityCategoryPreset, error) {
	rows, err := tx.Query(ctx, `SELECT code, name_zh, name_en FROM activity_categories ORDER BY created_at, code`)
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.ActivityCategoryPreset])
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	return items, nil
}

func ListPublic(ctx context.Context, tx pgx.Tx, viewer domain.Viewer, userID *string, f domain.PublicFilter) ([]domain.ActivitySummary, error) {
	items := []domain.ActivitySummary{}
	orderBy := "a.starts_at ASC, a.id ASC"
	if f.Sort == "starts_desc" || (f.Sort == "" && f.Scope == "past") {
		orderBy = "a.starts_at DESC, a.id DESC"
	}
	rows, err := tx.Query(ctx, `SELECT
		a.id::text, a.slug, a.title, a.summary, a.cover_url, a.categories, a.department_slug,
		a.organizer_label, a.format, a.location, a.starts_at, a.ends_at,
		a.registration_opens_at, a.registration_closes_at, a.visibility, a.eligibility,
		a.featured, a.capacity, a.waitlist_enabled, a.status, a.version,
		(SELECT count(*) FROM activity_registrations r WHERE r.activity_id = a.id AND r.status = 'registered')::int,
		(SELECT count(*) FROM activity_registrations r WHERE r.activity_id = a.id AND r.status = 'waitlisted')::int,
		EXISTS (SELECT 1 FROM activity_checkin_sessions s WHERE s.activity_id = a.id AND s.status = 'open'),
		(SELECT r.status FROM activity_registrations r WHERE r.activity_id = a.id AND r.user_id = $1::uuid),
		($2::boolean OR EXISTS (
			SELECT 1 FROM activity_organizers o WHERE o.activity_id = a.id AND o.user_id = $1::uuid AND o.revoked_at IS NULL AND $3::boolean
		)),
		statement_timestamp()
	FROM activities a
	WHERE a.status <> 'draft'
	  AND (
		a.visibility = 'public'
		OR (a.visibility = 'authenticated' AND $1::uuid IS NOT NULL)
		OR (a.visibility = 'member' AND ($3::boolean OR $2::boolean))
		OR $2::boolean
		OR EXISTS (SELECT 1 FROM activity_organizers o WHERE o.activity_id = a.id AND o.user_id = $1::uuid AND o.revoked_at IS NULL AND $3::boolean)
	  )
	  AND ($4 = '' OR a.categories @> ARRAY[$4]::text[])
	  AND (NOT $5::boolean OR a.featured)
	  AND ($6 = '' OR strpos(lower(a.title), lower($6)) > 0 OR strpos(lower(a.summary), lower($6)) > 0 OR strpos(lower(a.organizer_label), lower($6)) > 0)
	  AND (
		$7 = '' OR $7 = 'all'
		OR ($7 = 'upcoming' AND a.status = 'published' AND a.starts_at > statement_timestamp())
		OR ($7 = 'ongoing' AND a.status = 'published' AND a.starts_at <= statement_timestamp() AND a.ends_at >= statement_timestamp())
		OR ($7 = 'past' AND (a.status IN ('completed', 'cancelled', 'archived') OR a.ends_at < statement_timestamp()))
	  )
	ORDER BY `+orderBy+` LIMIT $8`, userID, viewer.IsGlobalAdmin, viewer.IsActiveMember, f.Category, f.Featured, strings.TrimSpace(f.Q), f.Scope, f.Limit)
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.ActivitySummary
		var now time.Time
		if err := rows.Scan(
			&item.ID, &item.Slug, &item.Title, &item.Summary, &item.CoverURL, &item.Categories, &item.DepartmentSlug,
			&item.OrganizerLabel, &item.Format, &item.Location, &item.StartsAt, &item.EndsAt,
			&item.RegistrationOpensAt, &item.RegistrationClosesAt, &item.Visibility, &item.Eligibility,
			&item.Featured, &item.Capacity, &item.WaitlistEnabled, &item.Status, &item.Version,
			&item.RegisteredCount, &item.WaitlistedCount, &item.PulseOpen, &item.MyRegistrationStatus,
			&item.CanManage, &now,
		); err != nil {
			return nil, domain.ErrUnavailable
		}
		item.RegistrationOpen = domain.IsRegistrationOpen(now, item.Status, item.StartsAt, item.EndsAt, item.RegistrationOpensAt, item.RegistrationClosesAt)
		item.Ongoing = item.Status == domain.StatusPublished && !now.Before(item.StartsAt) && !now.After(item.EndsAt)
		items = append(items, item)
	}
	if rows.Err() != nil {
		return nil, domain.ErrUnavailable
	}
	return items, nil
}

func LoadDetail(ctx context.Context, tx pgx.Tx, whereClause, arg string, viewer domain.Viewer, userID *string, adminView bool) (domain.ActivityDetail, error) {
	var out domain.ActivityDetail
	var speakersRaw, agendaRaw, resourcesRaw []byte
	var onlineURL *string
	var isOrg bool
	var now time.Time
	err := tx.QueryRow(ctx, `SELECT
		a.id::text, a.slug, a.title, a.summary, a.description_md, a.cover_url, a.categories, a.department_slug,
		a.organizer_label, a.speakers, a.format, a.location, a.online_url, a.online_access_policy,
		a.starts_at, a.ends_at, a.registration_opens_at, a.registration_closes_at,
		a.visibility, a.eligibility, a.featured, a.capacity, a.waitlist_enabled,
		a.agenda, a.resources, a.recap_md, a.status, a.version,
		a.published_at, a.completed_at, a.cancelled_at, a.archived_at, a.created_at, a.updated_at,
		(SELECT count(*) FROM activity_registrations r WHERE r.activity_id = a.id AND r.status = 'registered')::int,
		(SELECT count(*) FROM activity_registrations r WHERE r.activity_id = a.id AND r.status = 'waitlisted')::int,
		(SELECT count(DISTINCT att.user_id) FROM activity_current_attendance att WHERE att.activity_id = a.id AND att.status = 'valid')::int,
		EXISTS (SELECT 1 FROM activity_checkin_sessions s WHERE s.activity_id = a.id AND s.status = 'open'),
		(SELECT r.status FROM activity_registrations r WHERE r.activity_id = a.id AND r.user_id = $2::uuid),
		EXISTS (SELECT 1 FROM activity_organizers o WHERE o.activity_id = a.id AND o.user_id = $2::uuid AND o.revoked_at IS NULL AND $3::boolean),
		(SELECT p.expires_at FROM activity_projection_tokens p WHERE p.activity_id = a.id AND p.revoked_at IS NULL AND p.expires_at > statement_timestamp() LIMIT 1),
		statement_timestamp()
	FROM activities a WHERE `+whereClause, arg, userID, viewer.IsActiveMember).Scan(
		&out.ID, &out.Slug, &out.Title, &out.Summary, &out.DescriptionMD, &out.CoverURL, &out.Categories, &out.DepartmentSlug,
		&out.OrganizerLabel, &speakersRaw, &out.Format, &out.Location, &onlineURL, &out.OnlineAccessPolicy,
		&out.StartsAt, &out.EndsAt, &out.RegistrationOpensAt, &out.RegistrationClosesAt,
		&out.Visibility, &out.Eligibility, &out.Featured, &out.Capacity, &out.WaitlistEnabled,
		&agendaRaw, &resourcesRaw, &out.RecapMD, &out.Status, &out.Version,
		&out.PublishedAt, &out.CompletedAt, &out.CancelledAt, &out.ArchivedAt, &out.CreatedAt, &out.UpdatedAt,
		&out.RegisteredCount, &out.WaitlistedCount, &out.AttendanceCount, &out.PulseOpen, &out.MyRegistrationStatus,
		&isOrg, &out.ProjectionExpiresAt, &now,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, domain.ErrNotFound
	}
	if err != nil {
		return out, domain.ErrUnavailable
	}
	v := viewer
	v.IsOrganizer = isOrg
	out.CanManage = v.Authenticated && (v.IsGlobalAdmin || (isOrg && v.IsActiveMember))
	if adminView && !out.CanManage {
		return out, domain.ErrForbidden
	}
	if !adminView && !domain.CanViewActivity(out.Visibility, out.Status, v) {
		return out, domain.ErrNotFound
	}
	if domain.CanSeeOnlineURL(out.Visibility, out.Status, out.OnlineAccessPolicy, v, out.MyRegistrationStatus) {
		out.OnlineURL = onlineURL
	}
	if adminView {
		out.HasProjectionToken = out.ProjectionExpiresAt != nil
	} else {
		out.HasProjectionToken = false
		out.ProjectionExpiresAt = nil
	}
	if json.Unmarshal(speakersRaw, &out.Speakers) != nil || out.Speakers == nil {
		out.Speakers = []domain.Speaker{}
	}
	if json.Unmarshal(agendaRaw, &out.Agenda) != nil || out.Agenda == nil {
		out.Agenda = []domain.AgendaItem{}
	}
	if json.Unmarshal(resourcesRaw, &out.Resources) != nil || out.Resources == nil {
		out.Resources = []domain.ResourceLink{}
	}
	out.RegistrationOpen = domain.IsRegistrationOpen(now, out.Status, out.StartsAt, out.EndsAt, out.RegistrationOpensAt, out.RegistrationClosesAt)
	out.Ongoing = out.Status == domain.StatusPublished && !now.Before(out.StartsAt) && !now.After(out.EndsAt)
	out.EligibleForRegister = domain.CanParticipate(out.Visibility, out.Eligibility, v)

	out.Checkpoints = []domain.Checkpoint{}
	cpRows, err := tx.Query(ctx, `SELECT
		c.id::text, c.activity_id::text, c.kind, c.title, c.sort_order, c.required_for_completion,
		c.allow_qr, c.allow_code, c.require_passkey, c.require_registration,
		c.rotation_seconds, c.grace_seconds, c.opens_at, c.closes_at, c.late_after,
		(SELECT s.status FROM activity_checkin_sessions s WHERE s.checkpoint_id = c.id AND s.status IN ('open', 'paused') LIMIT 1),
		$2::boolean AND `+checkpointHasHistory+`
	FROM activity_current_checkpoints c WHERE c.activity_id = $1 ORDER BY c.sort_order ASC, c.created_at ASC, c.id ASC`, out.ID, adminView)
	if err != nil {
		return out, domain.ErrUnavailable
	}
	defer cpRows.Close()
	for cpRows.Next() {
		var cp domain.Checkpoint
		if err := cpRows.Scan(&cp.ID, &cp.ActivityID, &cp.Kind, &cp.Title, &cp.SortOrder, &cp.RequiredForCompletion,
			&cp.AllowQR, &cp.AllowCode, &cp.RequirePasskey, &cp.RequireRegistration,
			&cp.RotationSeconds, &cp.GraceSeconds, &cp.OpensAt, &cp.ClosesAt, &cp.LateAfter, &cp.SessionStatus, &cp.HasHistory); err != nil {
			return out, domain.ErrUnavailable
		}
		out.Checkpoints = append(out.Checkpoints, cp)
	}
	if cpRows.Err() != nil {
		return out, domain.ErrUnavailable
	}

	if adminView {
		out.Organizers = []domain.Organizer{}
		orgRows, err := tx.Query(ctx, `SELECT o.id::text, o.user_id::text, u.login_name, u.display_name, o.assigned_at
			FROM activity_organizers o JOIN users u ON u.id = o.user_id
			WHERE o.activity_id = $1 AND o.revoked_at IS NULL ORDER BY o.assigned_at ASC, o.id ASC`, out.ID)
		if err != nil {
			return out, domain.ErrUnavailable
		}
		defer orgRows.Close()
		for orgRows.Next() {
			var org domain.Organizer
			if err := orgRows.Scan(&org.ID, &org.UserID, &org.LoginName, &org.DisplayName, &org.AssignedAt); err != nil {
				return out, domain.ErrUnavailable
			}
			out.Organizers = append(out.Organizers, org)
		}
		if orgRows.Err() != nil {
			return out, domain.ErrUnavailable
		}
	}

	out.MyCheckpoints = []domain.CheckpointMark{}
	if userID != nil {
		reg, err := LoadUserRegistration(ctx, tx, out.ID, *userID)
		if err != nil {
			return out, err
		}
		out.Registration = reg
		marks, validCount, completed, err := LoadUserCheckpointMarks(ctx, tx, out.ID, *userID)
		if err != nil {
			return out, err
		}
		out.MyCheckpoints = marks
		out.MyAttendanceCount = validCount
		out.MyCompleted = completed
	}
	return out, nil
}

func ListManageable(ctx context.Context, tx pgx.Tx, userID string, isGlobalAdmin, isActiveMember bool, f domain.AdminFilter) ([]domain.ActivitySummary, error) {
	items := []domain.ActivitySummary{}
	var hasAnyOrganizer bool
	if !isGlobalAdmin && isActiveMember {
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM activity_organizers WHERE user_id = $1 AND revoked_at IS NULL)`, userID).Scan(&hasAnyOrganizer); err != nil {
			return nil, domain.ErrUnavailable
		}
	}
	if !isGlobalAdmin && !hasAnyOrganizer {
		return nil, domain.ErrForbidden
	}
	rows, err := tx.Query(ctx, `SELECT
		a.id::text, a.slug, a.title, a.summary, a.cover_url, a.categories, a.department_slug,
		a.organizer_label, a.format, a.location, a.starts_at, a.ends_at,
		a.registration_opens_at, a.registration_closes_at, a.visibility, a.eligibility,
		a.featured, a.capacity, a.waitlist_enabled, a.status, a.version,
		(SELECT count(*) FROM activity_registrations r WHERE r.activity_id = a.id AND r.status = 'registered')::int,
		(SELECT count(*) FROM activity_registrations r WHERE r.activity_id = a.id AND r.status = 'waitlisted')::int,
		EXISTS (SELECT 1 FROM activity_checkin_sessions s WHERE s.activity_id = a.id AND s.status = 'open'),
		(SELECT r.status FROM activity_registrations r WHERE r.activity_id = a.id AND r.user_id = $1::uuid),
		statement_timestamp()
	FROM activities a
	WHERE ($2::boolean OR EXISTS (
		SELECT 1 FROM activity_organizers o WHERE o.activity_id = a.id AND o.user_id = $1::uuid AND o.revoked_at IS NULL AND $3::boolean
	))
	  AND ($4 = '' OR a.status = $4)
	  AND ($5 = '' OR a.categories @> ARRAY[$5]::text[])
	  AND ($6 = '' OR strpos(lower(a.title), lower($6)) > 0 OR strpos(lower(a.slug), lower($6)) > 0)
	ORDER BY a.updated_at DESC, a.id DESC LIMIT $7`,
		userID, isGlobalAdmin, isActiveMember, f.Status, f.Category, strings.TrimSpace(f.Q), f.Limit)
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.ActivitySummary
		var now time.Time
		if err := rows.Scan(
			&item.ID, &item.Slug, &item.Title, &item.Summary, &item.CoverURL, &item.Categories, &item.DepartmentSlug,
			&item.OrganizerLabel, &item.Format, &item.Location, &item.StartsAt, &item.EndsAt,
			&item.RegistrationOpensAt, &item.RegistrationClosesAt, &item.Visibility, &item.Eligibility,
			&item.Featured, &item.Capacity, &item.WaitlistEnabled, &item.Status, &item.Version,
			&item.RegisteredCount, &item.WaitlistedCount, &item.PulseOpen, &item.MyRegistrationStatus, &now,
		); err != nil {
			return nil, domain.ErrUnavailable
		}
		item.RegistrationOpen = domain.IsRegistrationOpen(now, item.Status, item.StartsAt, item.EndsAt, item.RegistrationOpensAt, item.RegistrationClosesAt)
		item.Ongoing = item.Status == domain.StatusPublished && !now.Before(item.StartsAt) && !now.After(item.EndsAt)
		item.CanManage = true
		items = append(items, item)
	}
	if rows.Err() != nil {
		return nil, domain.ErrUnavailable
	}
	return items, nil
}

func ListAudit(ctx context.Context, tx pgx.Tx, activityID, operation string, limit int) (domain.AuditPage, error) {
	page := domain.AuditPage{Events: []domain.AuditEvent{}}
	rows, err := tx.Query(ctx, `SELECT
		id::text, occurred_at, correlation_id::text, operation, actor_source, actor_id::text,
		activity_id::text, target_type, target_id::text, target_user_id::text,
		before_state, after_state, reason
	FROM activity_audit_events
	WHERE ($1 = '' OR activity_id = NULLIF($1, '')::uuid)
	  AND ($2 = '' OR operation = $2)
	ORDER BY occurred_at DESC, id DESC LIMIT $3`, activityID, operation, limit)
	if err != nil {
		return page, domain.ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		var e domain.AuditEvent
		if err := rows.Scan(&e.ID, &e.OccurredAt, &e.CorrelationID, &e.Operation, &e.ActorSource, &e.ActorID,
			&e.ActivityID, &e.TargetType, &e.TargetID, &e.TargetUserID, &e.BeforeState, &e.AfterState, &e.Reason); err != nil {
			return page, domain.ErrUnavailable
		}
		page.Events = append(page.Events, e)
	}
	if rows.Err() != nil {
		return page, domain.ErrUnavailable
	}
	return page, nil
}

func LoadUserRegistration(ctx context.Context, tx pgx.Tx, activityID, userID string) (*domain.Registration, error) {
	var r domain.Registration
	err := tx.QueryRow(ctx, `SELECT
		r.id::text, r.activity_id::text, r.user_id::text, r.status,
		CASE WHEN r.status = 'waitlisted' THEN (
			SELECT count(*)::int FROM activity_registrations w
			WHERE w.activity_id = r.activity_id AND w.status = 'waitlisted'
			  AND (w.waitlist_seq < r.waitlist_seq OR (w.waitlist_seq = r.waitlist_seq AND w.id <= r.id))
		) END,
		r.registered_at, r.promoted_at, r.cancelled_at, r.note
	FROM activity_registrations r
	WHERE r.activity_id = $1 AND r.user_id = $2`, activityID, userID).Scan(
		&r.ID, &r.ActivityID, &r.UserID, &r.Status, &r.WaitlistPosition,
		&r.RegisteredAt, &r.PromotedAt, &r.CancelledAt, &r.Note,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, domain.ErrUnavailable
	}
	return &r, nil
}

func LoadUserCheckpointMarks(ctx context.Context, tx pgx.Tx, activityID, userID string) ([]domain.CheckpointMark, int, bool, error) {
	marks := []domain.CheckpointMark{}
	rows, err := tx.Query(ctx, `SELECT
		c.id::text, c.kind, c.title, c.required_for_completion,
		COALESCE(v.status, rev.status, 'pending'),
		COALESCE(v.verification_method, rev.verification_method),
		COALESCE(v.checked_in_at, rev.checked_in_at),
		COALESCE(v.is_late, false)
	FROM activity_current_checkpoints c
	LEFT JOIN LATERAL (
		SELECT status, verification_method, checked_in_at, is_late
		FROM activity_attendance
		WHERE checkpoint_id = c.id AND user_id = $2 AND status = 'valid'
		LIMIT 1
	) v ON true
	LEFT JOIN LATERAL (
		SELECT status, verification_method, checked_in_at
		FROM activity_attendance
		WHERE checkpoint_id = c.id AND user_id = $2 AND status = 'revoked'
		ORDER BY revoked_at DESC, id DESC LIMIT 1
	) rev ON v.status IS NULL
	WHERE c.activity_id = $1
	ORDER BY c.sort_order ASC, c.created_at ASC, c.id ASC`, activityID, userID)
	if err != nil {
		return nil, 0, false, domain.ErrUnavailable
	}
	defer rows.Close()
	validCount := 0
	requiredCount := 0
	requiredMet := 0
	for rows.Next() {
		var m domain.CheckpointMark
		if err := rows.Scan(&m.CheckpointID, &m.Kind, &m.Title, &m.Required, &m.Status, &m.VerificationMethod, &m.CheckedInAt, &m.IsLate); err != nil {
			return nil, 0, false, domain.ErrUnavailable
		}
		if m.Status == "valid" {
			validCount++
		}
		if m.Required {
			requiredCount++
			if m.Status == "valid" {
				requiredMet++
			}
		}
		marks = append(marks, m)
	}
	if rows.Err() != nil {
		return nil, 0, false, domain.ErrUnavailable
	}
	completed := requiredCount > 0 && requiredMet == requiredCount
	return marks, validCount, completed, nil
}

func LoadActivityPass(ctx context.Context, tx pgx.Tx, activityID, userID string) (domain.ActivityPass, error) {
	var pass domain.ActivityPass
	if err := tx.QueryRow(ctx, `SELECT a.id::text, a.slug, a.title, a.categories, a.location, a.starts_at, a.ends_at, a.status,
		u.id::text, u.display_name, u.login_name,
		(SELECT r.status FROM activity_registrations r WHERE r.activity_id = a.id AND r.user_id = u.id)
	FROM activities a, users u WHERE a.id = $1 AND u.id = $2 AND a.status <> 'draft'`, activityID, userID).Scan(
		&pass.ActivityID, &pass.ActivitySlug, &pass.ActivityTitle, &pass.Categories, &pass.Location,
		&pass.StartsAt, &pass.EndsAt, &pass.ActivityStatus,
		&pass.UserID, &pass.DisplayName, &pass.LoginName, &pass.RegistrationStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pass, domain.ErrNotFound
		}
		return pass, domain.ErrUnavailable
	}
	marks, _, completed, err := LoadUserCheckpointMarks(ctx, tx, activityID, userID)
	if err != nil {
		return pass, err
	}
	pass.Checkpoints = marks
	pass.Completed = completed
	for _, m := range marks {
		if m.Required {
			pass.RequiredCount++
			if m.Status == "valid" {
				pass.CompletedCount++
			}
		}
		if m.Status == "valid" && m.CheckedInAt != nil {
			if pass.FirstCheckedInAt == nil || m.CheckedInAt.Before(*pass.FirstCheckedInAt) {
				t := *m.CheckedInAt
				pass.FirstCheckedInAt = &t
			}
		}
	}
	return pass, nil
}

// GetActivityPass preserves a caller's own legitimate historical pass without exposing drafts or private links.
// GetActivityPass 保留调用方本人合法的历史参与凭证，不暴露草稿活动或私有链接。
func GetActivityPass(ctx context.Context, tx pgx.Tx, activityID, userID string) (domain.ActivityPass, error) {
	var hasParticipation bool
	if err := tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM activity_registrations WHERE activity_id = $1 AND user_id = $2)
		OR EXISTS (SELECT 1 FROM activity_current_attendance WHERE activity_id = $1 AND user_id = $2)`,
		activityID, userID).Scan(&hasParticipation); err != nil {
		return domain.ActivityPass{}, domain.ErrUnavailable
	}
	if !hasParticipation {
		return domain.ActivityPass{}, domain.ErrNotFound
	}
	return LoadActivityPass(ctx, tx, activityID, userID)
}

func GetPassport(ctx context.Context, tx pgx.Tx, userID string) (domain.PassportSummary, error) {
	summary := domain.PassportSummary{Items: []domain.PassportItem{}}
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT statement_timestamp()`).Scan(&now); err != nil {
		return summary, domain.ErrUnavailable
	}
	rows, err := tx.Query(ctx, `SELECT
		a.id::text, a.slug, a.title, a.categories, a.location, a.format, a.starts_at, a.ends_at, a.status,
		r.status,
		CASE WHEN r.status = 'waitlisted' THEN (
			SELECT count(*)::int FROM activity_registrations w
			WHERE w.activity_id = a.id AND w.status = 'waitlisted'
			  AND (w.waitlist_seq < r.waitlist_seq OR (w.waitlist_seq = r.waitlist_seq AND w.id <= r.id))
		) END,
		r.registered_at
	FROM activities a
	LEFT JOIN activity_registrations r ON r.activity_id = a.id AND r.user_id = $1
	WHERE a.status <> 'draft' AND (
		r.id IS NOT NULL
		OR EXISTS (SELECT 1 FROM activity_current_attendance att WHERE att.activity_id = a.id AND att.user_id = $1)
	)
	ORDER BY a.starts_at DESC, a.id DESC`, userID)
	if err != nil {
		return summary, domain.ErrUnavailable
	}
	items := []domain.PassportItem{}
	for rows.Next() {
		var item domain.PassportItem
		if err := rows.Scan(&item.ActivityID, &item.ActivitySlug, &item.ActivityTitle, &item.Categories,
			&item.Location, &item.Format, &item.StartsAt, &item.EndsAt, &item.ActivityStatus,
			&item.RegistrationStatus, &item.WaitlistPosition, &item.RegisteredAt); err != nil {
			rows.Close()
			return summary, domain.ErrUnavailable
		}
		item.Upcoming = item.ActivityStatus == domain.StatusPublished && item.EndsAt.After(now)
		items = append(items, item)
	}
	if rows.Err() != nil {
		rows.Close()
		return summary, domain.ErrUnavailable
	}
	rows.Close()

	for i := range items {
		marks, validCount, completed, err := LoadUserCheckpointMarks(ctx, tx, items[i].ActivityID, userID)
		if err != nil {
			return summary, err
		}
		items[i].Checkpoints = marks
		items[i].Completed = completed
		for _, m := range marks {
			if m.Required {
				items[i].RequiredCount++
				if m.Status == "valid" {
					items[i].CompletedCount++
				}
			}
		}
		if items[i].RegistrationStatus != nil {
			switch *items[i].RegistrationStatus {
			case domain.RegRegistered:
				summary.TotalRegistered++
				if items[i].Upcoming {
					summary.UpcomingCount++
				}
			case domain.RegWaitlisted:
				summary.TotalWaitlisted++
			}
		}
		if validCount > 0 {
			summary.TotalAttended++
		}
		if completed {
			summary.TotalCompleted++
		}
	}
	summary.Items = items
	return summary, nil
}
