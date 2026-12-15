package account

import (
	"context"
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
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
	if value == "" {
		return true
	}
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
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	name, bio := input.DisplayName, input.Bio
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 || name == "" ||
		!utf8.ValidString(bio) || utf8.RuneCountInString(bio) > 280 || utf8.RuneCountInString(input.ClassName) > 64 ||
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
	email, err := s.verifyProfileChange(ctx, tx, id, digest, input)
	if err != nil {
		// Keep failed attempts, but roll back successful proofs if any subsequent write fails.
		// 错码须计次；验证通过后若写入失败，验证码消费与资料一同回滚。
		if err == ErrInvalidProfileCode && tx.Commit(ctx) != nil {
			return result, ErrUnavailable
		}
		return result, err
	}
	err = result.scan(tx.QueryRow(ctx, `WITH changed_user AS (
		UPDATE users SET display_name = $2, email = $9, updated_at = clock_timestamp()
		WHERE id = $1 RETURNING display_name, email, updated_at
	), changed_profile AS (
		INSERT INTO account_profiles (user_id, bio, avatar_style, updated_at, version, college, major, class_name)
		SELECT $1, $3, $4, updated_at, $5, $6, $7, $8 FROM changed_user
		ON CONFLICT (user_id) DO UPDATE SET bio = EXCLUDED.bio, avatar_style = EXCLUDED.avatar_style,
			college = EXCLUDED.college, major = EXCLUDED.major, class_name = EXCLUDED.class_name,
			updated_at = EXCLUDED.updated_at, version = EXCLUDED.version
		RETURNING bio, avatar_style, college, major, class_name, updated_at, version
	) SELECT `+profileFieldsSQL+` FROM changed_user AS u CROSS JOIN changed_profile AS p`,
		id, input.DisplayName, input.Bio, input.AvatarStyle, input.Version+1, input.College, input.Major, input.ClassName, email))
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
