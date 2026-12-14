package account

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrInvalidTransition  = errors.New("invalid_membership_transition")
	ErrAccountNotFound    = errors.New("account_not_found")
	ErrDepartmentNotFound = errors.New("department_not_found")
)

func allowsTransition(from, to string) bool {
	switch from {
	case "", "left":
		return to == "pending"
	case "pending":
		return to == "active" || to == "left"
	case "active":
		return to == "suspended" || to == "left"
	case "suspended":
		return to == "active" || to == "left"
	default:
		return false
	}
}

// SetMembershipStatus is a trusted provisioning action and is not exposed over HTTP.
// SetMembershipStatus 仅供受信任的内部成员管理流程调用，不对 HTTP 暴露。
func (s *Service) SetMembershipStatus(ctx context.Context, userID, next string) error {
	return s.withProvisioning(ctx, userID, func(tx pgx.Tx, previous string) error {
		if !allowsTransition(previous, next) {
			return ErrInvalidTransition
		}
		var err error
		if previous == "" {
			_, err = tx.Exec(ctx, `INSERT INTO memberships (user_id, status) VALUES ($1, $2)`, userID, next)
		} else {
			_, err = tx.Exec(ctx, `UPDATE memberships SET status = $2,
				joined_at = CASE WHEN $2 = 'pending' THEN NULL
					WHEN $2 = 'active' THEN COALESCE(joined_at, clock_timestamp()) ELSE joined_at END
				WHERE user_id = $1`, userID, next)
		}
		if err != nil {
			return ErrUnavailable
		}
		if next == "left" {
			if _, err := tx.Exec(ctx, `UPDATE membership_departments SET ended_at = clock_timestamp()
				WHERE user_id = $1 AND ended_at IS NULL`, userID); err != nil {
				return ErrUnavailable
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO membership_status_history (user_id, previous_status, status)
			VALUES ($1, NULLIF($2, ''), $3)`, userID, previous, next); err != nil {
			return ErrUnavailable
		}
		return nil
	})
}

// SetDepartmentAssignment records assignment intervals without deleting previous affiliations.
// SetDepartmentAssignment 保存历次部门归属及时间，不删除已有记录。
func (s *Service) SetDepartmentAssignment(ctx context.Context, userID, slug string, assigned bool) error {
	return s.withProvisioning(ctx, userID, func(tx pgx.Tx, status string) error {
		if status != "active" && (assigned || status != "suspended") {
			return ErrInvalidTransition
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM departments WHERE slug = $1)`, slug).Scan(&exists); err != nil {
			return ErrUnavailable
		}
		if !exists {
			return ErrDepartmentNotFound
		}
		var err error
		if assigned {
			_, err = tx.Exec(ctx, `INSERT INTO membership_departments (user_id, department_slug)
				VALUES ($1, $2) ON CONFLICT (user_id, department_slug) WHERE ended_at IS NULL DO NOTHING`, userID, slug)
		} else {
			_, err = tx.Exec(ctx, `UPDATE membership_departments SET ended_at = clock_timestamp()
				WHERE user_id = $1 AND department_slug = $2 AND ended_at IS NULL`, userID, slug)
		}
		if err != nil {
			return ErrUnavailable
		}
		return nil
	})
}

func (s *Service) withProvisioning(ctx context.Context, userID string, change func(pgx.Tx, string) error) error {
	if !validAccountID(userID) {
		return ErrAccountNotFound
	}
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ErrUnavailable
	}
	defer tx.Rollback(context.Background())
	var id string
	err = tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccountNotFound
	}
	if err != nil {
		return ErrUnavailable
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM memberships WHERE user_id = $1`, id).Scan(&status)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ErrUnavailable
	}
	if err := change(tx, status); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return ErrUnavailable
	}
	return nil
}

func validAccountID(id string) bool {
	var uuid pgtype.UUID
	return uuid.Scan(id) == nil && uuid.Valid
}
