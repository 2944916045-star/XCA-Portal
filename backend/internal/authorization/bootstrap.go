package authorization

import (
	"context"
	"errors"
	"fmt"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/jackc/pgx/v5"
)

var ErrAccountInactive = errors.New("account_inactive")

// The directory and target account stay locked through membership, all grants and their audits.
// 从核验成员资格到授权与审计完成，始终持有目录锁和目标账户锁。
func establishFullAdmin(ctx context.Context, tx pgx.Tx, op Operation, reason string) (Assignment, error) {
	var history, effective bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM role_assignments WHERE role_id='access_admin'),
		EXISTS (SELECT`+effectiveFullAdmins+`)`).Scan(&history, &effective)
	if err != nil {
		return Assignment{}, ErrUnavailable
	}
	recovery := op.Action == "recover"
	if history != recovery || effective {
		return Assignment{}, ErrConflict
	}
	status, err := account.MembershipStatusInTx(ctx, tx, op.UserID)
	if err != nil {
		return Assignment{}, ErrUnavailable
	}
	if status != "" && status != "active" {
		return Assignment{}, fmt.Errorf("%w: membership_inactive (%s)", ErrConflict, status)
	}
	if err := audit.AttributeCLI(ctx, tx, op.Operator, reason); err != nil {
		return Assignment{}, ErrUnavailable
	}
	source := "cli_bootstrap"
	if recovery {
		// Retire an incomplete v11 grant before membership or ordinary grants could make it effective.
		// 先结束 v11 的不完整分配，避免建立成员资格或补授普通角色使旧分配生效。
		if _, err := tx.Exec(ctx, `UPDATE role_assignments SET revoked_at=clock_timestamp(),
			revoke_source='cli', revoke_reason=$2, revoke_operator=$3
			WHERE user_id=$1 AND role_id='access_admin' AND revoked_at IS NULL`, op.UserID, reason, op.Operator); err != nil {
			return Assignment{}, ErrUnavailable
		}
		source = "cli_recover"
	}
	if status == "" {
		if err := account.ActivateNewMemberInTx(ctx, tx, op.UserID); err != nil {
			return Assignment{}, ErrUnavailable
		}
	}
	if _, err := insertMissingRoles(ctx, tx, op.UserID, bundleRoles("operations_admin"), nil, &op.Operator, "cli", reason); err != nil {
		return Assignment{}, err
	}
	return insertAssignment(ctx, tx, op.UserID, AccessAdmin, nil, &op.Operator, source, reason)
}
