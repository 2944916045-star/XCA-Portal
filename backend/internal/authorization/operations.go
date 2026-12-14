package authorization

import (
	"context"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/jackc/pgx/v5"
)

type Operation struct {
	Action       string
	UserID       string
	AssignmentID string
	Role         Role
	Reason       string
	Operator     string
}

func (o Operation) Valid() bool {
	if _, ok := reasonText(o.Reason); !ok {
		return false
	}
	if operator, ok := reasonText(o.Operator); !ok || utf8.RuneCountInString(operator) > 120 {
		return false
	}
	_, validUser := canonicalID(o.UserID)
	_, validAssignment := canonicalID(o.AssignmentID)
	switch o.Action {
	case "bootstrap", "recover", "disable-account":
		return validUser && o.AssignmentID == "" && o.Role == ""
	case "grant":
		return validUser && o.AssignmentID == "" && (o.Role == AccessAdmin || o.Role == MembershipAdmin || o.Role == ActivityAdmin)
	case "revoke":
		return validAssignment && o.UserID == "" && o.Role == ""
	default:
		return false
	}
}

func countAdmins(ctx context.Context, tx pgx.Tx, excluding string) (int, error) {
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM role_assignments a JOIN users u ON u.id = a.user_id
		WHERE a.role_id = 'access_admin' AND a.scope = 'global' AND a.revoked_at IS NULL AND u.status = 'active'
		  AND (NULLIF($1, '') IS NULL OR u.id <> NULLIF($1, '')::uuid)`, excluding).Scan(&count)
	if err != nil {
		return 0, ErrUnavailable
	}
	return count, nil
}

func (s *Service) Operate(ctx context.Context, operation Operation) (Assignment, error) {
	var entry Assignment
	if !operation.Valid() {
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

func hasAdminHistory(ctx context.Context, tx pgx.Tx) (bool, error) {
	var exists bool
	if tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM role_assignments WHERE role_id = 'access_admin')").Scan(&exists) != nil {
		return false, ErrUnavailable
	}
	return exists, nil
}

func operationalGrant(ctx context.Context, tx pgx.Tx, o Operation, reason string) (Assignment, error) {
	var entry Assignment
	active, err := lockTarget(ctx, tx, o.UserID)
	if err != nil {
		return entry, err
	}
	if !active {
		return entry, ErrConflict
	}
	role, source := o.Role, "cli"
	switch o.Action {
	case "bootstrap":
		exists, err := hasAdminHistory(ctx, tx)
		if err != nil {
			return entry, err
		}
		if exists {
			return entry, ErrConflict
		}
		role, source = AccessAdmin, "cli_bootstrap"
	case "recover":
		exists, err := hasAdminHistory(ctx, tx)
		if err != nil {
			return entry, err
		}
		if !exists {
			return entry, ErrConflict
		}
		count, err := countAdmins(ctx, tx, "")
		if err != nil {
			return entry, err
		}
		if count != 0 {
			return entry, ErrConflict
		}
		role, source = AccessAdmin, "cli_recover"
	case "grant":
		if role == AccessAdmin {
			count, err := countAdmins(ctx, tx, "")
			if err != nil {
				return entry, err
			}
			if count == 0 {
				return entry, ErrConflict
			}
		}
	}
	if role == MembershipAdmin || role == ActivityAdmin {
		if err := checkMember(ctx, tx, o.UserID); err != nil {
			return entry, err
		}
	}
	return insertAssignment(ctx, tx, o.UserID, role, nil, &o.Operator, source, reason)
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
	if entry.Role == AccessAdmin && entry.RevokedAt == nil && active {
		if err := requireOtherAdmin(ctx, tx, entry.UserID); err != nil {
			return entry, err
		}
	}
	return endAssignment(ctx, tx, id, nil, &operator, "cli", reason)
}

func requireOtherAdmin(ctx context.Context, tx pgx.Tx, user string) error {
	count, err := countAdmins(ctx, tx, user)
	if err == nil && count == 0 {
		return ErrLastAdmin
	}
	return err
}

func disableAccount(ctx context.Context, tx pgx.Tx, user, reason, operator string) error {
	active, err := lockTarget(ctx, tx, user)
	if err != nil {
		return err
	}
	var isAdmin bool
	if tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_assignments WHERE user_id = $1
		AND role_id = 'access_admin' AND revoked_at IS NULL)`, user).Scan(&isAdmin) != nil {
		return ErrUnavailable
	}
	if active && isAdmin {
		if err := requireOtherAdmin(ctx, tx, user); err != nil {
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
