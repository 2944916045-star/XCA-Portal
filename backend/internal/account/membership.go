package account

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrInvalidTransition  = errors.New("invalid_membership_transition")
	ErrAccountNotFound    = errors.New("account_not_found")
	ErrDepartmentNotFound = errors.New("department_not_found")
)

func AllowsTransition(from, to string) bool {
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

func ValidDepartmentSlug(slug string) bool {
	switch slug {
	case "ai", "hardware", "networks", "events":
		return true
	}
	return false
}

// The caller holds the newly inserted or locked account and has verified that no membership exists.
// 调用方持有新建或锁定的账户，且已确认该账户没有成员关系。
func ActivateNewMemberInTx(ctx context.Context, tx pgx.Tx, userID string) error {
	if err := SetMembershipStatusInTx(ctx, tx, userID, "pending"); err != nil {
		return err
	}
	return SetMembershipStatusInTx(ctx, tx, userID, "active")
}

// SetMembershipStatus is a trusted provisioning action and is not exposed over HTTP.
// SetMembershipStatus 仅供受信任的内部成员管理流程调用，不对 HTTP 暴露。
func (s *Service) SetMembershipStatus(ctx context.Context, userID, next string) error {
	return s.withProvisioning(ctx, userID, true, func(tx pgx.Tx) error {
		return SetMembershipStatusInTx(ctx, tx, userID, next)
	})
}

// Transitions on existing memberships require the directory lock before the target account lock.
// 变更已有成员状态时，调用方须先锁授权目录，再锁目标账户。
func SetMembershipStatusInTx(ctx context.Context, tx pgx.Tx, userID, next string) error {
	previous, err := MembershipStatusInTx(ctx, tx, userID)
	if err != nil {
		return err
	}
	if !AllowsTransition(previous, next) {
		return ErrInvalidTransition
	}
	if previous == "" {
		_, err = tx.Exec(ctx, `INSERT INTO memberships (user_id, status) VALUES ($1, $2)`, userID, next)
	} else {
		_, err = tx.Exec(ctx, `UPDATE memberships SET status = $2,
			joined_at = CASE WHEN $2 = 'pending' THEN NULL
				WHEN $2 = 'active' THEN COALESCE(joined_at, clock_timestamp()) ELSE joined_at END
			WHERE user_id = $1`, userID, next)
	}
	if err != nil {
		var violation *pgconn.PgError
		if errors.As(err, &violation) && violation.Code == "23514" && violation.ConstraintName == "last_full_admin" {
			return ErrInvalidTransition
		}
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
}

// SetDepartmentAssignment records assignment intervals without deleting previous affiliations.
// SetDepartmentAssignment 保存历次部门归属及时间，不删除已有记录。
func (s *Service) SetDepartmentAssignment(ctx context.Context, userID, slug string, assigned bool) error {
	return s.withProvisioning(ctx, userID, false, func(tx pgx.Tx) error {
		return SetDepartmentAssignmentInTx(ctx, tx, userID, slug, assigned)
	})
}

// SetDepartmentAssignmentInTx uses the same target lock as membership transitions.
// SetDepartmentAssignmentInTx 与成员状态变更共用目标账户行锁。
func SetDepartmentAssignmentInTx(ctx context.Context, tx pgx.Tx, userID, slug string, assigned bool) error {
	status, err := MembershipStatusInTx(ctx, tx, userID)
	if err != nil {
		return err
	}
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
}

func MembershipStatusInTx(ctx context.Context, tx pgx.Tx, userID string) (string, error) {
	var status string
	err := tx.QueryRow(ctx, `SELECT COALESCE(m.status,'') FROM users u
		LEFT JOIN memberships m ON m.user_id=u.id WHERE u.id=$1`, userID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrAccountNotFound
	}
	if err != nil {
		return "", ErrUnavailable
	}
	return status, nil
}

func (s *Service) withProvisioning(ctx context.Context, userID string, changeStatus bool, change func(pgx.Tx) error) error {
	if !validAccountID(userID) {
		return ErrAccountNotFound
	}
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return ErrUnavailable
	}
	defer tx.Rollback(context.Background())
	if changeStatus {
		var role string
		if tx.QueryRow(ctx, `SELECT id FROM roles WHERE id='access_admin' FOR UPDATE`).Scan(&role) != nil {
			return ErrUnavailable
		}
	}
	var id string
	err = tx.QueryRow(ctx, `SELECT id::text FROM users WHERE id = $1 FOR UPDATE`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccountNotFound
	}
	if err != nil {
		return ErrUnavailable
	}
	if err := change(tx); err != nil {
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
