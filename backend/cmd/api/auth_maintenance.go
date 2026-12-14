package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/emailcode"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

const authMaintenanceInterval = 5 * time.Minute

// maintainAuth bounds expiry cleanup work and reports only aggregate quota usage.
// maintainAuth 限制过期记录清理的工作量，并仅记录汇总额度。
func maintainAuth(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration, budget config.OTPLimits, logger *slog.Logger) {
	ticker := time.NewTicker(authMaintenanceInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		authMaintenanceOnce(ctx, pool, timeout, budget, logger)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func authMaintenanceOnce(parent context.Context, pool *pgxpool.Pool, timeout time.Duration, budget config.OTPLimits, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	const cleanup = `
  WITH rate_limits AS (
   DELETE FROM auth_rate_limits WHERE (scope, subject_digest, window_start) IN (
    SELECT scope, subject_digest, window_start FROM auth_rate_limits WHERE expires_at <= statement_timestamp()
    ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED)
  ), email AS (
   DELETE FROM email_challenges WHERE flow_id IN (SELECT flow_id FROM email_challenges
    WHERE expires_at <= statement_timestamp() ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED)
  ), passkeys AS (
   DELETE FROM passkey_challenges WHERE flow_id IN (SELECT flow_id FROM passkey_challenges
    WHERE expires_at <= statement_timestamp() ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED)
  )
  DELETE FROM passkey_step_up WHERE flow_id IN (SELECT flow_id FROM passkey_step_up
   WHERE expires_at <= statement_timestamp() ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED)
 `
	if _, err := pool.Exec(ctx, cleanup); err != nil {
		if parent.Err() == nil {
			logger.Warn("auth expiry cleanup failed")
		}
	}
	logOTPQuota(ctx, pool, budget, logger)
}

func logOTPQuota(ctx context.Context, pool *pgxpool.Pool, budget config.OTPLimits, logger *slog.Logger) {
	var requested, mailedDay, mailedMonth, legacy int
	err := pool.QueryRow(ctx, `
 SELECT COALESCE(SUM(count) FILTER (WHERE scope = $1), 0),
  COALESCE(SUM(count) FILTER (WHERE scope = $2), 0),
  COALESCE(SUM(count) FILTER (WHERE scope = $3), 0),
  COALESCE(SUM(count) FILTER (WHERE scope = 'otp_daily'), 0)
 FROM auth_rate_limits
 WHERE (scope IN ($1, $2, 'otp_daily') AND window_start = date_trunc('day', statement_timestamp(), 'UTC'))
  OR (scope = $3 AND window_start = date_trunc('month', statement_timestamp(), 'UTC'))
 `, emailcode.RequestDailyScope, emailcode.MailDailyScope, emailcode.MailMonthlyScope).
		Scan(&requested, &mailedDay, &mailedMonth, &legacy)
	if err != nil {
		logger.Warn("otp quota sampling failed")
		return
	}
	level := slog.LevelInfo
	if requested*5 >= budget.DailyRequestBudget*4 || (mailedDay+legacy)*5 >= budget.DailyMailBudget*4 ||
		mailedMonth*5 >= budget.MonthlyMailBudget*4 {
		level = slog.LevelWarn
	}
	logger.Log(ctx, level, "otp quota usage", "requests_today", requested, "daily_request_budget", budget.DailyRequestBudget,
		"delivery_reservations_today", mailedDay, "daily_mail_budget", budget.DailyMailBudget,
		"delivery_reservations_month", mailedMonth, "monthly_mail_budget", budget.MonthlyMailBudget,
		"legacy_admission_upper_bound_today", legacy)
}
