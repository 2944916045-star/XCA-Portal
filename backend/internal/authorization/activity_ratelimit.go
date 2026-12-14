package authorization

import (
	"context"
	"math"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

// PulseRateRule defines a durable PostgreSQL rate-limit bucket shared across restarts and instances.
// PulseRateRule 定义跨进程重启与多实例共享的 PostgreSQL 持久限流配额。
type PulseRateRule struct {
	Scope   string
	Subject string
	Window  time.Duration
	Max     int
}

// ResolveActiveSessionUser identifies an active session's user ID for rate-limit scoping without exposing DB access.
// ResolveActiveSessionUser 为限流归属解析有效会话的用户标识，不向业务层暴露数据库连接。
func (s *Service) ResolveActiveSessionUser(ctx context.Context, token string) string {
	digest, valid := session.Digest(token)
	if !valid || s.pool == nil {
		return ""
	}
	var userID string
	_ = s.pool.QueryRow(ctx, `SELECT s.user_id::text FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.session_digest = $1 AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp() AND u.status = 'active'`, digest).Scan(&userID)
	return userID
}

// CheckPulseFailureBudget checks durable failure budgets in PostgreSQL without incrementing valid traffic.
// CheckPulseFailureBudget 只读核验 PostgreSQL 持久失败配额，不消耗合法签到的配额。
func (s *Service) CheckPulseFailureBudget(ctx context.Context, hmacKey []byte, rules []PulseRateRule) (int, error) {
	if s.pool == nil || len(hmacKey) == 0 || len(rules) == 0 {
		return 0, nil
	}
	var maxRetry int
	err := s.transaction(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return ErrUnavailable
		}
		for _, rule := range rules {
			if rule.Subject == "" || rule.Max <= 0 || rule.Window <= 0 {
				continue
			}
			digest := ratelimit.SubjectDigest(hmacKey, rule.Scope, rule.Subject)
			var count int
			var until time.Time
			err := tx.QueryRow(ctx, `SELECT count, expires_at FROM auth_rate_limits
				WHERE scope = $1 AND subject_digest = $2 AND expires_at > $3
				ORDER BY expires_at DESC LIMIT 1`, rule.Scope, digest, now).Scan(&count, &until)
			if err == pgx.ErrNoRows {
				continue
			}
			if err != nil {
				return ErrUnavailable
			}
			if count >= rule.Max {
				secs := max(1, int(math.Ceil(until.Sub(now).Seconds())))
				if secs > maxRetry {
					maxRetry = secs
				}
			}
		}
		return nil
	})
	return maxRetry, err
}

// RecordPulseFailure increments durable PostgreSQL failure counters so invalid attempts survive restarts.
// RecordPulseFailure 递增 PostgreSQL 持久失败计数，确保无效口令与挑战试探在重启后仍受限。
func (s *Service) RecordPulseFailure(ctx context.Context, hmacKey []byte, rules []PulseRateRule) {
	if s.pool == nil || len(hmacKey) == 0 || len(rules) == 0 {
		return
	}
	_ = s.transaction(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
			return err
		}
		for _, rule := range rules {
			if rule.Subject == "" || rule.Max <= 0 || rule.Window <= 0 {
				continue
			}
			digest := ratelimit.SubjectDigest(hmacKey, rule.Scope, rule.Subject)
			start := now.Truncate(rule.Window)
			expiry := start.Add(rule.Window)
			_, _, err := ratelimit.Count(ctx, tx, rule.Scope, digest, now, start, expiry, rule.Max, true)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
