package authorization

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/jackc/pgx/v5"
)

// ReadTx exposes domain operations, never the underlying SQL connection or transaction.
// ReadTx 仅提供领域操作，不公开底层 SQL 连接或事务。
type ReadTx interface {
	MembershipStatus(userID string) (string, error)
}

// WriteTx can change only the declared targets under the permission checked for this transaction.
// WriteTx 仅能依本次核验的权限变更已声明的目标账户。
type WriteTx interface {
	ReadTx
	SetMembershipStatus(userID, next string) error
	SetDepartmentAssignment(userID, slug string, assigned bool) error
}

type domainTx struct {
	mu         sync.Mutex
	ctx        context.Context
	tx         pgx.Tx
	permission Permission
	writable   bool
	targets    []string
	failed     error
}

type domainRead struct{ lease *domainTx }
type domainWrite struct{ domainRead }

func (d *domainTx) close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tx = nil
	d.ctx = nil
	d.targets = nil
	return d.failed
}

func (d *domainTx) use(id string, need Permission, op func(context.Context, pgx.Tx, string) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tx == nil {
		return ErrUnavailable
	}
	if d.failed != nil {
		return d.failed
	}
	id, valid := canonicalID(id)
	// A manager can inspect the status needed to validate their own declared write targets.
	// 管理者可读取本次写入目标的成员状态，用于校验业务条件。
	validationRead := d.writable && need == MembershipRead && (d.permission == MembershipManage || d.permission == DepartmentManage)
	switch {
	case !valid:
		d.failed = ErrInvalid
	case d.permission != need && !validationRead, d.writable && !slices.Contains(d.targets, id):
		d.failed = ErrForbidden
	default:
		d.failed = op(d.ctx, d.tx, id)
		if errors.Is(d.failed, account.ErrUnavailable) {
			d.failed = ErrUnavailable
		}
	}
	return d.failed
}

func (d domainRead) MembershipStatus(userID string) (string, error) {
	var status string
	err := d.lease.use(userID, MembershipRead, func(ctx context.Context, tx pgx.Tx, id string) error {
		var err error
		status, err = account.MembershipStatusInTx(ctx, tx, id)
		return err
	})
	return status, err
}

func (d domainWrite) SetMembershipStatus(userID, next string) error {
	return d.lease.use(userID, MembershipManage, func(ctx context.Context, tx pgx.Tx, id string) error {
		return account.SetMembershipStatusInTx(ctx, tx, id, next)
	})
}

func (d domainWrite) SetDepartmentAssignment(userID, slug string, assigned bool) error {
	return d.lease.use(userID, DepartmentManage, func(ctx context.Context, tx pgx.Tx, id string) error {
		return account.SetDepartmentAssignmentInTx(ctx, tx, id, slug, assigned)
	})
}
