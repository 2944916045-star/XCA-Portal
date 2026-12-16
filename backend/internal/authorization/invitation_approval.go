package authorization

import (
	"context"
	"errors"
	"slices"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
)

// The same grants must authorize confirmation, creation and activation, even after a later regrant.
// 确认、创建和激活必须依赖同一组授权，撤销后重新授予不恢复旧审批。
func (d *invitationDecision) bindApproval(ctx context.Context, tx pgx.Tx, actor string, write bool) error {
	if d.purpose == InvitationRevokePurpose {
		return d.bindRevocation(ctx, tx, actor, write)
	}
	member := d.input.AccountType == invitation.Member
	managed := len(d.input.Roles) != 0
	departments := d.input.DepartmentSlugs
	for _, row := range d.batch {
		if row.Input.AccountType != invitation.Member {
			continue
		}
		member = true
		managed = managed || len(row.Input.Roles) != 0
		for _, slug := range row.Input.DepartmentSlugs {
			if !slices.Contains(departments, slug) {
				departments = append(departments, slug)
			}
		}
	}
	if !member {
		return nil
	}
	approval, err := membershipApproval(ctx, tx, actor, departments, managed, write)
	if err != nil {
		return err
	}
	d.binding = invitationDigest(d.binding, approval.membership, approval.access, approval.activity)
	return nil
}

// On writes the caller already holds the approver account lock used by revocation and suspension.
// 写入时调用方已持有撤销角色和暂停成员资格所需的审批人账户锁。
func membershipApproval(ctx context.Context, tx pgx.Tx, actor string, departments []string, managed, write bool) (invitationApproval, error) {
	var approval invitationApproval
	if managed {
		if err := approval.loadGlobal(ctx, tx, actor, write); err != nil {
			return invitationApproval{}, err
		}
	}
	permissions := []string{string(InvitationCreate), string(MembershipManage)}
	if len(departments) != 0 {
		permissions = append(permissions, string(DepartmentManage))
	}
	grants := `SELECT a.id` + effectiveEntitlements + ` AND a.role_id='membership_admin'
		AND p.permission_id=ANY($2::text[]) ORDER BY p.permission_id`
	available := `SELECT slug FROM departments WHERE slug=ANY($1::text[]) ORDER BY slug COLLATE "C"`
	if write {
		grants += ` FOR SHARE OF a, p`
		available += ` FOR KEY SHARE`
	}
	err := tx.QueryRow(ctx, `SELECT id::text FROM (`+grants+`) granted GROUP BY id
		HAVING count(*)=cardinality($2::text[])`, actor, permissions).Scan(&approval.membership)
	if errors.Is(err, pgx.ErrNoRows) {
		return invitationApproval{}, ErrForbidden
	}
	if err != nil {
		return invitationApproval{}, ErrUnavailable
	}
	if len(departments) > 0 {
		rows, err := tx.Exec(ctx, available, departments)
		if err != nil {
			return invitationApproval{}, ErrUnavailable
		}
		if rows.RowsAffected() != int64(len(departments)) {
			return invitationApproval{}, ErrInvalid
		}
	}
	return approval, nil
}

type InvitationActivation struct {
	LoginName, DisplayName string
	CreatesMember          bool
	creator, reason        string
	departments, roles     []string
}

