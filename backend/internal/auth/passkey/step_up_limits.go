package passkey

import (
	"context"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/jackc/pgx/v5"
)

const (
	stepUpWindow         = time.Minute
	stepUpOptionsUser    = 8
	stepUpOptionsSession = 4
	stepUpVerifyUser     = 16
	stepUpVerifySession  = 8
	stepUpVerifyFlow     = 3
)

// reserveStepUp commits accepted charges independently of the ceremony transaction.
// reserveStepUp 将已受理请求的额度独立于凭据验证事务提交。
func (p *Passkeys) reserveStepUp(ctx context.Context, token, purpose, flowID string, flow []byte) error {
	tx, digest, err := p.beginFor(ctx, token, purpose)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	actor, err := p.lockActor(ctx, tx, digest, false)
	if err != nil {
		return err
	}
	var now time.Time
	if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return auth.ErrUnavailable
	}
	var flowExpires time.Time
	var flowUnavailable bool
	if flow != nil {
		err := tx.QueryRow(ctx, `SELECT expires_at FROM passkey_step_up
      WHERE flow_id = $1 AND session_id = $2 AND user_id = $3 AND purpose = $4 AND rp_id = $5 AND origin = $6
      AND credential_id IS NULL AND expires_at > clock_timestamp()`,
			flow, actor.sessionID, actor.userID, purpose, p.rpID, p.origin).Scan(&flowExpires)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrUnavailable
		}
		flowUnavailable = errors.Is(err, pgx.ErrNoRows)
	}
	if err := p.admitStepUp(ctx, tx, actor, now, flowID, flowExpires); err != nil {
		return err
	}
	if err := p.commitAuthorized(ctx, tx, actor, nil); err != nil {
		return err
	}
	if flowUnavailable {
		return ErrPasskeyInvalidStepUp
	}
	return nil
}

func (p *Passkeys) admitStepUp(ctx context.Context, tx pgx.Tx, actor passkeyActor, now time.Time, flowID string, flowExpires time.Time) error {
	start := now.UTC().Truncate(stepUpWindow)
	expires := start.Add(stepUpWindow)
	sessionScope, userScope := "passkey_step_up_options_session", "passkey_step_up_options_user"
	sessionMax, userMax := stepUpOptionsSession, stepUpOptionsUser
	if flowID != "" {
		sessionScope, userScope = "passkey_step_up_verify_session", "passkey_step_up_verify_user"
		sessionMax, userMax = stepUpVerifySession, stepUpVerifyUser
	}
	if err := p.countStepUp(ctx, tx, sessionScope, actor.sessionID, now, start, expires, sessionMax); err != nil {
		return err
	}
	if !flowExpires.IsZero() {
		if err := p.countStepUp(ctx, tx, "passkey_step_up_verify_flow", flowID, now, flowExpires.Add(-passkeyChallengeTTL), flowExpires, stepUpVerifyFlow); err != nil {
			return err
		}
	}
	return p.countStepUp(ctx, tx, userScope, actor.userID, now, start, expires, userMax)
}

func (p *Passkeys) countStepUp(ctx context.Context, tx pgx.Tx, scope, subject string, now, start, end time.Time, limit int) error {
	digest := ratelimit.SubjectDigest(p.rateLimitKey, scope, subject)
	count, until, err := ratelimit.Count(ctx, tx, scope, digest, now, start, end, limit, false)
	if err != nil {
		return auth.ErrUnavailable
	}
	if count > limit {
		return passkeyRetry(until.Sub(now))
	}
	return nil
}
