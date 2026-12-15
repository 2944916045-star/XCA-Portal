package authorization

import (
	"context"
	"slices"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

// WithAuthorizedRead returns data only after authorization and work on the same read-only snapshot succeed.
// WithAuthorizedRead 仅在同一只读快照内完成授权和业务读取后返回数据。
func WithAuthorizedRead[T any](ctx context.Context, s *Service, token string, permission Permission, scope Scope, work func(ReadTx) (T, error)) (T, error) {
	var result T
	err := s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		if err := require(ctx, tx, actor, permission, scope); err != nil {
			return err
		}
		lease := &domainTx{ctx: ctx, tx: tx, permission: permission, actor: actor.UserID}
		var err error
		result, err = runWork(lease, ReadTx(domainRead{lease}), work)
		return err
	})
	return committed(result, err)
}

// WithAuthorizedWrite locks all affected accounts and rechecks authority after the last domain operation.
// WithAuthorizedWrite 锁定所有受影响账户，并在最后一个领域操作后复核授权。
func WithAuthorizedWrite[T any](ctx context.Context, s *Service, token string, permission Permission, scope Scope, targets []string, work func(WriteTx) (T, error)) (T, error) {
	var result T
	digest, valid := session.Digest(token)
	if !valid {
		return result, ErrUnauthenticated
	}
	err := s.transaction(ctx, mutationOptions, func(tx pgx.Tx) error {
		actor, err := currentActor(ctx, tx, digest)
		if err != nil {
			return err
		}
		if err := require(ctx, tx, actor, permission, scope); err != nil {
			return err
		}
		ids, err := targetIDs(targets)
		if err != nil {
			return err
		}
		if permission == MembershipManage {
			if err := lockDirectory(ctx, tx); err != nil {
				return err
			}
		}
		if err := lockWriteActor(ctx, tx, actor, digest, ids); err != nil {
			if err == ErrNotFound {
				return account.ErrAccountNotFound
			}
			return err
		}
		if err := require(ctx, tx, actor, permission, scope); err != nil {
			return err
		}
		lease := &domainTx{ctx: ctx, tx: tx, permission: permission, writable: true, targets: ids,
			actor: actor.UserID, digest: digest, consume: s.consume}
		result, err = runWork(lease, WriteTx(domainWrite{domainRead{lease}}), work)
		if err != nil {
			return err
		}
		if err := require(ctx, tx, actor, permission, scope); err != nil {
			return err
		}
		if !lease.proofExpires.IsZero() {
			return recheckWrite(ctx, tx, digest, lease.proofExpires)
		}
		_, err = currentActor(ctx, tx, digest)
		return err
	})
	return committed(result, err)
}

// Keep the earliest proof deadline for the final in-transaction session check.
// 提交前复核会话时，以本事务内最早到期的证明为准。
func (d *domainTx) confirm(proof, purpose, binding, reason string) error {
	if proof == "" || d.consume == nil {
		return ErrStepUp
	}
	expires, err := d.consume(d.ctx, d.tx, d.digest, proof, purpose, binding)
	if err != nil {
		return err
	}
	if expires.IsZero() {
		return ErrStepUp
	}
	if d.proofExpires.IsZero() || expires.Before(d.proofExpires) {
		d.proofExpires = expires
	}
	if err := audit.AttributeWeb(d.ctx, d.tx, d.actor, reason); err != nil {
		return ErrUnavailable
	}
	return nil
}

func targetIDs(targets []string) ([]string, error) {
	ids := make([]string, len(targets))
	for i, target := range targets {
		id, valid := canonicalID(target)
		if !valid {
			return nil, ErrInvalid
		}
		ids[i] = id
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

func runWork[T, H any](lease *domainTx, handle H, work func(H) (T, error)) (result T, err error) {
	defer func() {
		if failed := lease.close(); err == nil {
			err = failed
		}
	}()
	if work == nil {
		return result, ErrInvalid
	}
	return work(handle)
}
