package account

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const MaxProfileVersion = 9007199254740991

//go:embed academics.json
var academicDirectory []byte

var majorsByCollege = func() map[string][]string {
	var directory map[string][]string
	if err := json.Unmarshal(academicDirectory, &directory); err != nil {
		panic(err)
	}
	return directory
}()

func validAcademics(college, major string) bool {
	if college == "" {
		return major == ""
	}
	return slices.Contains(majorsByCollege[college], major)
}

var classPattern = regexp.MustCompile(`^[0-9]{4}级[1-4]班$`)

func validClassName(value string, now time.Time) bool {
	if !classPattern.MatchString(value) {
		return false
	}
	year, _ := strconv.Atoi(value[:4])
	// The new cohort opens on October 1 in Beijing, independent of the host timezone.
	// 按北京时间 10 月 1 日开放新年级，不依赖服务器所在时区。
	current, month, _ := now.UTC().Add(8 * time.Hour).Date()
	return year >= 2015 && (year < current || year == current && month > time.September)
}

func cleanProfile(input ProfileUpdate) (ProfileUpdate, error) {
	if input.Version < 1 || input.Version > MaxProfileVersion {
		return ProfileUpdate{}, ErrInvalidProfile
	}
	if !validAcademics(input.College, input.Major) || !utf8.ValidString(input.ClassName) ||
		strings.ContainsFunc(input.ClassName, unicode.IsControl) {
		return ProfileUpdate{}, ErrInvalidProfile
	}
	login, err := NormalizeLogin(input.LoginName)
	if err != nil || strings.ContainsFunc(input.RealName, unicode.IsControl) {
		return ProfileUpdate{}, ErrInvalidProfile
	}
	input.LoginName = login
	input.RealName = strings.TrimSpace(input.RealName)
	name, bio := input.RealName, input.Bio
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 ||
		!utf8.ValidString(bio) || utf8.RuneCountInString(bio) > 280 || utf8.RuneCountInString(input.ClassName) > 64 ||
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

func checkLoginAvailable(ctx context.Context, tx pgx.Tx, login string) error {
	// Use the same lock as invitation creation and activation, then read a fresh snapshot.
	// 与邀请创建和激活共用登录名锁，取得锁后再读取最新状态。
	if err := LockIdentities(ctx, tx, nil, []string{login}, nil); err != nil {
		return ErrUnavailable
	}
	var reserved bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM users WHERE login_name = $1) OR
		EXISTS (SELECT FROM invitations WHERE login_name = $1 AND active_slot AND expires_at > clock_timestamp())`, login).Scan(&reserved)
	if err != nil {
		return ErrUnavailable
	}
	if reserved {
		return ErrLoginNameUnavailable
	}
	return nil
}

func (s *Service) verifyProfileChange(ctx context.Context, tx pgx.Tx, id string, digest []byte, input *ProfileUpdate) (string, bool, error) {
	var current Profile
	var setup bool
	err := current.scan(tx.QueryRow(ctx, `SELECT `+profileFieldsSQL+`, `+session.ProfileSetupRequiredSQL+`
		FROM users u LEFT JOIN account_profiles p ON p.user_id = u.id WHERE u.id = $1`, id), &setup)
	if err != nil {
		return "", false, ErrUnavailable
	}
	if current.Version != input.Version {
		return "", false, ErrProfileVersionConflict
	}
	if current.Version == MaxProfileVersion {
		return "", false, ErrUnavailable
	}
	// Verifying a new email never completes setup, even when the saved fields are already populated.
	// 更换邮箱不完成初始化，即使原有资料已经填全。
	if input.NewEmail != nil {
		next, err := s.verifyEmailChange(ctx, tx, id, digest, &current, input)
		return next, false, err
	}
	if setup && input.RealName == "" {
		return "", false, ErrInvalidProfile
	}
	if input.College == "" || !validClassName(input.ClassName, time.Now()) {
		return "", false, ErrInvalidProfile
	}
	if input.FlowID != "" || input.Code != "" || input.NewFlowID != "" || input.NewCode != "" {
		return "", false, ErrInvalidProfile
	}
	if input.LoginName != current.LoginName {
		if err := checkLoginAvailable(ctx, tx, input.LoginName); err != nil {
			return "", false, err
		}
	}
	return current.Email, setup, nil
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
	email, setup, err := s.verifyProfileChange(ctx, tx, id, digest, &input)
	if err != nil {
		// Keep failed attempts, but roll back successful proofs if any subsequent write fails.
		// 错码须计次；验证通过后若写入失败，验证码消费与资料一同回滚。
		if err == ErrInvalidProfileCode && tx.Commit(ctx) != nil {
			return result, ErrUnavailable
		}
		return result, err
	}
	err = result.scan(tx.QueryRow(ctx, `WITH changed_user AS (
		UPDATE users SET login_name = $2, email = $3, updated_at = clock_timestamp(),
			display_name = CASE WHEN login_name <> $2 OR $4 THEN $2 ELSE display_name END,
			profile_setup_pending = profile_setup_pending AND NOT $4
		WHERE id = $1 RETURNING login_name, email, updated_at
	), changed_profile AS (
		INSERT INTO account_profiles (user_id, real_name, bio, avatar_style, college, major, class_name, updated_at, version)
		SELECT $1, $5, $6, $7, $8, $9, $10, updated_at, $11 FROM changed_user
		ON CONFLICT (user_id) DO UPDATE SET real_name = EXCLUDED.real_name, bio = EXCLUDED.bio, avatar_style = EXCLUDED.avatar_style,
			college = EXCLUDED.college, major = EXCLUDED.major, class_name = EXCLUDED.class_name,
			updated_at = EXCLUDED.updated_at, version = EXCLUDED.version
		RETURNING real_name, bio, avatar_style, college, major, class_name, updated_at, version
	) SELECT `+profileFieldsSQL+` FROM changed_user AS u CROSS JOIN changed_profile AS p`,
		id, input.LoginName, email, setup, input.RealName, input.Bio, input.AvatarStyle, input.College, input.Major, input.ClassName, input.Version+1))
	if err != nil {
		var violation *pgconn.PgError
		if errors.As(err, &violation) && violation.Code == "23505" && violation.ConstraintName == "users_login_name_key" {
			return Profile{}, ErrLoginNameUnavailable
		}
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
