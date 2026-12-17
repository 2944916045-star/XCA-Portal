package session

import (
	"context"
	"errors"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

// Principal identifies a server-validated account, without granting membership or permissions.
// Principal 标识由服务端验证的账户，不授予成员资格或权限。
type Principal struct {
	UserID string
}

// PrincipalSourceSQL and ActivePrincipalWhereSQL give same-snapshot resource reads a shared session predicate.
// PrincipalSourceSQL 与 ActivePrincipalWhereSQL 为同一快照内的资源读取提供统一会话判定。
const PrincipalSourceSQL = ` FROM sessions AS s JOIN users AS u ON u.id = s.user_id `
const ActivePrincipalWhereSQL = ` WHERE s.session_digest = $1 AND s.revoked_at IS NULL
	AND s.expires_at > clock_timestamp() AND u.status = 'active'`

// Suspension hides the request without clearing an unfinished setup on the account.
// 暂停成员资格时隐藏提示，不清除账户尚未完成的初始化标记。
const ProfileSetupRequiredSQL = `(u.profile_setup_pending AND EXISTS (
	SELECT FROM memberships AS m WHERE m.user_id = u.id AND m.status = 'active'))`

type principalQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func resolvePrincipal(ctx context.Context, query principalQuerier, digest []byte, lock string) (*Principal, error) {
	var result Principal
	err := query.QueryRow(ctx, `SELECT u.id::text`+PrincipalSourceSQL+ActivePrincipalWhereSQL+lock, digest).Scan(&result.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	return &result, nil
}

func (s *Sessions) ResolvePrincipal(ctx context.Context, token string) (*Principal, error) {
	digest, ok := Digest(token)
	if !ok {
		return nil, nil
	}
	if s == nil || s.pool == nil {
		return nil, auth.ErrUnavailable
	}
	return resolvePrincipal(ctx, s.pool, digest, "")
}

// LockPrincipal validates and serializes a mutation against account changes and session revocation.
// LockPrincipal 验证身份，并使写入与账户变更和会话撤销串行。
func LockPrincipal(ctx context.Context, tx pgx.Tx, digest []byte) (*Principal, error) {
	owner, err := resolvePrincipal(ctx, tx, digest, ` FOR UPDATE OF u`)
	if err != nil || owner == nil {
		return nil, err
	}
	return LockPrincipalSession(ctx, tx, digest, owner.UserID)
}

// LockPrincipalSession locks only the session after its owner's account has been locked.
// LockPrincipalSession 在调用方锁定所属账户后单独锁定会话。
func LockPrincipalSession(ctx context.Context, tx pgx.Tx, digest []byte, lockedUserID string) (*Principal, error) {
	tag, err := tx.Exec(ctx, `SELECT 1 FROM sessions WHERE session_digest=$1 AND user_id=$2 FOR SHARE`, digest, lockedUserID)
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	if tag.RowsAffected() == 0 {
		return nil, nil
	}
	// A lock wait can outlive the session without any row changing.
	// 即使记录没有改变，行锁等待期间会话也可能过期。
	return RecheckPrincipal(ctx, tx, digest)
}

// RecheckPrincipal rejects a session that expired while a transaction was in progress.
// RecheckPrincipal 拒绝事务执行期间已过期的会话。
func RecheckPrincipal(ctx context.Context, tx pgx.Tx, digest []byte) (*Principal, error) {
	return resolvePrincipal(ctx, tx, digest, "")
}
