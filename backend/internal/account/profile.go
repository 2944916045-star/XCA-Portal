package account

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

const MaxProfileVersion = 9007199254740991

func cleanProfile(input ProfileUpdate) (ProfileUpdate, error) {
	if input.Version < 1 || input.Version > MaxProfileVersion {
		return ProfileUpdate{}, ErrInvalidProfile
	}
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	name, bio := input.DisplayName, input.Bio
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 || name == "" ||
		!utf8.ValidString(bio) || utf8.RuneCountInString(bio) > 280 ||
		strings.ContainsFunc(name, unicode.IsControl) ||
		strings.ContainsFunc(bio, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return ProfileUpdate{}, ErrInvalidProfile
	}
	switch input.AvatarStyle {
	case "default", "ocean", "forest", "amber", "slate":
		return input, nil
	default:
		return ProfileUpdate{}, ErrInvalidProfile
	}
}

func (s *Service) UpdateProfile(ctx context.Context, token string, input ProfileUpdate) (Profile, error) {
	var result Profile
	digest, err := s.actorDigest(token)
	if err != nil {
		return result, err
	}
	input, err = cleanProfile(input)
	if err != nil {
		return result, err
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return result, ErrUnavailable
	}
	defer tx.Rollback(context.Background())
	principal, err := session.LockPrincipal(ctx, tx, digest)
	if err != nil {
		return result, err
	}
	if principal == nil {
		return result, ErrUnauthenticated
	}
	id := principal.UserID
	// Read the version in a fresh statement after the user lock has serialized writers, including the first insert.
	// 在用户行锁串行化所有写入后，使用新语句读取版本，首条资料的插入也受锁保护。
	if err := checkProfileVersion(ctx, tx, id, input.Version); err != nil {
		return result, err
	}
	err = tx.QueryRow(ctx, `WITH changed_user AS (
		UPDATE users SET display_name = $2, updated_at = clock_timestamp() WHERE id = $1 RETURNING display_name, updated_at
	), changed_profile AS (
		INSERT INTO account_profiles (user_id, bio, avatar_style, updated_at, version)
		SELECT $1, $3, $4, updated_at, $5 FROM changed_user
		ON CONFLICT (user_id) DO UPDATE SET bio = EXCLUDED.bio, avatar_style = EXCLUDED.avatar_style,
			updated_at = EXCLUDED.updated_at, version = EXCLUDED.version
		RETURNING bio, avatar_style, updated_at, version
	) SELECT u.display_name, p.bio, p.avatar_style, p.updated_at, p.version FROM changed_user AS u CROSS JOIN changed_profile AS p`,
		id, input.DisplayName, input.Bio, input.AvatarStyle, input.Version+1).
		Scan(&result.DisplayName, &result.Bio, &result.AvatarStyle, &result.UpdatedAt, &result.Version)
	if err != nil {
		return Profile{}, ErrUnavailable
	}
	current, err := session.RecheckPrincipal(ctx, tx, digest)
	if err != nil {
		return Profile{}, err
	}
	if current == nil || current.UserID != id {
		return Profile{}, ErrUnauthenticated
	}
	if err := tx.Commit(ctx); err != nil {
		return Profile{}, ErrUnavailable
	}
	return result, nil
}

func checkProfileVersion(ctx context.Context, tx pgx.Tx, id string, expected int64) error {
	var current int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT version FROM account_profiles WHERE user_id = $1), 1)`,
		id).Scan(&current); err != nil {
		return ErrUnavailable
	}
	if current != expected {
		return ErrProfileVersionConflict
	}
	if current == MaxProfileVersion {
		return ErrUnavailable
	}
	return nil
}
