package invitation

import (
	"context"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/jackc/pgx/v5"
)

const MaxBatchSize = 20

type BatchEntry struct {
	Input     CreateInput
	RequestID string
}

type BatchResult struct {
	ID, Token string
}

type BatchConflict struct {
	Position int
}

func (BatchConflict) Error() string { return ErrConflict.Error() }
func (BatchConflict) Unwrap() error { return ErrConflict }

// CreateBatchInTx withholds partial results and leaves rollback or commit to the authorized caller.
// CreateBatchInTx 不返回部分结果，回滚与提交由授权事务负责。
func CreateBatchInTx(ctx context.Context, tx pgx.Tx, entries []BatchEntry) ([]BatchResult, error) {
	if len(entries) == 0 || len(entries) > MaxBatchSize {
		return nil, ErrInvalidInput
	}
	emails, logins, requests := make([]string, len(entries)), make([]string, len(entries)), make([]string, len(entries))
	var inputs [MaxBatchSize]CreateInput
	for i, entry := range entries {
		input, err := NormalizeCreate(entry.Input)
		if err != nil || input.Email != entry.Input.Email || entry.RequestID == "" ||
			input.LoginName != "" && input.LoginName != entry.Input.LoginName ||
			input.DisplayName != "" && input.DisplayName != entry.Input.DisplayName {
			return nil, ErrInvalidInput
		}
		if err := input.resolveNames(); err != nil {
			return nil, err
		}
		inputs[i] = input
		emails[i], logins[i], requests[i] = input.Email, input.LoginName, entry.RequestID
	}
	if err := account.LockIdentities(ctx, tx, emails, logins, requests); err != nil {
		return nil, err
	}
	if err := releaseExpired(ctx, tx, emails, logins); err != nil {
		return nil, err
	}
	results := make([]BatchResult, len(entries))
	for i, entry := range entries {
		created, token, err := insertLocked(ctx, tx, inputs[i], &entry.RequestID)
		if err == ErrConflict {
			return nil, BatchConflict{Position: i + 1}
		}
		if err != nil {
			return nil, err
		}
		results[i] = BatchResult{ID: created.ID, Token: token}
	}
	return results, nil
}
