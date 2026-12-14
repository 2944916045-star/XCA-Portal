package authorization

import (
	"context"
	"slices"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

type Overview struct {
	Membership *MembershipOverview `json:"membership"`
	RBAC       *RBACOverview       `json:"rbac"`
}

type MembershipOverview struct {
	Statuses          MembershipCounts `json:"statuses"`
	ActiveInvitations *int64           `json:"active_invitations"`
	Departments       DepartmentCounts `json:"departments"`
	Pending           []MemberSummary  `json:"pending"`
	Recent            []audit.Event    `json:"recent"`
}

type MembershipCounts struct {
	None      int64 `json:"none"`
	Pending   int64 `json:"pending"`
	Active    int64 `json:"active"`
	Suspended int64 `json:"suspended"`
	Left      int64 `json:"left"`
}

type DepartmentCounts struct {
	AI       int64 `json:"ai"`
	Hardware int64 `json:"hardware"`
	Networks int64 `json:"networks"`
	Events   int64 `json:"events"`
}

type RBACOverview struct {
	Total     int64         `json:"total"`
	Effective int64         `json:"effective"`
	Revoked   int64         `json:"revoked"`
	Recent    []audit.Event `json:"recent"`
}

const overviewLimit = 5

func (s *Service) Overview(ctx context.Context, token string) (Overview, error) {
	var result Overview
	err := s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		state, err := effective(ctx, tx, actor.UserID)
		if err != nil {
			return err
		}
		if slices.Contains(state.Permissions, MembershipRead) {
			result.Membership, err = membershipOverview(ctx, tx, slices.Contains(state.Permissions, AuditMembershipRead))
			if err != nil {
				return err
			}
			if slices.Contains(state.Permissions, InvitationRead) {
				var count int64
				if tx.QueryRow(ctx, `SELECT count(*) FROM invitations WHERE active_slot AND expires_at > statement_timestamp()`).Scan(&count) != nil {
					return ErrUnavailable
				}
				result.Membership.ActiveInvitations = &count
			}
		}
		if slices.Contains(state.Permissions, AssignmentRead) {
			result.RBAC, err = rbacOverview(ctx, tx, slices.Contains(state.Permissions, AuditRBACRead))
			if err != nil {
				return err
			}
		}
		if result.Membership == nil && result.RBAC == nil {
			return ErrForbidden
		}
		return nil
	})
	return committed(result, err)
}

func membershipOverview(ctx context.Context, tx pgx.Tx, canReadAudit bool) (*MembershipOverview, error) {
	var m MembershipOverview
	s, d := &m.Statuses, &m.Departments
	err := tx.QueryRow(ctx, `SELECT * FROM (
		SELECT count(*) FILTER (WHERE m.user_id IS NULL), count(*) FILTER (WHERE m.status='pending'),
			count(*) FILTER (WHERE m.status='active'), count(*) FILTER (WHERE m.status='suspended'), count(*) FILTER (WHERE m.status='left')
		FROM users u LEFT JOIN memberships m ON m.user_id=u.id
	) statuses CROSS JOIN (
		SELECT count(*) FILTER (WHERE department_slug='ai'), count(*) FILTER (WHERE department_slug='hardware'),
			count(*) FILTER (WHERE department_slug='networks'), count(*) FILTER (WHERE department_slug='events')
		FROM membership_departments WHERE ended_at IS NULL
	) departments`).Scan(&s.None, &s.Pending, &s.Active, &s.Suspended, &s.Left, &d.AI, &d.Hardware, &d.Networks, &d.Events)
	if err != nil {
		return nil, ErrUnavailable
	}
	rows, err := tx.Query(ctx, memberSummarySQL+` WHERE m.status='pending' ORDER BY u.id LIMIT $1`, overviewLimit)
	if err != nil {
		return nil, ErrUnavailable
	}
	m.Pending, err = pgx.AppendRows([]MemberSummary{}, rows, func(row pgx.CollectableRow) (MemberSummary, error) { return scanMember(row) })
	if err != nil {
		return nil, ErrUnavailable
	}
	m.Recent, err = overviewRecent(ctx, tx, audit.Membership, canReadAudit)
	return &m, err
}

func rbacOverview(ctx context.Context, tx pgx.Tx, canReadAudit bool) (*RBACOverview, error) {
	var r RBACOverview
	err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE `+assignmentEffectiveSQL+`),
		count(*) FILTER (WHERE a.revoked_at IS NOT NULL) FROM role_assignments a`+assignmentContextSQL).
		Scan(&r.Total, &r.Effective, &r.Revoked)
	if err != nil {
		return nil, ErrUnavailable
	}
	r.Recent, err = overviewRecent(ctx, tx, audit.RBAC, canReadAudit)
	return &r, err
}

func overviewRecent(ctx context.Context, tx pgx.Tx, domain audit.Domain, allowed bool) ([]audit.Event, error) {
	if !allowed {
		return []audit.Event{}, nil
	}
	page, err := lookupAudit(ctx, tx, []string{string(domain)}, AuditFilter{Limit: overviewLimit})
	return page.Events, err
}
