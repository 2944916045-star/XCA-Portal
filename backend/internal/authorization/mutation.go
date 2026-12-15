package authorization

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

type ProofConsumer func(context.Context, pgx.Tx, []byte, string, string, string) (time.Time, error)

// lockDirectory serializes controlled role transitions before acquiring user and session locks.
// lockDirectory 在获取账户和会话锁前串行处理受控角色变更。
func lockDirectory(ctx context.Context, tx pgx.Tx) error {
	var role Role
	if tx.QueryRow(ctx, "SELECT id FROM roles WHERE id = 'access_admin' FOR UPDATE").Scan(&role) != nil {
		return ErrUnavailable
	}
	return nil
}

func lockTarget(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	var status string
	err := tx.QueryRow(ctx, "SELECT status FROM users WHERE id = $1 FOR UPDATE", id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, ErrUnavailable
	}
	return status == "active", nil
}

func checkMember(ctx context.Context, tx pgx.Tx, id string) error {
	var status string
	err := tx.QueryRow(ctx, "SELECT status FROM memberships WHERE user_id = $1 FOR SHARE", id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: membership_missing", ErrConflict)
	}
	if err != nil {
		return ErrUnavailable
	}
	if status != "active" {
		return fmt.Errorf("%w: membership_inactive (%s)", ErrConflict, status)
	}
	return nil
}

const changedAssignment = assignmentSelect + ` FROM changed a` + assignmentContextSQL

func insertAssignment(ctx context.Context, tx pgx.Tx, id string, role Role, actor, operator *string, source, reason string) (Assignment, error) {
	entry, err := scanAssignment(tx.QueryRow(ctx, `WITH changed AS (INSERT INTO role_assignments
		(user_id, role_id, scope, granted_by, grant_source, grant_reason, grant_operator) VALUES ($1,$2,'global',$3,$4,$5,$6)
		ON CONFLICT (user_id, role_id, scope) WHERE revoked_at IS NULL DO NOTHING RETURNING *)
		`+changedAssignment, id, role, actor, source, reason, operator))
	if errors.Is(err, pgx.ErrNoRows) {
		return entry, ErrConflict
	}
	if err != nil {
		return entry, ErrUnavailable
	}
	return entry, nil
}

func endAssignment(ctx context.Context, tx pgx.Tx, id string, actor, operator *string, source, reason string) (Assignment, error) {
	entry, err := scanAssignment(tx.QueryRow(ctx, `WITH changed AS (UPDATE role_assignments SET
		revoked_by=$2, revoke_source=$3, revoke_reason=$4, revoke_operator=$5, revoked_at=clock_timestamp()
		WHERE id=$1 AND revoked_at IS NULL RETURNING *)
		`+changedAssignment, id, actor, source, reason, operator))
	if errors.Is(err, pgx.ErrNoRows) {
		return entry, ErrConflict
	}
	if err != nil {
		return entry, ErrUnavailable
	}
	return entry, nil
}

func (i Intent) permission() Permission {
	if i.Purpose == "rbac_revoke" {
		return AssignmentRevoke
	}
	return AssignmentGrant
}

func (s *Service) validateIntent(ctx context.Context, tx pgx.Tx, actor *session.Principal, intent Intent) (string, error) {
	permission := intent.permission()
	if err := require(ctx, tx, actor, permission, Global()); err != nil {
		return "", err
	}
	if permission == AssignmentGrant {
		target, _ := canonicalID(intent.UserID)
		if actor.UserID == target {
			return "", ErrForbidden
		}
		var eligible bool
		err := tx.QueryRow(ctx, `SELECT u.status='active' AND COALESCE(m.status='active',false)
			FROM users u LEFT JOIN memberships m ON m.user_id=u.id WHERE u.id=$1`, target).Scan(&eligible)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", ErrUnavailable
		}
		if !eligible {
			return "", ErrConflict
		}
		return target, nil
	}
	entry, err := assignmentByID(ctx, tx, intent.AssignmentID)
	if err != nil {
		return "", err
	}
	if !IsWebDelegable(entry.Role) || actor.UserID == entry.UserID {
		return "", ErrNotFound
	}
	if !entry.Effective {
		return "", ErrConflict
	}
	return entry.UserID, nil
}

func (s *Service) CheckIntent(ctx context.Context, token string, intent Intent) error {
	return s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		if _, err := intent.Binding(); err != nil {
			return err
		}
		_, err := s.validateIntent(ctx, tx, actor, intent)
		return err
	})
}

func (s *Service) WebChange(ctx context.Context, token string, intent Intent, proof, reason string, consume ProofConsumer) (Assignment, error) {
	var result Assignment
	if intent.Purpose != "rbac_grant" && intent.Purpose != "rbac_revoke" {
		return result, ErrInvalid
	}
	err := s.webChange(ctx, token, intent, proof, reason, consume, func(tx pgx.Tx, target, actor, reason string) error {
		var err error
		if intent.Purpose == "rbac_grant" {
			result, err = insertAssignment(ctx, tx, target, intent.Role, &actor, nil, "web", reason)
		} else {
			result, err = endAssignment(ctx, tx, intent.AssignmentID, &actor, nil, "web", reason)
		}
		return err
	})
	return committed(result, err)
}

func (s *Service) webChange(ctx context.Context, token string, intent Intent, proof, reason string, consume ProofConsumer,
	apply func(tx pgx.Tx, target, actor, reason string) error) error {
	digest, valid := session.Digest(token)
	if !valid {
		return ErrUnauthenticated
	}
	binding, err := intent.Binding()
	reason, ok := reasonText(reason)
	if err != nil || !ok {
		return ErrInvalid
	}
	if proof == "" || consume == nil {
		return ErrStepUp
	}
	return s.transaction(ctx, mutationOptions, func(tx pgx.Tx) error {
		actor, err := currentActor(ctx, tx, digest)
		if err != nil {
			return err
		}
		target, err := s.validateIntent(ctx, tx, actor, intent)
		if err != nil {
			return err
		}
		if err := lockDirectory(ctx, tx); err != nil {
			return err
		}
		if err := lockWriteActor(ctx, tx, actor, digest, []string{target}); err != nil {
			return err
		}
		lockedTarget, err := s.validateIntent(ctx, tx, actor, intent)
		if err != nil {
			return err
		}
		if lockedTarget != target {
			return ErrConflict
		}
		expires, err := consume(ctx, tx, digest, proof, intent.StepUpPurpose(), binding)
		if err != nil {
			return err
		}
		if err := apply(tx, target, actor.UserID, reason); err != nil {
			return err
		}
		if err := require(ctx, tx, actor, intent.permission(), Global()); err != nil {
			return err
		}
		return recheckWrite(ctx, tx, digest, expires)
	})
}

func recheckWrite(ctx context.Context, tx pgx.Tx, digest []byte, expires time.Time) error {
	var live bool
	err := tx.QueryRow(ctx, `SELECT $2::timestamptz > clock_timestamp()`+session.PrincipalSourceSQL+session.ActivePrincipalWhereSQL, digest, expires).Scan(&live)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnauthenticated
	}
	if err != nil {
		return ErrUnavailable
	}
	if !live {
		return ErrStepUp
	}
	return nil
}
