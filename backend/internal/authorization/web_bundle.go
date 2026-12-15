package authorization

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// StepUpPurpose isolates Passkey-only grants while the binding identifies the exact operation and roles.
// StepUpPurpose 隔离仅允许 Passkey 的授权，绑定摘要则标识具体操作与角色集合。
func (i Intent) StepUpPurpose() string {
	if i.Purpose != "rbac_bundle" {
		return i.Purpose
	}
	if i.Bundle == "full_admin" {
		return "rbac_full_admin"
	}
	return "rbac_grant"
}

func (s *Service) WebGrantBundle(ctx context.Context, token string, intent Intent, proof, reason string, consume ProofConsumer) ([]Assignment, error) {
	if intent.Purpose != "rbac_bundle" {
		return nil, ErrInvalid
	}
	var result []Assignment
	err := s.webChange(ctx, token, intent, proof, reason, consume, func(tx pgx.Tx, target, actor, reason string) error {
		var err error
		result, err = insertMissingRoles(ctx, tx, target, bundleRoles(intent.Bundle), &actor, nil, "web", reason)
		return err
	})
	return committed(result, err)
}

// Callers hold the directory and target locks and supply ordinary roles before access_admin.
// 调用方持有目录锁和目标账户锁，并将普通角色排在 access_admin 之前。
func insertMissingRoles(ctx context.Context, tx pgx.Tx, id string, roles []Role, actor, operator *string, source, reason string) ([]Assignment, error) {
	var held []string
	if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT role_id FROM role_assignments
		WHERE user_id=$1 AND scope='global' AND revoked_at IS NULL)`, id).Scan(&held); err != nil {
		return nil, ErrUnavailable
	}
	assignments := []Assignment{}
	for _, role := range roles {
		if slices.Contains(held, string(role)) {
			continue
		}
		entry, err := insertAssignment(ctx, tx, id, role, actor, operator, source, reason)
		if err != nil {
			return nil, err
		}
		assignments = append(assignments, entry)
	}
	return assignments, nil
}
