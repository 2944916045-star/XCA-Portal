package authorization

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func bundleRoles(bundle string) []Role {
	switch bundle {
	case "full_admin":
		return []Role{MembershipAdmin, ActivityAdmin, AccessAdmin}
	case "operations_admin":
		return []Role{MembershipAdmin, ActivityAdmin}
	default:
		return nil
	}
}

// GrantBundle atomically grants missing roles without creating a new entitlement type.
// GrantBundle 原子授予缺失角色，不建立新的授权类型。
func (s *Service) GrantBundle(ctx context.Context, op Operation) ([]Assignment, error) {
	if op.Action != "grant-bundle" || !op.Valid() {
		return nil, ErrInvalid
	}
	reason, _ := reasonText(op.Reason)
	op.Operator, _ = reasonText(op.Operator)
	var assignments []Assignment
	err := s.transaction(ctx, mutationOptions, func(tx pgx.Tx) error {
		if err := lockDirectory(ctx, tx); err != nil {
			return err
		}
		if err := lockGrantTarget(ctx, tx, op.UserID); err != nil {
			return err
		}
		if err := checkRegularGrant(ctx, tx, op.UserID, op.Bundle == "full_admin"); err != nil {
			return err
		}
		var err error
		assignments, err = insertMissingRoles(ctx, tx, op.UserID, bundleRoles(op.Bundle), nil, &op.Operator, "cli", reason)
		return err
	})
	return committed(assignments, err)
}
