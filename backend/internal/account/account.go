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
	ErrLoginNameUnavailable   = errors.New("login_name_unavailable")
	ErrUnavailable            = auth.ErrUnavailable
)

type Service struct {
	pool  *pgxpool.Pool
	codes ProfileCodes
}

func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func NewWithProfileCodes(pool *pgxpool.Pool, codes ProfileCodes) *Service {
	return &Service{pool: pool, codes: codes}
}

type Account struct {
	ID                   string    `json:"id"`
	Status               string    `json:"status"`
	AuthenticationMethod string    `json:"authentication_method"`
	CreatedAt            time.Time `json:"created_at"`
}

type Profile struct {
	LoginName   string    `json:"login_name"`
	RealName    string    `json:"real_name"`
	Bio         string    `json:"bio"`
	AvatarStyle string    `json:"avatar_style"`
	College     string    `json:"college"`
	Major       string    `json:"major"`
	ClassName   string    `json:"class_name"`
	Email       string    `json:"email"`
	UpdatedAt   time.Time `json:"updated_at"`
	Version     int64     `json:"version"`
}

type ProfileUpdate struct {
	LoginName   string  `json:"login_name"`
	RealName    string  `json:"real_name"`
	Bio         string  `json:"bio"`
	AvatarStyle string  `json:"avatar_style"`
	College     string  `json:"college"`
	Major       string  `json:"major"`
	ClassName   string  `json:"class_name"`
	Version     int64   `json:"version"`
	FlowID      string  `json:"flow_id,omitempty"`
	Code        string  `json:"code,omitempty"`
	NewEmail    *string `json:"new_email,omitempty"`
	NewFlowID   string  `json:"new_flow_id,omitempty"`
	NewCode     string  `json:"new_code,omitempty"`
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

const profileFieldsSQL = `u.login_name, COALESCE(p.real_name, ''), COALESCE(p.bio, ''), COALESCE(p.avatar_style, 'default'),
	COALESCE(p.college, ''), COALESCE(p.major, ''), COALESCE(p.class_name, ''), u.email,
	COALESCE(p.updated_at, u.updated_at), COALESCE(p.version, 1)`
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
	a := &result.Account
	err = result.Profile.scan(s.pool.QueryRow(ctx, `SELECT `+profileFieldsSQL+`, u.id::text, u.status,
		COALESCE(s.authentication_method, 'unknown'), u.created_at, `+membershipFieldsSQL+
		session.PrincipalSourceSQL+`LEFT JOIN account_profiles AS p ON p.user_id = u.id LEFT JOIN memberships AS m ON m.user_id = u.id`+
		session.ActivePrincipalWhereSQL, digest), &a.ID, &a.Status, &a.AuthenticationMethod, &a.CreatedAt, &membership)
	if err := accountReadError(err); err != nil {
		return Me{}, err
	}
	if len(membership) != 0 && json.Unmarshal(membership, &result.Membership) != nil {
		return Me{}, ErrUnavailable
	}
	return result, nil
}

func (p *Profile) scan(row pgx.Row, extra ...any) error {
	fields := make([]any, 0, 10+len(extra))
	fields = append(fields, &p.LoginName, &p.RealName, &p.Bio, &p.AvatarStyle, &p.College, &p.Major, &p.ClassName, &p.Email, &p.UpdatedAt, &p.Version)
	return row.Scan(append(fields, extra...)...)
}

func (s *Service) Profile(ctx context.Context, token string) (Profile, error) {
	var result Profile
	digest, err := s.actorDigest(token)
	if err != nil {
		return result, err
	}
	err = result.scan(s.pool.QueryRow(ctx, `SELECT `+profileFieldsSQL+session.PrincipalSourceSQL+
		`LEFT JOIN account_profiles AS p ON p.user_id = u.id`+session.ActivePrincipalWhereSQL, digest))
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
