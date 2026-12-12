package authorization

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type MemberReader interface {
	Members(MemberFilter) (MemberPage, error)
	Member(userID string) (MemberDetail, error)
}

type MemberFilter struct {
	Status        string
	Department    string
	AccountStatus string
	Q             string
	Limit         int
	Cursor        string
}

type MemberSummary struct {
	UserID           string     `json:"user_id"`
	LoginName        string     `json:"login_name"`
	DisplayName      string     `json:"display_name"`
	AccountStatus    string     `json:"account_status"`
	MembershipStatus string     `json:"membership_status"`
	JoinedAt         *time.Time `json:"joined_at"`
	DepartmentSlugs  []string   `json:"department_slugs"`
	Version          int64      `json:"version"`
}

type MemberPage struct {
	Members    []MemberSummary `json:"members"`
	NextCursor *string         `json:"next_cursor"`
}

func validDepartmentSlug(slug string) bool {
	switch slug {
	case "ai", "hardware", "networks", "events":
		return true
	}
	return false
}

func validMemberFilter(f MemberFilter) bool {
	if f.Limit < 1 || f.Limit > 50 || (f.Department != "" && !validDepartmentSlug(f.Department)) {
		return false
	}
	switch f.Status {
	case "", "none", "pending", "active", "suspended", "left":
	default:
		return false
	}
	switch f.AccountStatus {
	case "", "active", "disabled":
	default:
		return false
	}
	if f.Cursor != "" {
		if _, ok := canonicalID(f.Cursor); !ok {
			return false
		}
	}
	return f.Q == "" || (len(f.Q) <= 64*utf8.UTFMax && utf8.ValidString(f.Q) && utf8.RuneCountInString(f.Q) <= 64 &&
		strings.TrimSpace(f.Q) != "" && strings.IndexFunc(f.Q, unicode.IsControl) == -1)
}

const memberSummarySQL = `SELECT u.id::text, u.login_name, u.display_name, u.status, COALESCE(m.status, 'none'),
	m.joined_at, ARRAY(SELECT d.slug FROM membership_departments md JOIN departments d ON d.slug=md.department_slug
		WHERE md.user_id=u.id AND md.ended_at IS NULL ORDER BY d.position), COALESCE(m.version, 0)
	FROM users u LEFT JOIN memberships m ON m.user_id=u.id`

func scanMember(row scanner) (MemberSummary, error) {
	var m MemberSummary
	err := row.Scan(&m.UserID, &m.LoginName, &m.DisplayName, &m.AccountStatus, &m.MembershipStatus, &m.JoinedAt, &m.DepartmentSlugs, &m.Version)
	return m, err
}

func (d domainRead) Members(f MemberFilter) (MemberPage, error) {
	page := MemberPage{Members: []MemberSummary{}}
	err := d.lease.read(MembershipRead, func(ctx context.Context, tx pgx.Tx) error {
		if !validMemberFilter(f) {
			return ErrInvalid
		}
		searchID, validID := canonicalID(f.Q)
		if !validID {
			searchID = ""
		}
		rows, err := tx.Query(ctx, memberSummarySQL+`
			WHERE ($1='' OR COALESCE(m.status, 'none')=$1)
			  AND ($2='' OR EXISTS (SELECT FROM membership_departments md
				WHERE md.user_id=u.id AND md.department_slug=$2 AND md.ended_at IS NULL))
			  AND ($3='' OR u.status=$3)
			  AND ($4='' OR strpos(u.login_name,lower($4))>0 OR strpos(lower(u.display_name),lower($4))>0
				OR u.id=NULLIF($6,'')::uuid)
			  AND ($5='' OR u.id>NULLIF($5,'')::uuid)
			ORDER BY u.id LIMIT $7`, f.Status, f.Department, f.AccountStatus, f.Q, f.Cursor, searchID, f.Limit+1)
		if err != nil {
			return ErrUnavailable
		}
		defer rows.Close()
		for rows.Next() {
			if len(page.Members) == f.Limit {
				page.NextCursor = &page.Members[f.Limit-1].UserID
				continue
			}
			member, err := scanMember(rows)
			if err != nil {
				return ErrUnavailable
			}
			page.Members = append(page.Members, member)
		}
		if rows.Err() != nil {
			return ErrUnavailable
		}
		return nil
	})
	return committed(page, err)
}
