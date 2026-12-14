package account

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrUnauthenticated        = errors.New("authentication_required")
	ErrInvalidProfile         = errors.New("invalid_profile")
	ErrProfileVersionConflict = errors.New("profile_version_conflict")
	ErrUnavailable            = auth.ErrUnavailable
)

type Service struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type Account struct {
	ID                   string    `json:"id"`
	LoginName            string    `json:"login_name"`
	Status               string    `json:"status"`
	AuthenticationMethod string    `json:"authentication_method"`
	CreatedAt            time.Time `json:"created_at"`
}

type Profile struct {
	DisplayName string    `json:"display_name"`
	Bio         string    `json:"bio"`
	AvatarStyle string    `json:"avatar_style"`
	UpdatedAt   time.Time `json:"updated_at"`
	Version     int64     `json:"version"`
}

type ProfileUpdate struct {
	DisplayName string `json:"display_name"`
	Bio         string `json:"bio"`
	AvatarStyle string `json:"avatar_style"`
	Version     int64  `json:"version"`
}

type Membership struct {
	Status      string       `json:"status"`
	JoinedAt    *time.Time   `json:"joined_at"`
	Departments []Department `json:"departments"`
}

type Department struct {
	Slug   string `json:"slug"`
	NameZH string `json:"name_zh"`
	NameEN string `json:"name_en"`
}

type Me struct {
	Account    Account     `json:"account"`
	Profile    Profile     `json:"profile"`
	Membership *Membership `json:"membership"`
}

const profileFieldsSQL = `u.display_name, COALESCE(p.bio, ''), COALESCE(p.avatar_style, 'default'), COALESCE(p.updated_at, u.updated_at), COALESCE(p.version, 1)`
const membershipFieldsSQL = `CASE WHEN m.user_id IS NOT NULL THEN jsonb_build_object(
	'status', m.status, 'joined_at', m.joined_at, 'departments', COALESCE((
		SELECT jsonb_agg(jsonb_build_object('slug', d.slug, 'name_zh', d.name_zh, 'name_en', d.name_en) ORDER BY d.position)
		FROM membership_departments AS md JOIN departments AS d ON d.slug = md.department_slug
		WHERE md.user_id = m.user_id AND md.ended_at IS NULL
	), '[]'::jsonb)) END`

func (s *Service) actorDigest(token string) ([]byte, error) {
	digest, ok := session.Digest(token)
	if !ok {
		return nil, ErrUnauthenticated
	}
	if s == nil || s.pool == nil {
		return nil, ErrUnavailable
	}
	return digest, nil
}

func accountReadError(err error) error {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrUnauthenticated
	case err != nil:
		return ErrUnavailable
	default:
		return nil
	}
}

func (s *Service) Me(ctx context.Context, token string) (Me, error) {
	var result Me
	digest, err := s.actorDigest(token)
	if err != nil {
		return result, err
	}
	var membership []byte
	a, p := &result.Account, &result.Profile
	err = s.pool.QueryRow(ctx, `SELECT u.id::text, u.login_name, u.status,
		COALESCE(s.authentication_method, 'unknown'), u.created_at, `+profileFieldsSQL+`, `+membershipFieldsSQL+
		session.PrincipalSourceSQL+`LEFT JOIN account_profiles AS p ON p.user_id = u.id LEFT JOIN memberships AS m ON m.user_id = u.id`+
		session.ActivePrincipalWhereSQL, digest).Scan(&a.ID, &a.LoginName, &a.Status, &a.AuthenticationMethod, &a.CreatedAt,
		&p.DisplayName, &p.Bio, &p.AvatarStyle, &p.UpdatedAt, &p.Version, &membership)
	if err := accountReadError(err); err != nil {
		return Me{}, err
	}
	if len(membership) != 0 && json.Unmarshal(membership, &result.Membership) != nil {
		return Me{}, ErrUnavailable
	}
	return result, nil
}

func (s *Service) Profile(ctx context.Context, token string) (Profile, error) {
	var result Profile
	digest, err := s.actorDigest(token)
	if err != nil {
		return result, err
	}
	err = s.pool.QueryRow(ctx, `SELECT `+profileFieldsSQL+session.PrincipalSourceSQL+
		`LEFT JOIN account_profiles AS p ON p.user_id = u.id`+session.ActivePrincipalWhereSQL, digest).
		Scan(&result.DisplayName, &result.Bio, &result.AvatarStyle, &result.UpdatedAt, &result.Version)
	if err := accountReadError(err); err != nil {
		return Profile{}, err
	}
	return result, nil
}

func (s *Service) Membership(ctx context.Context, token string) (*Membership, error) {
	digest, err := s.actorDigest(token)
	if err != nil {
		return nil, err
	}
	var data []byte
	err = s.pool.QueryRow(ctx, `SELECT `+membershipFieldsSQL+session.PrincipalSourceSQL+
		`LEFT JOIN memberships AS m ON m.user_id = u.id`+session.ActivePrincipalWhereSQL, digest).Scan(&data)
	if err := accountReadError(err); err != nil {
		return nil, err
	}
	var result *Membership
	if len(data) != 0 && json.Unmarshal(data, &result) != nil {
		return nil, ErrUnavailable
	}
	return result, nil
}

func (s *Service) Departments(ctx context.Context) ([]Department, error) {
	if s == nil || s.pool == nil {
		return nil, ErrUnavailable
	}
	rows, err := s.pool.Query(ctx, `SELECT slug, name_zh, name_en FROM departments ORDER BY position`)
	if err != nil {
		return nil, ErrUnavailable
	}
	result, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Department])
	if err != nil {
		return nil, ErrUnavailable
	}
	if result == nil {
		result = []Department{}
	}
	return result, nil
}
