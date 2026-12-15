package gallery

import (
	"context"
	"errors"
	"strings"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

type Access struct {
	Member    bool `json:"member"`
	CanReview bool `json:"canReview"`
}

func (a Access) CanSubmit() bool { return a.Member || a.CanReview }

func (s *Store) Access(ctx context.Context, user string) (Access, error) {
	var a Access
	err := s.pool.QueryRow(ctx, `SELECT is_member, can_review FROM gallery.access WHERE user_id=$1`, user).Scan(&a.Member, &a.CanReview)
	if errors.Is(err, pgx.ErrNoRows) {
		return Access{}, nil
	}
	return a, err
}

func (s *Store) Submit(ctx context.Context, user string, input Submission) (string, error) {
	if !session.ValidOperationID(input.RequestID) || input.Project.validate() != nil {
		return "", ErrInvalid
	}
	// A retry can only retrieve the same author's identical submission.
	// 仅当投稿人和内容均一致时，重试才会返回已有记录。
	var id string
	err := s.pool.QueryRow(ctx, `INSERT INTO gallery.projects (author_id,request_id,content)
 SELECT user_id,$2,$3::jsonb FROM gallery.access WHERE user_id=$1 AND (is_member OR can_review)
 ON CONFLICT (author_id,request_id) DO NOTHING RETURNING id::text`, user, input.RequestID, input.Project).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	a, err := s.Access(ctx, user)
	if err != nil {
		return "", err
	}
	if !a.CanSubmit() {
		return "", ErrForbidden
	}
	err = s.pool.QueryRow(ctx, `SELECT id::text FROM gallery.projects WHERE author_id=$1 AND request_id=$2 AND content=$3::jsonb`, user, input.RequestID, input.Project).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrConflict
	}
	return id, err
}

func (s *Store) Review(ctx context.Context, user string, input Review) error {
	input.Reason = strings.TrimSpace(input.Reason)
	if !session.ValidOperationID(input.ProjectID) || !validText(input.Reason, 500) {
		return ErrInvalid
	}
	previous := "pending"
	switch input.Decision {
	case "approved":
		input.Reason = ""
	case "withdrawn":
		previous = "approved"
	case "rejected":
	default:
		return ErrInvalid
	}
	if input.Decision != "approved" && input.Reason == "" {
		return ErrInvalid
	}
	// One statement commits the status change and its audit record together.
	// 状态变更和审核记录在同一条语句中提交。
	result, err := s.pool.Exec(ctx, `WITH changed AS (
 UPDATE gallery.projects SET status=$2 WHERE id=$1 AND status=$3
 AND EXISTS (SELECT 1 FROM gallery.access WHERE user_id=$4 AND can_review)
 RETURNING id)
 INSERT INTO gallery.reviews (project_id,reviewer_id,decision,reason)
 SELECT id,$4,$2,$5 FROM changed`, input.ProjectID, input.Decision, previous, user, input.Reason)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

func (s *Store) Published(ctx context.Context) ([]Project, error) {
	return s.list(ctx, `SELECT id::text,content,status,submitted_at,'' FROM gallery.projects
 WHERE status='approved' ORDER BY submitted_at DESC,id`)
}

func (s *Store) Mine(ctx context.Context, user string) ([]Project, error) {
	return s.list(ctx, `SELECT p.id::text,p.content,p.status,p.submitted_at,coalesce(r.reason,'')
 FROM gallery.projects p LEFT JOIN gallery.reviews r ON r.project_id=p.id AND r.decision=p.status
 WHERE p.author_id=$1 ORDER BY p.submitted_at DESC,p.id`, user)
}

func (s *Store) Pending(ctx context.Context, user string) ([]Project, error) {
	return s.list(ctx, `SELECT id::text,content,status,submitted_at,'' FROM gallery.projects
 WHERE status='pending' AND EXISTS (SELECT 1 FROM gallery.access WHERE user_id=$1 AND can_review)
 ORDER BY submitted_at,id`, user)
}

func (s *Store) list(ctx context.Context, query string, args ...any) ([]Project, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Project, error) {
		var p Project
		err := row.Scan(&p.ID, &p.Content, &p.Status, &p.SubmittedAt, &p.Reason)
		return p, err
	})
}
