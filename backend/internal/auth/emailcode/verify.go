package emailcode

import (
	"context"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const maxAttempts = 5

// WithVerifiedChallenge runs the caller's session operation in the activation transaction.
// WithVerifiedChallenge 在账户激活事务中执行调用方的会话操作。
func (s *Service) WithVerifiedChallenge(ctx context.Context, flow, code string, finish func(context.Context, pgx.Tx, auth.Identity) error) error {
	return s.verify(ctx, flow, code, nil, finish)
}

func (s *Service) VerifyReauthentication(ctx context.Context, flow, code string, request []byte, finish func(context.Context, pgx.Tx, auth.Identity) error) error {
	if len(request) != 32 {
		return auth.ErrInvalidRequest
	}
	return s.verify(ctx, flow, code, request, finish)
}

func (s *Service) verify(ctx context.Context, flow, code string, request []byte, finish func(context.Context, pgx.Tx, auth.Identity) error) error {
	if s == nil {
		return auth.ErrUnavailable
	}
	if !validFlow(flow) || !validCode(code) || finish == nil {
		return auth.ErrInvalidRequest
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return auth.ErrUnavailable
	}
	defer tx.Rollback(context.Background())
	var email string
	var digest []byte
	var version, attempts int
	var invitationID, userID *string
	var expires time.Time
	var used, delivered *time.Time
	err = tx.QueryRow(ctx, `
		SELECT email, otp_digest, key_version, invitation_id::text, user_id::text,
		       expires_at, attempts, used_at, delivered_at
		FROM email_challenges WHERE flow_id = $1 AND reauth_request IS NOT DISTINCT FROM $2 FOR UPDATE`, flow, request).
		Scan(&email, &digest, &version, &invitationID, &userID, &expires, &attempts, &used, &delivered)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = equalDigest(signOTP(s.keys[s.keyVersion], flow, code), make([]byte, 32))
		return ErrInvalidCode
	}
	if err != nil {
		return auth.ErrUnavailable
	}
	key, exists := s.keys[version]
	if !exists {
		return auth.ErrUnavailable
	}
	matches := equalDigest(digest, challengeDigest(key, flow, code, request))
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return auth.ErrUnavailable
	}
	if used != nil || delivered == nil || !expires.After(now) || attempts >= maxAttempts || (invitationID == nil && userID == nil) {
		return ErrInvalidCode
	}
	if !matches {
		if _, err := tx.Exec(ctx, `UPDATE email_challenges SET attempts = attempts + 1 WHERE flow_id = $1`, flow); err != nil || tx.Commit(ctx) != nil {
			return auth.ErrUnavailable
		}
		return ErrInvalidCode
	}
	var identity auth.Identity
	if invitationID != nil {
		identity, err = activate(ctx, tx, *invitationID, email)
	} else {
		identity, err = activeUser(ctx, tx, *userID, email)
	}
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE email_challenges SET used_at = statement_timestamp()
		WHERE flow_id = $1 AND expires_at > statement_timestamp()`, flow)
	if err != nil {
		return auth.ErrUnavailable
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidCode
	}
	if err := finish(ctx, tx, identity); err != nil {
		if request != nil || errors.Is(err, auth.ErrOperationAbandoned) {
			return err
		}
		return auth.ErrUnavailable
	}
	if err := tx.Commit(ctx); err != nil {
		return auth.ErrUnavailable
	}
	return nil
}

func validFlow(flow string) bool {
	if len(flow) < 32 || len(flow) > 128 {
		return false
	}
	for _, c := range flow {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func validCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func activeUser(ctx context.Context, tx pgx.Tx, userID, email string) (auth.Identity, error) {
	var identity auth.Identity
	err := tx.QueryRow(ctx, `SELECT id::text, login_name, display_name FROM users WHERE id = $1::uuid AND email = $2 AND status = 'active' FOR UPDATE`, userID, email).
		Scan(&identity.UserID, &identity.LoginName, &identity.DisplayName)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Identity{}, ErrInvalidCode
	}
	if err != nil {
		return auth.Identity{}, auth.ErrUnavailable
	}
	return identity, nil
}

func activate(ctx context.Context, tx pgx.Tx, invitationID, email string) (auth.Identity, error) {
	var inviteEmail, login string
	err := tx.QueryRow(ctx, `SELECT email, login_name FROM invitations WHERE id = $1::uuid`, invitationID).Scan(&inviteEmail, &login)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Identity{}, ErrInvalidCode
	}
	if err != nil {
		return auth.Identity{}, auth.ErrUnavailable
	}
	if err := invitation.LockKeys(ctx, tx, inviteEmail, login); err != nil {
		return auth.Identity{}, auth.ErrUnavailable
	}
	var displayName string
	err = tx.QueryRow(ctx, `WITH locked AS (
			SELECT display_name, expires_at FROM invitations WHERE id = $1::uuid AND email = $2
			AND active_slot AND revoked_at IS NULL AND used_at IS NULL FOR UPDATE
		)
		SELECT display_name FROM locked WHERE expires_at > clock_timestamp()`, invitationID, email).Scan(&displayName)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.Identity{}, ErrInvalidCode
	}
	if err != nil {
		return auth.Identity{}, auth.ErrUnavailable
	}
	var identity auth.Identity
	err = tx.QueryRow(ctx, `INSERT INTO users (email, login_name, display_name, status) VALUES ($1, $2, $3, 'active') RETURNING id::text, login_name, display_name`, email, login, displayName).
		Scan(&identity.UserID, &identity.LoginName, &identity.DisplayName)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return auth.Identity{}, ErrInvalidCode
		}
		return auth.Identity{}, auth.ErrUnavailable
	}
	// A conflicting account insert can delay consumption past the invitation deadline.
	// 账号写入冲突可能让邀请在消费前过期。
	tag, err := tx.Exec(ctx, `UPDATE invitations SET active_slot = false, used_at = statement_timestamp(), user_id = $2::uuid
		WHERE id = $1::uuid AND expires_at > statement_timestamp()`, invitationID, identity.UserID)
	if err != nil {
		return auth.Identity{}, auth.ErrUnavailable
	}
	if tag.RowsAffected() == 0 {
		return auth.Identity{}, ErrInvalidCode
	}
	return identity, nil
}
