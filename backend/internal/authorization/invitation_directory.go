package authorization

import (
	"context"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
)

type InvitationFilter struct {
	Status, CreatorID, RequestID, From, To, Cursor string
	RequestIDs                                     []string
	Limit                                          int
}

type AdminInvitation struct {
	invitation.Preset
	ID          string     `json:"id"`
	MaskedEmail string     `json:"masked_email"`
	LoginName   string     `json:"login_name"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	UsedAt      *time.Time `json:"used_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
	UserID      *string    `json:"user_id"`
	CreatorID   *string    `json:"creator_id"`
	Operator    *string    `json:"operator"`
	Reason      *string    `json:"reason"`
}

type InvitationPage struct {
	Invitations []AdminInvitation `json:"invitations"`
	NextCursor  *string           `json:"next_cursor"`
}

// Do not load the token digest, original address or display name into a directory response.
// 目录查询不读取凭据摘要、原始邮箱或显示名称。
const invitationSelect = `SELECT i.id::text,
	CASE WHEN position('@' IN i.email)>2 THEN left(i.email,1) ELSE '' END || '…@' || split_part(i.email,'@',2),
	i.login_name, ` + invitation.StatusSQL + `, i.created_at, i.expires_at, i.used_at, i.revoked_at, i.user_id::text,
	a.actor_id::text, a.operator, a.reason, i.account_type, i.department_slugs, i.roles FROM invitations i
	LEFT JOIN audit_events a ON a.invitation_id=i.id AND a.domain='membership' AND a.operation='invitation.created'`

func scanInvitation(row scanner) (item AdminInvitation, err error) {
	err = row.Scan(&item.ID, &item.MaskedEmail, &item.LoginName, &item.Status, &item.CreatedAt, &item.ExpiresAt,
		&item.UsedAt, &item.RevokedAt, &item.UserID, &item.CreatorID, &item.Operator, &item.Reason,
		&item.AccountType, &item.DepartmentSlugs, &item.Roles)
	return
}

func invitationByID(ctx context.Context, tx pgx.Tx, id string) (AdminInvitation, error) {
	item, err := scanInvitation(tx.QueryRow(ctx, invitationSelect+` WHERE i.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminInvitation{}, invitation.ErrNotFound
	}
	if err != nil {
		return AdminInvitation{}, ErrUnavailable
	}
	return item, nil
}

func (d domainRead) Invitation(id string) (AdminInvitation, error) {
	var result AdminInvitation
	err := d.lease.read(InvitationRead, func(ctx context.Context, tx pgx.Tx) error {
		if _, ok := canonicalID(id); !ok {
			return ErrInvalid
		}
		var err error
		result, err = invitationByID(ctx, tx, id)
		return err
	})
	return committed(result, err)
}

func (f InvitationFilter) window() (auditWindow, error) {
	if f.Limit < 1 || f.Limit > 50 || len(f.RequestIDs) > invitation.MaxBatchSize || (f.RequestID != "" && f.RequestIDs != nil) {
		return auditWindow{}, ErrInvalid
	}
	for _, id := range f.RequestIDs {
		if _, valid := canonicalID(id); !valid {
			return auditWindow{}, ErrInvalid
		}
	}
	for _, id := range []string{f.CreatorID, f.RequestID} {
		if id != "" {
			if _, valid := canonicalID(id); !valid {
				return auditWindow{}, ErrInvalid
			}
		}
	}
	switch f.Status {
	case "", "active", "used", "revoked", "expired":
		return timeWindow(f.From, f.To, f.Cursor)
	}
	return auditWindow{}, ErrInvalid
}

func (d domainRead) Invitations(f InvitationFilter) (InvitationPage, error) {
	page := InvitationPage{Invitations: []AdminInvitation{}}
	err := d.lease.read(InvitationRead, func(ctx context.Context, tx pgx.Tx) error {
		w, err := f.window()
		if err != nil {
			return err
		}
		ids := f.RequestIDs
		if f.RequestID != "" {
			ids = []string{f.RequestID}
		}
		rows, err := tx.Query(ctx, invitationSelect+`
			WHERE ($1='' OR (`+invitation.StatusSQL+`)=$1)
			AND ($2='' OR a.actor_id=NULLIF($2,'')::uuid)
			AND ($3::text[] IS NULL OR (i.request_id=ANY($3::text[]::uuid[]) AND a.actor_id=$4))
			AND ($5::timestamptz IS NULL OR i.created_at >= $5) AND ($6::timestamptz IS NULL OR i.created_at <= $6)
			AND ($7::timestamptz IS NULL OR (i.created_at,i.id)<($7,NULLIF($8,'')::uuid))
			ORDER BY i.created_at DESC,i.id DESC LIMIT $9`, f.Status, f.CreatorID, ids, d.lease.actor,
			w.from, w.to, w.cursorAt, w.cursorID, f.Limit+1)
		if err != nil {
			return ErrUnavailable
		}
		defer rows.Close()
		for rows.Next() {
			if len(page.Invitations) == f.Limit {
				last := page.Invitations[f.Limit-1]
				cursor := timeCursor(last.CreatedAt, last.ID)
				page.NextCursor = &cursor
				break
			}
			item, err := scanInvitation(rows)
			if err != nil {
				return ErrUnavailable
			}
			page.Invitations = append(page.Invitations, item)
		}
		if rows.Err() != nil {
			return ErrUnavailable
		}
		return nil
	})
	return committed(page, err)
}
