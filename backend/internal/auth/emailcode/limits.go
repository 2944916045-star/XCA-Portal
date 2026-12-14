package emailcode

import (
	"context"
	"encoding/binary"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/jackc/pgx/v5"
)

const (
	limitWindow       = 15 * time.Minute
	resendDelay       = time.Minute
	RequestDailyScope = "otp_request_daily"
)

func lockLimitSubjects(ctx context.Context, tx pgx.Tx, ipDigest, emailDigest []byte) error {
	for _, item := range []struct {
		namespace int32
		digest    []byte
	}{{1, ipDigest}, {2, emailDigest}} {
		key := int32(binary.BigEndian.Uint32(item.digest[:4]))
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::integer, $2::integer)`, item.namespace, key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) applyLimits(ctx context.Context, tx pgx.Tx, ipDigest, emailDigest, cooldownDigest []byte, now time.Time) (time.Duration, error) {
	start := now.UTC().Truncate(limitWindow)
	expiry := start.Add(limitWindow)
	var retry time.Duration
	limits := []struct {
		scope         string
		digest        []byte
		start, expiry time.Time
		max           int
		renewable     bool
	}{
		{"ip", ipDigest, start, expiry, s.limits.PerIP, false},
		{"email", emailDigest, start, expiry, s.limits.PerEmail, false},
		{"email_cooldown", cooldownDigest, time.Unix(0, 0).UTC(), now.Add(resendDelay), 1, true},
	}
	for _, limit := range limits {
		var count int
		var until time.Time
		err := tx.QueryRow(ctx, `SELECT count, expires_at FROM auth_rate_limits
			WHERE scope = $1 AND subject_digest = $2 AND window_start = $3`,
			limit.scope, limit.digest, limit.start).Scan(&count, &until)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		if err == nil && count >= limit.max && until.After(now) {
			retry = max(retry, until.Sub(now))
		}
	}
	day := now.UTC().Truncate(24 * time.Hour)
	digest := make([]byte, 32)
	if retry > 0 {
		var exhausted bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM auth_rate_limits
			WHERE scope = $4 AND subject_digest = $1 AND window_start = $2 AND count >= $3)`,
			digest, day, s.limits.DailyRequestBudget, RequestDailyScope).Scan(&exhausted)
		if err != nil {
			return 0, err
		}
		if exhausted {
			retry = max(retry, day.Add(24*time.Hour).Sub(now))
		}
		return retry, nil
	}
	// Charge every admitted attempt before eligibility to avoid revealing delivery or account status.
	// 在资格检查前为每个获准尝试计数，避免泄露投递或账户状态。
	count, until, err := ratelimit.Count(ctx, tx, RequestDailyScope, digest, now, day, day.Add(24*time.Hour), s.limits.DailyRequestBudget, false)
	if err != nil {
		return 0, err
	}
	if count > s.limits.DailyRequestBudget {
		return until.Sub(now), nil
	}
	for _, limit := range limits {
		if _, _, err := ratelimit.Count(ctx, tx, limit.scope, limit.digest, now, limit.start, limit.expiry, limit.max, limit.renewable); err != nil {
			return 0, err
		}
	}
	return 0, nil
}

// CleanExpiredRateLimits removes only windows that have already expired.
// CleanExpiredRateLimits 只删除已经过期的时间窗口。
func (s *Service) CleanExpiredRateLimits(ctx context.Context) (int64, error) {
	result, err := s.pool.Exec(ctx, `DELETE FROM auth_rate_limits WHERE expires_at <= clock_timestamp()`)
	if err != nil {
		return 0, auth.ErrUnavailable
	}
	return result.RowsAffected(), nil
}
