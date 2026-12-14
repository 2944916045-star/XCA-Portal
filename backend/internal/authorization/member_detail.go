package authorization

import (
	"context"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/jackc/pgx/v5"
)

type MemberDetail struct {
	MemberSummary
	StatusHistory     []MemberStatusChange     `json:"status_history"`
	DepartmentHistory []MemberDepartmentPeriod `json:"department_history"`
}

type MemberStatusChange struct {
	PreviousStatus *string   `json:"previous_status"`
	Status         string    `json:"status"`
	ChangedAt      time.Time `json:"changed_at"`
}

type MemberDepartmentPeriod struct {
	DepartmentSlug string     `json:"department_slug"`
	AssignedAt     time.Time  `json:"assigned_at"`
	EndedAt        *time.Time `json:"ended_at"`
}

const memberHistoryLimit = 50

func (d domainRead) Member(userID string) (MemberDetail, error) {
	var detail MemberDetail
	err := d.lease.read(MembershipRead, func(ctx context.Context, tx pgx.Tx) error {
		id, valid := canonicalID(userID)
		if !valid {
			return ErrInvalid
		}
		member, err := scanMember(tx.QueryRow(ctx, memberSummarySQL+` WHERE u.id=$1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return account.ErrAccountNotFound
		}
		if err != nil {
			return ErrUnavailable
		}
		detail.MemberSummary = member
		if member.Version == 0 {
			detail.StatusHistory = []MemberStatusChange{}
			detail.DepartmentHistory = []MemberDepartmentPeriod{}
			return nil
		}
		detail.StatusHistory, err = memberHistory[MemberStatusChange](ctx, tx, id,
			`SELECT previous_status, status, changed_at FROM membership_status_history
			 WHERE user_id=$1 ORDER BY changed_at DESC, id DESC LIMIT $2`)
		if err != nil {
			return err
		}
		detail.DepartmentHistory, err = memberHistory[MemberDepartmentPeriod](ctx, tx, id,
			`SELECT department_slug, assigned_at, ended_at FROM membership_departments
			 WHERE user_id=$1 ORDER BY assigned_at DESC, id DESC LIMIT $2`)
		return err
	})
	return committed(detail, err)
}

func memberHistory[T any](ctx context.Context, tx pgx.Tx, id, query string) ([]T, error) {
	rows, err := tx.Query(ctx, query, id, memberHistoryLimit)
	if err != nil {
		return nil, ErrUnavailable
	}
	history, err := pgx.AppendRows([]T{}, rows, pgx.RowToStructByPos[T])
	if err != nil {
		return nil, ErrUnavailable
	}
	return history, nil
}
