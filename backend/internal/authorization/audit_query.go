package authorization

import (
	"context"
	"errors"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

var ErrAuditNotFound = errors.New("audit_event_not_found")

type AuditFilter struct {
	Domain, Operation, ActorID, Operator, TargetUserID, TargetType string
	RoleAssignmentID, DepartmentAssignmentID, CorrelationID        string
	EventID, InvitationID, ActorSource, From, To, Cursor           string
	Limit                                                          int
}

type AuditPage struct {
	Events     []audit.Event `json:"events"`
	NextCursor *string       `json:"next_cursor"`
}

func (s *Service) withAuditRead(ctx context.Context, token string, work func(pgx.Tx, []string) error) error {
	return s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		state, err := effective(ctx, tx, actor.UserID)
		if err != nil {
			return err
		}
		var domains []string
		for _, permission := range state.Permissions {
			switch permission {
			case AuditMembershipRead:
				domains = append(domains, string(audit.Membership))
			case AuditRBACRead:
				domains = append(domains, string(audit.RBAC))
			}
		}
		if len(domains) == 0 {
			return ErrForbidden
		}
		return work(tx, domains)
	})
}

func (s *Service) Audit(ctx context.Context, token string, f AuditFilter) (AuditPage, error) {
	var page AuditPage
	err := s.withAuditRead(ctx, token, func(tx pgx.Tx, domains []string) error {
		var err error
		page, err = lookupAudit(ctx, tx, domains, f)
		return err
	})
	return committed(page, err)
}

// Resolve the upstream ID through the same visibility predicate as the event itself.
// 上游标识与事件自身使用相同的可见域约束。
const visibleAudit = `SELECT e.id::text, e.domain, e.operation, e.actor_source, e.actor_id::text, e.operator,
	e.target_type, e.target_user_id::text, e.invitation_id::text, e.department_assignment_id::text, e.department_slug,
	e.role_assignment_id::text, e.role_id, e.before_state, e.after_state,
	CASE WHEN e.upstream_event_id IS NULL OR p.id IS NOT NULL THEN e.reason END, e.correlation_id::text,
	p.id::text, e.occurred_at
	FROM audit_events e LEFT JOIN audit_events p ON p.id=e.upstream_event_id AND p.domain=ANY($1::text[])
	WHERE e.domain=ANY($1::text[])`

func scanAudit(row scanner) (e audit.Event, err error) {
	err = row.Scan(&e.ID, &e.Domain, &e.Operation, &e.ActorSource, &e.ActorID, &e.Operator, &e.TargetType,
		&e.TargetUserID, &e.InvitationID, &e.DepartmentAssignmentID, &e.DepartmentSlug, &e.RoleAssignmentID, &e.RoleID,
		&e.BeforeState, &e.AfterState, &e.Reason, &e.CorrelationID, &e.UpstreamEventID, &e.OccurredAt)
	if e.Reason != nil && !audit.SafeText(*e.Reason) {
		e.Reason = nil
	}
	if e.Operator != nil && !audit.SafeText(*e.Operator) {
		e.Operator = nil
	}
	return
}

func (s *Service) AuditEvent(ctx context.Context, token, id string) (audit.Event, error) {
	var event audit.Event
	err := s.withAuditRead(ctx, token, func(tx pgx.Tx, domains []string) error {
		if _, ok := canonicalID(id); !ok {
			return ErrInvalid
		}
		var err error
		event, err = scanAudit(tx.QueryRow(ctx, visibleAudit+` AND e.id=$2`, domains, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAuditNotFound
		}
		if err != nil {
			return ErrUnavailable
		}
		return nil
	})
	return committed(event, err)
}

func lookupAudit(ctx context.Context, tx pgx.Tx, domains []string, f AuditFilter) (AuditPage, error) {
	window, err := f.window()
	if err != nil {
		return AuditPage{}, err
	}
	rows, err := tx.Query(ctx, visibleAudit+`
		AND ($2='' OR e.domain=$2) AND ($3='' OR e.operation=$3)
		AND ($4='' OR e.actor_id=NULLIF($4,'')::uuid) AND ($5='' OR e.target_user_id=NULLIF($5,'')::uuid)
		AND ($6='' OR e.target_type=$6) AND ($7='' OR e.correlation_id=NULLIF($7,'')::uuid)
		AND ($8='' OR e.id=NULLIF($8,'')::uuid)
		AND ($9='' OR e.operator=$9) AND ($10='' OR e.role_assignment_id=NULLIF($10,'')::uuid)
		AND ($11='' OR e.department_assignment_id=NULLIF($11,'')::bigint)
		AND ($12::timestamptz IS NULL OR e.occurred_at >= $12) AND ($13::timestamptz IS NULL OR e.occurred_at <= $13)
		AND ($14::timestamptz IS NULL OR (e.occurred_at,e.id)<($14,NULLIF($15,'')::uuid))
		AND ($16='' OR e.invitation_id=NULLIF($16,'')::uuid) AND ($17='' OR e.actor_source=$17)
		ORDER BY e.occurred_at DESC,e.id DESC LIMIT $18`, domains, f.Domain, f.Operation, f.ActorID, f.TargetUserID,
		f.TargetType, f.CorrelationID, f.EventID, f.Operator, f.RoleAssignmentID, f.DepartmentAssignmentID,
		window.from, window.to, window.cursorAt, window.cursorID, f.InvitationID, f.ActorSource, f.Limit+1)
	if err != nil {
		return AuditPage{}, ErrUnavailable
	}
	defer rows.Close()
	page := AuditPage{Events: []audit.Event{}}
	for rows.Next() {
		if len(page.Events) == f.Limit {
			last := page.Events[f.Limit-1]
			cursor := timeCursor(last.OccurredAt, last.ID)
			page.NextCursor = &cursor
			break
		}
		event, err := scanAudit(rows)
		if err != nil {
			return AuditPage{}, ErrUnavailable
		}
		page.Events = append(page.Events, event)
	}
	if rows.Err() != nil {
		return AuditPage{}, ErrUnavailable
	}
	return page, nil
}
