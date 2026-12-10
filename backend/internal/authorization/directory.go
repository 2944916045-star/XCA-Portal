package authorization

import (
	"context"
	"errors"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

func (s *Service) Catalog(ctx context.Context, token string) ([]CatalogRole, error) {
	result := []CatalogRole{}
	err := s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		if err := require(ctx, tx, actor, CatalogRead, Global()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT r.id, r.requires_active_member, r.web_delegable, array_agg(p.permission_id ORDER BY p.permission_id)
			FROM roles r JOIN role_permissions p ON r.id = p.role_id GROUP BY r.id ORDER BY r.id`)
		if err != nil {
			return ErrUnavailable
		}
		defer rows.Close()
		for rows.Next() {
			entry := CatalogRole{Scope: Global()}
			if rows.Scan(&entry.Role, &entry.RequiresActiveMember, &entry.WebDelegable, &entry.Permissions) != nil {
				return ErrUnavailable
			}
			result = append(result, entry)
		}
		if rows.Err() != nil {
			return ErrUnavailable
		}
		return nil
	})
	return committed(result, err)
}

type Page struct {
	Assignments []Assignment `json:"assignments"`
	NextCursor  *string      `json:"next_cursor"`
}

type Filter struct {
	UserID     string
	Role       Role
	ActiveOnly bool
	Limit      int
	Cursor     string
}

const assignmentColumns = `id::text, user_id::text, role_id, scope, granted_by::text, grant_operator, grant_source,
	grant_reason, granted_at, revoked_by::text, revoke_operator, revoke_source, revoke_reason, revoked_at`

type scanner interface{ Scan(...any) error }

func scanAssignment(row scanner) (a Assignment, err error) {
	err = row.Scan(&a.ID, &a.UserID, &a.Role, &a.Scope.Type, &a.GrantedBy, &a.GrantOperator, &a.GrantSource,
		&a.GrantReason, &a.GrantedAt, &a.RevokedBy, &a.RevokeOperator, &a.RevokeSource, &a.RevokeReason, &a.RevokedAt)
	return
}

func (s *Service) Assignments(ctx context.Context, token string, filter Filter) (Page, error) {
	result := Page{Assignments: []Assignment{}}
	err := s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		if err := require(ctx, tx, actor, AssignmentRead, Global()); err != nil {
			return err
		}
		if !validFilter(filter) {
			return ErrInvalid
		}
		if filter.Cursor != "" {
			var exists bool
			if tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_assignments WHERE id = $1)`, filter.Cursor).Scan(&exists) != nil {
				return ErrUnavailable
			}
			if !exists {
				return ErrInvalid
			}
		}
		return lookupAssignments(ctx, tx, filter, &result)
	})
	return committed(result, err)
}

func validFilter(filter Filter) bool {
	if filter.Limit < 1 || filter.Limit > 100 || (filter.Role != "" && filter.Role != AccessAdmin && filter.Role != MembershipAdmin) {
		return false
	}
	for _, value := range []string{filter.UserID, filter.Cursor} {
		if _, valid := canonicalID(value); value != "" && !valid {
			return false
		}
	}
	return true
}

func lookupAssignments(ctx context.Context, tx pgx.Tx, f Filter, page *Page) error {
	rows, err := tx.Query(ctx, `SELECT `+assignmentColumns+` FROM role_assignments
		WHERE (NULLIF($1, '') IS NULL OR user_id = NULLIF($1, '')::uuid)
		  AND ($2 = '' OR role_id = $2) AND (NOT $3::boolean OR revoked_at IS NULL)
		  AND (NULLIF($4, '') IS NULL OR (granted_at, id) <
		      (SELECT granted_at, id FROM role_assignments WHERE id = NULLIF($4, '')::uuid))
		ORDER BY granted_at DESC, id DESC LIMIT $5`, f.UserID, f.Role, f.ActiveOnly, f.Cursor, f.Limit+1)
	if err != nil {
		return ErrUnavailable
	}
	defer rows.Close()
	for rows.Next() {
		item, err := scanAssignment(rows)
		if err != nil {
			return ErrUnavailable
		}
		if len(page.Assignments) == f.Limit {
			page.NextCursor = &page.Assignments[len(page.Assignments)-1].ID
			break
		}
		page.Assignments = append(page.Assignments, item)
	}
	if rows.Err() != nil {
		return ErrUnavailable
	}
	return nil
}

func assignmentByID(ctx context.Context, tx pgx.Tx, id string) (Assignment, error) {
	entry, err := scanAssignment(tx.QueryRow(ctx, `SELECT `+assignmentColumns+` FROM role_assignments WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return entry, ErrNotFound
	}
	if err != nil {
		return entry, ErrUnavailable
	}
	return entry, nil
}