// Discover lock keys first, then decide from the locked invitation and its immutable creation event.
// 先定位加锁对象，再依据锁定的邀请和不可变的创建事件作出决定。
func LockInvitationActivation(ctx context.Context, tx pgx.Tx, id, email string) (InvitationActivation, error) {
	var result InvitationActivation
	var approver string
	var managed bool
	err := tx.QueryRow(ctx, `SELECT i.login_name, coalesce(a.user_id::text,''), cardinality(i.roles)>0 FROM invitations i
		LEFT JOIN role_assignments a ON a.id=i.approval_assignment_id WHERE i.id=$1 AND i.email=$2`, id, email).
		Scan(&result.LoginName, &approver, &managed)
	if errors.Is(err, pgx.ErrNoRows) {
		return InvitationActivation{}, invitation.ErrNotFound
	}
	if err != nil {
		return InvitationActivation{}, ErrUnavailable
	}
	if managed {
		if err := lockDirectory(ctx, tx); err != nil {
			return InvitationActivation{}, err
		}
	}
	if approver != "" {
		active, err := lockTarget(ctx, tx, approver)
		if err != nil {
			return InvitationActivation{}, err
		}
		if !active {
			return InvitationActivation{}, ErrForbidden
		}
	}
	if err := invitation.LockKeys(ctx, tx, email, result.LoginName); err != nil {
		return InvitationActivation{}, ErrUnavailable
	}
	var preset invitation.Preset
	var original invitationApproval
	var creator, reason string
	err = tx.QueryRow(ctx, `WITH locked AS (
		SELECT id, display_name, expires_at, account_type, department_slugs, roles,
			approval_assignment_id, approval_access_id, approval_activity_id
		FROM invitations WHERE id=$1 AND email=$2 AND login_name=$3 AND active_slot
		AND revoked_at IS NULL AND used_at IS NULL FOR UPDATE
	)
	SELECT i.display_name, i.account_type, i.department_slugs, i.roles,
		coalesce(i.approval_assignment_id::text,''), coalesce(i.approval_access_id::text,''), coalesce(i.approval_activity_id::text,''),
		coalesce(e.actor_id::text,''), coalesce(e.reason,'') FROM locked i
	LEFT JOIN audit_events e ON i.account_type='member' AND e.invitation_id=i.id
		AND e.operation='invitation.created' AND e.actor_source='web'
	WHERE i.expires_at > clock_timestamp()`, id, email, result.LoginName).
		Scan(&result.DisplayName, &preset.AccountType, &preset.DepartmentSlugs, &preset.Roles,
			&original.membership, &original.access, &original.activity, &creator, &reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return InvitationActivation{}, invitation.ErrNotFound
	}
	if err != nil {
		return InvitationActivation{}, ErrUnavailable
	}
	if !preset.Valid() || (preset.AccountType == invitation.Member) != (original.membership != "") ||
		managed != (len(preset.Roles) != 0) || managed != (original.access != "") || managed != (original.activity != "") {
		return InvitationActivation{}, ErrInvalid
	}
	if preset.AccountType == invitation.Portal {
		return result, nil
	}
	if _, valid := reasonText(reason); !valid || creator == "" || creator != approver {
		return InvitationActivation{}, ErrForbidden
	}
	current, err := membershipApproval(ctx, tx, creator, preset.DepartmentSlugs, managed, true)
	if err != nil {
		return InvitationActivation{}, err
	}
	if current != original {
		return InvitationActivation{}, ErrForbidden
	}
	result.CreatesMember = true
	result.creator, result.reason = creator, reason
	result.departments, result.roles = preset.DepartmentSlugs, preset.Roles
	return result, nil
}

// The use event belongs to the invitee; subsequent changes in the same correlation belong to the approver.
// 使用事件归于受邀人，同一关联标识下的成员及部门变更归于审批人。
func (a InvitationActivation) ApplyPreset(ctx context.Context, tx pgx.Tx, userID string) error {
	if !a.CreatesMember {
		return nil
	}
	if err := audit.AttributeWeb(ctx, tx, a.creator, a.reason); err != nil {
		return ErrUnavailable
	}
	if err := account.ActivateNewMemberInTx(ctx, tx, userID); err != nil {
		return err
	}
	for _, slug := range a.departments {
		if err := account.SetDepartmentAssignmentInTx(ctx, tx, userID, slug, true); err != nil {
			return err
		}
	}
	// Reverse lexical order places the dependent access grant after both supporting grants.
	// 逆字典序授予，确保角色管理分配晚于它所依赖的另两项分配。
	for _, role := range slices.Backward(a.roles) {
		if _, err := insertAssignment(ctx, tx, userID, Role(role), &a.creator, nil, "web", a.reason); err != nil {
			return err
		}
	}
	return nil
}
