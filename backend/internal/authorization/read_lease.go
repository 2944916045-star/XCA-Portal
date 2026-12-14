package authorization

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// A collection read cannot be used to widen a target-limited write lease.
// 集合读取不能扩大受目标限制的写入句柄范围。
func (d *domainTx) read(need Permission, op func(context.Context, pgx.Tx) error) error {
	return d.collection(need, false, op)
}

// Invitations have no target account; their stable target is checked against the proof.
// 邀请没有目标账户，其稳定标识由二次认证证明核验。
func (d *domainTx) collection(need Permission, write bool, op func(context.Context, pgx.Tx) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tx == nil {
		return ErrUnavailable
	}
	if d.failed != nil {
		return d.failed
	}
	if d.writable != write || d.permission != need || len(d.targets) != 0 {
		d.failed = ErrForbidden
	} else {
		d.failed = op(d.ctx, d.tx)
	}
	return d.failed
}
