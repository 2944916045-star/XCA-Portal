package authorization

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/jackc/pgx/v5"
)

type Operation struct {
	Action       string
	UserID       string
	AssignmentID string
	Role         Role
	Bundle       string
	Reason       string
	Operator     string
}

func validOperator(operator string) bool {
	operator, ok := reasonText(operator)
	return ok && utf8.RuneCountInString(operator) <= 120
}

func (o Operation) Valid() bool {
	if _, ok := reasonText(o.Reason); !ok || !validOperator(o.Operator) {
		return false
	}
	_, validUser := canonicalID(o.UserID)
	_, validAssignment := canonicalID(o.AssignmentID)
	if o.Action == "grant-bundle" {
		return validUser && o.AssignmentID == "" && o.Role == "" && len(bundleRoles(o.Bundle)) > 0
	}
	if o.Bundle != "" {
		return false
	}
	switch o.Action {
	case "bootstrap", "recover", "disable-account":
		return validUser && o.AssignmentID == "" && o.Role == ""
	case "grant":
		return validUser && o.AssignmentID == "" && IsWebDelegable(o.Role)
	case "revoke":
		return validAssignment && o.UserID == "" && o.Role == ""
	default:
		return false
	}
}

// Check under the directory lock, including when an ordinary role loss would end access_admin.
// 在目录锁内核验最后一位全局管理员，撤销普通角色导致的联动失权也须核验。
func guardAdminLoss(ctx context.Context, tx pgx.Tx, user string) error {
	var last bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT`+effectiveFullAdmins+` AND a.user_id=$1)
		AND NOT EXISTS (SELECT`+effectiveFullAdmins+` AND a.user_id<>$1)`, user).Scan(&last)
	if err != nil {
		return ErrUnavailable
	}
	if last {
		return ErrLastAdmin
	}
	return nil
}

func (s *Service) Operate(ctx context.Context, operation Operation) (Assignment, error) {
	var entry Assignment
	if !operation.Valid() || operation.Action == "grant-bundle" {
		return entry, ErrInvalid
	}
	reason, _ := reasonText(operation.Reason)
	operation.Operator, _ = reasonText(operation.Operator)
	err := s.transaction(ctx, mutationOptions, func(tx pgx.Tx) error {
		if err := lockDirectory(ctx, tx); err != nil {
			return err
		}
		var err error
		switch operation.Action {
		case "bootstrap", "recover", "grant":
			entry, err = operationalGrant(ctx, tx, operation, reason)
		case "revoke":
			entry, err = operationalRevoke(ctx, tx, operation.AssignmentID, reason, operation.Operator)
		case "disable-account":
			err = disableAccount(ctx, tx, operation.UserID, reason, operation.Operator)
		}
		return err
	})
	return committed(entry, err)
}

func lockGrantTarget(ctx context.Context, tx pgx.Tx, id string) error {
	active, err := lockTarget(ctx, tx, id)
	if err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("%w: %w", ErrConflict, ErrAccountInactive)
	}
	return nil
}

func checkRegularGrant(ctx context.Context, tx pgx.Tx, id string, full bool) error {
	if err := checkMember(ctx, tx, id); err != nil {
		return err
	}
	// On v11 an ordinary grant must not complete a legacy standalone access assignment.
	// 在 v11 上，不允许普通授权补齐旧版独立角色管理分配的权限。
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM role_assignments a`+assignmentContextSQL+`
		WHERE a.user_id=$1 AND a.role_id='access_admin' AND a.revoked_at IS NULL AND NOT `+assignmentEffectiveSQL+`)
		AND (NOT $2::boolean OR EXISTS (SELECT`+effectiveFullAdmins+`))`, id, full).Scan(&allowed)
	if err != nil {
		return ErrUnavailable
	}
	if !allowed {
		return ErrConflict
	}
	return nil
}

func operationalGrant(ctx context.Context, tx pgx.Tx, o Operation, reason string) (Assignment, error) {
	if err := lockGrantTarget(ctx, tx, o.UserID); err != nil {
		return Assignment{}, err
	}
	if o.Action != "grant" {
		return establishFullAdmin(ctx, tx, o, reason)
	}
	if err := checkRegularGrant(ctx, tx, o.UserID, false); err != nil {
		return Assignment{}, err
	}
	entry, err := insertAssignment(ctx, tx, o.UserID, o.Role, nil, &o.Operator, "cli", reason)
	if errors.Is(err, ErrConflict) {
		return entry, fmt.Errorf("%w: duplicate_assignment", ErrConflict)
	}
	return entry, err
}

func operationalRevoke(ctx context.Context, tx pgx.Tx, id, reason, operator string) (Assignment, error) {
	entry, err := assignmentByID(ctx, tx, id)
	if err != nil {
		return entry, err
	}
	active, err := lockTarget(ctx, tx, entry.UserID)
	if err != nil {
		return entry, err
	}
	if entry.RevokedAt == nil && active {
		if err := guardAdminLoss(ctx, tx, entry.UserID); err != nil {
			return entry, err
		}
	}
	return endAssignment(ctx, tx, id, nil, &operator, "cli", reason)
}

func disableAccount(ctx context.Context, tx pgx.Tx, user, reason, operator string) error {
	active, err := lockTarget(ctx, tx, user)
	if err != nil {
		return err
	}
	if active {
		if err := guardAdminLoss(ctx, tx, user); err != nil {
			return err
		}
	}
	if err := audit.AttributeCLI(ctx, tx, operator, reason); err != nil {
		return ErrUnavailable
	}
	for _, query := range []string{
		"UPDATE users SET status = 'disabled' WHERE id = $1",
		"UPDATE sessions SET revoked_at = clock_timestamp() WHERE user_id = $1 AND revoked_at IS NULL",
	} {
		if _, err := tx.Exec(ctx, query, user); err != nil {
			return ErrUnavailable
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE role_assignments SET revoked_at = clock_timestamp(), revoke_source = 'account_lifecycle',
		revoke_reason = $2, revoke_operator = $3 WHERE user_id = $1 AND revoked_at IS NULL`, user, reason, operator); err != nil {
		return ErrUnavailable
	}
	return nil
}
