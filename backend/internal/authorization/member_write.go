package authorization

import (
	"context"
	"slices"
	"strings"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/jackc/pgx/v5"
)

type DepartmentChange struct {
	Version     int64    `json:"version"`
	Departments []string `json:"departments"`
	Reason      string   `json:"reason"`
}

// expectedStatus compares the shared version while the caller holds the target account lock.
// expectedStatus 在调用方持有目标账户锁期间比较状态与部门共用的版本。
func (d domainWrite) expectedStatus(ctx context.Context, tx pgx.Tx, id string, expected int64) (string, error) {
	if id == d.lease.actor {
		return "", ErrForbidden
	}
	status, version, err := memberState(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if expected != version {
		return "", ErrMemberConflict
	}
	return status, nil
}

func (d domainWrite) ChangeStatus(target string, change MembershipChange, proof string) error {
	return d.lease.use(target, MembershipManage, func(ctx context.Context, tx pgx.Tx, id string) error {
		binding, err := change.Binding(id)
		if err != nil {
			return err
		}
		status, err := d.expectedStatus(ctx, tx, id, change.Version)
		if err != nil {
			return err
		}
		if !account.AllowsTransition(status, change.Status) {
			return account.ErrInvalidTransition
		}
		if status == "active" {
			if err := guardAdminLoss(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := d.lease.confirm(proof, MembershipStatusPurpose, binding, strings.TrimSpace(change.Reason)); err != nil {
			return err
		}
		return account.SetMembershipStatusInTx(ctx, tx, id, change.Status)
	})
}

func (d domainWrite) ChangeDepartments(target string, change DepartmentChange) error {
	return d.lease.use(target, DepartmentManage, func(ctx context.Context, tx pgx.Tx, id string) error {
		reason, ok := reasonText(change.Reason)
		if !ok || change.Version < 0 || change.Version > maxMemberVersion || change.Departments == nil || len(change.Departments) > 4 {
			return ErrInvalid
		}
		for i, slug := range change.Departments {
			if slug == "" || slices.Contains(change.Departments[:i], slug) {
				return ErrInvalid
			}
			if !account.ValidDepartmentSlug(slug) {
				return account.ErrDepartmentNotFound
			}
		}
		status, err := d.expectedStatus(ctx, tx, id, change.Version)
		if err != nil {
			return err
		}
		if status != "active" && status != "suspended" {
			return account.ErrInvalidTransition
		}
		var current []string
		if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT department_slug FROM membership_departments
			WHERE user_id=$1 AND ended_at IS NULL)`, id).Scan(&current); err != nil {
			return ErrUnavailable
		}
		if err := audit.AttributeWeb(ctx, tx, d.lease.actor, reason); err != nil {
			return ErrUnavailable
		}
		for _, slug := range change.Departments {
			if !slices.Contains(current, slug) {
				if err := account.SetDepartmentAssignmentInTx(ctx, tx, id, slug, true); err != nil {
					return err
				}
			}
		}
		for _, slug := range current {
			if !slices.Contains(change.Departments, slug) {
				if err := account.SetDepartmentAssignmentInTx(ctx, tx, id, slug, false); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
