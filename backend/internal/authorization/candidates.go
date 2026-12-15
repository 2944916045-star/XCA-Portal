package authorization

import (
	"context"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

type CandidateFilter struct {
	Q      string
	Role   Role
	Bundle string
	Limit  int
	Cursor string
}

func (f CandidateFilter) roles() []Role {
	if f.Bundle != "" {
		if f.Role != "" {
			return nil
		}
		return bundleRoles(f.Bundle)
	}
	if f.Role == "" {
		f.Role = MembershipAdmin
	}
	if !IsWebDelegable(f.Role) {
		return nil
	}
	return []Role{f.Role}
}

type Candidate struct {
	UserID      string `json:"user_id"`
	LoginName   string `json:"login_name"`
	DisplayName string `json:"display_name"`
}

type CandidatePage struct {
	Candidates []Candidate `json:"candidates"`
	NextCursor *string     `json:"next_cursor"`
}

func (s *Service) Candidates(ctx context.Context, token string, f CandidateFilter) (CandidatePage, error) {
	page := CandidatePage{Candidates: []Candidate{}}
	err := s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		if err := require(ctx, tx, actor, AssignmentGrant, Global()); err != nil {
			return err
		}
		roles := f.roles()
		if len(roles) == 0 || !validMemberFilter(MemberFilter{Q: f.Q, Limit: f.Limit, Cursor: f.Cursor}) {
			return ErrInvalid
		}
		searchID, ok := canonicalID(f.Q)
		if !ok {
			searchID = ""
		}
		rows, err := tx.Query(ctx, `SELECT u.id::text, u.login_name, u.display_name
			FROM users u JOIN memberships m ON m.user_id=u.id
			WHERE u.status='active' AND m.status='active' AND u.id<>$1
			  AND (SELECT count(*) FROM role_assignments a WHERE a.user_id=u.id
				AND a.role_id=ANY($2::text[]) AND a.scope='global' AND a.revoked_at IS NULL) < cardinality($2)
			  AND ($3='' OR strpos(u.login_name,lower($3))>0 OR strpos(lower(u.display_name),lower($3))>0
				OR u.id=NULLIF($4,'')::uuid)
			  AND ($5='' OR u.id>NULLIF($5,'')::uuid)
			ORDER BY u.id LIMIT $6`, actor.UserID, roles, f.Q, searchID, f.Cursor, f.Limit+1)
		if err != nil {
			return ErrUnavailable
		}
		defer rows.Close()
		for rows.Next() {
			if len(page.Candidates) == f.Limit {
				page.NextCursor = &page.Candidates[f.Limit-1].UserID
				break
			}
			var c Candidate
			if rows.Scan(&c.UserID, &c.LoginName, &c.DisplayName) != nil {
				return ErrUnavailable
			}
			page.Candidates = append(page.Candidates, c)
		}
		if rows.Err() != nil {
			return ErrUnavailable
		}
		return nil
	})
	return committed(page, err)
}
