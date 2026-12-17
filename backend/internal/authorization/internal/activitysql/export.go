package activitysql

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
	"github.com/jackc/pgx/v5"
)

var SanitizeCSVCell = domain.SanitizeCSVCell

func ExportCSV(ctx context.Context, tx pgx.Tx, actorID, activityID, kind string) (string, []byte, error) {
	var slug, title string
	if err := tx.QueryRow(ctx, `SELECT slug, title FROM activities WHERE id = $1`, activityID).Scan(&slug, &title); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil, domain.ErrNotFound
		}
		return "", nil, domain.ErrUnavailable
	}
	filename := fmt.Sprintf("xca-%s-%s.csv", slug, kind)
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	rowCount := 0

	switch kind {
	case "registrations":
		if err := w.Write([]string{"login_name", "display_name", "status", "registered_at", "promoted_at", "cancelled_at", "note"}); err != nil {
			return "", nil, domain.ErrUnavailable
		}
		rows, err := tx.Query(ctx, `SELECT u.login_name, u.display_name, r.status, r.registered_at, r.promoted_at, r.cancelled_at, COALESCE(r.note, '')
			FROM activity_registrations r JOIN users u ON u.id = r.user_id
			WHERE r.activity_id = $1 ORDER BY r.registered_at ASC, r.id ASC`, activityID)
		if err != nil {
			return "", nil, domain.ErrUnavailable
		}
		for rows.Next() {
			var login, display, status, note string
			var regAt time.Time
			var promoAt, cancelAt *time.Time
			if err := rows.Scan(&login, &display, &status, &regAt, &promoAt, &cancelAt, &note); err != nil {
				rows.Close()
				return "", nil, domain.ErrUnavailable
			}
			if err := w.Write([]string{
				SanitizeCSVCell(login),
				SanitizeCSVCell(display),
				SanitizeCSVCell(status),
				regAt.UTC().Format(time.RFC3339),
				formatTimePtr(promoAt),
				formatTimePtr(cancelAt),
				SanitizeCSVCell(note),
			}); err != nil {
				rows.Close()
				return "", nil, domain.ErrUnavailable
			}
			rowCount++
		}
		rows.Close()
		if rows.Err() != nil {
			return "", nil, domain.ErrUnavailable
		}

	case "attendance":
		if err := w.Write([]string{"checkpoint_title", "checkpoint_kind", "login_name", "display_name", "status", "verification_method", "is_late", "checked_in_at", "override_reason", "revoked_at", "revoke_reason"}); err != nil {
			return "", nil, domain.ErrUnavailable
		}
		rows, err := tx.Query(ctx, `SELECT cp.title, cp.kind, u.login_name, u.display_name,
			att.status, att.verification_method, att.is_late, att.checked_in_at,
			COALESCE(att.override_reason, ''), att.revoked_at, COALESCE(att.revoke_reason, '')
			FROM activity_attendance att
			JOIN activity_current_checkpoints cp ON cp.id = att.checkpoint_id
			JOIN users u ON u.id = att.user_id
			WHERE att.activity_id = $1 ORDER BY cp.sort_order ASC, att.checked_in_at ASC, att.id ASC`, activityID)
		if err != nil {
			return "", nil, domain.ErrUnavailable
		}
		for rows.Next() {
			var cpTitle, cpKind, login, display, status, method, overReason, revReason string
			var isLate bool
			var checkedAt time.Time
			var revokedAt *time.Time
			if err := rows.Scan(&cpTitle, &cpKind, &login, &display, &status, &method, &isLate, &checkedAt, &overReason, &revokedAt, &revReason); err != nil {
				rows.Close()
				return "", nil, domain.ErrUnavailable
			}
			if err := w.Write([]string{
				SanitizeCSVCell(cpTitle),
				SanitizeCSVCell(cpKind),
				SanitizeCSVCell(login),
				SanitizeCSVCell(display),
				SanitizeCSVCell(status),
				SanitizeCSVCell(method),
				fmt.Sprintf("%t", isLate),
				checkedAt.UTC().Format(time.RFC3339),
				SanitizeCSVCell(overReason),
				formatTimePtr(revokedAt),
				SanitizeCSVCell(revReason),
			}); err != nil {
				rows.Close()
				return "", nil, domain.ErrUnavailable
			}
			rowCount++
		}
		rows.Close()
		if rows.Err() != nil {
			return "", nil, domain.ErrUnavailable
		}

	case "summary":
		if err := w.Write([]string{"activity_slug", "activity_title", "checkpoint_title", "checkpoint_kind", "registered_count", "eligible_count", "checked_in_count", "pending_count", "late_count", "absent_count", "revoked_count", "attendance_rate"}); err != nil {
			return "", nil, domain.ErrUnavailable
		}
		rows, err := tx.Query(ctx, `SELECT cp.id::text, cp.title, cp.kind FROM activity_current_checkpoints cp
			WHERE cp.activity_id = $1 ORDER BY cp.sort_order ASC, cp.created_at ASC`, activityID)
		if err != nil {
			return "", nil, domain.ErrUnavailable
		}
		type cpRow struct{ id, title, kind string }
		var cps []cpRow
		for rows.Next() {
			var c cpRow
			if err := rows.Scan(&c.id, &c.title, &c.kind); err != nil {
				rows.Close()
				return "", nil, domain.ErrUnavailable
			}
			cps = append(cps, c)
		}
		rows.Close()
		if rows.Err() != nil {
			return "", nil, domain.ErrUnavailable
		}
		for _, c := range cps {
			st, err := LoadPulseStats(ctx, tx, activityID, c.id)
			if err != nil {
				return "", nil, err
			}
			if err := w.Write([]string{
				SanitizeCSVCell(slug),
				SanitizeCSVCell(title),
				SanitizeCSVCell(c.title),
				SanitizeCSVCell(c.kind),
				fmt.Sprintf("%d", st.RegisteredCount),
				formatIntPtr(st.EligibleCount),
				fmt.Sprintf("%d", st.CheckedInCount),
				formatIntPtr(st.PendingCount),
				fmt.Sprintf("%d", st.LateCount),
				formatIntPtr(st.AbsentCount),
				fmt.Sprintf("%d", st.RevokedCount),
				formatFloatPtr(st.AttendanceRate),
			}); err != nil {
				return "", nil, domain.ErrUnavailable
			}
			rowCount++
		}
	default:
		return "", nil, domain.ErrInvalid
	}

	w.Flush()
	if w.Error() != nil {
		return "", nil, domain.ErrUnavailable
	}
	if _, err := tx.Exec(ctx, `INSERT INTO activity_exports (activity_id, actor_id, kind, row_count) VALUES ($1, $2, $3, $4)`,
		activityID, actorID, kind, rowCount); err != nil {
		return "", nil, domain.ErrUnavailable
	}
	return filename, buf.Bytes(), nil
}

func formatTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func formatIntPtr(v *int) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%d", *v)
}

func formatFloatPtr(v *float64) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%.1f", *v)
}
