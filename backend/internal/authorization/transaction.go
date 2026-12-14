package authorization

import (
	"context"
	"slices"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

var mutationOptions = pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadWrite}

func (s *Service) transaction(ctx context.Context, options pgx.TxOptions, work func(pgx.Tx) error) error {
	if s == nil || s.pool == nil {
		return ErrUnavailable
	}
	tx, err := s.pool.BeginTx(ctx, options)
	if err != nil {
		return ErrUnavailable
	}
	var finished bool
	defer func() {
		if finished {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	err = work(tx)
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	if err != nil {
		return err
	}
	if tx.Commit(ctx) != nil {
		return ErrUnavailable
	}
	finished = true
	return nil
}

func currentActor(ctx context.Context, tx pgx.Tx, digest []byte) (*session.Principal, error) {
	actor, err := session.RecheckPrincipal(ctx, tx, digest)
	if err != nil {
		return nil, ErrUnavailable
	}
	if actor == nil {
		return nil, ErrUnauthenticated
	}
	if expected, ok := ctx.Value(expectedSubjectKey{}).(string); ok && actor.UserID != expected {
		return nil, ErrUnauthenticated
	}
	return actor, nil
}

// lockWriteActor takes all account locks in UUID order before taking the session lock.
// lockWriteActor 按 UUID 顺序获取全部账户锁，再获取会话锁。
func lockWriteActor(ctx context.Context, tx pgx.Tx, actor *session.Principal, digest []byte, targets []string) error {
	count, err := tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 OR id=ANY($2::text[]::uuid[]) ORDER BY id FOR UPDATE`, actor.UserID, targets)
	if err != nil {
		return ErrUnavailable
	}
	current, err := session.LockPrincipalSession(ctx, tx, digest, actor.UserID)
	if err != nil {
		return ErrUnavailable
	}
	if current == nil || current.UserID != actor.UserID {
		return ErrUnauthenticated
	}
	n := len(targets)
	if !slices.Contains(targets, actor.UserID) {
		n++
	}
	if count.RowsAffected() != int64(n) {
		return ErrNotFound
	}
	return nil
}

func (s *Service) withRead(ctx context.Context, token string, work func(pgx.Tx, *session.Principal) error) error {
	digest, valid := session.Digest(token)
	if !valid {
		return ErrUnauthenticated
	}
	return s.transaction(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		actor, err := currentActor(ctx, tx, digest)
		if err != nil {
			return err
		}
		if err := work(tx, actor); err != nil {
			return err
		}
		_, err = currentActor(ctx, tx, digest)
		return err
	})
}

func committed[T any](value T, err error) (T, error) {
	if err != nil {
		var zero T
		return zero, err
	}
	return value, nil
}
