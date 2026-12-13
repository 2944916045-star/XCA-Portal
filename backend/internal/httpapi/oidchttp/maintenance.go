package oidchttp

import (
	"context"
	"log/slog"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Maintain runs expiry cleanup and drains due logout notifications until the API shuts down.
// Maintain 定期清理过期记录并投递到期的退出通知，直至 API 服务关闭。
func Maintain(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config) {
	if cfg.OIDCIssuer == "" {
		return
	}
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	var nextCleanup time.Time
	for ctx.Err() == nil {
		if now := time.Now(); !now.Before(nextCleanup) {
			nextCleanup = now.Add(time.Minute)
			if err := cleanupOIDC(ctx, pool, cfg.DependencyTimeout); err != nil && ctx.Err() == nil {
				slog.Warn("oidc expiry cleanup failed")
			}
		}
		worked, err := dispatchLogout(ctx, pool, cfg)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("oidc logout queue update failed")
			}
		} else if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		}
	}
}

// Each code has at most one token; deleting a redeemed code cascades only after its token expires.
// 每个授权码至多关联一个令牌，只有令牌过期后才级联删除已兑换的授权码和令牌。
func cleanupOIDC(parent context.Context, db *pgxpool.Pool, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	_, err := db.Exec(ctx, `
		UPDATE oidc_sessions SET revoked_at=clock_timestamp() WHERE sid IN (
			SELECT o.sid FROM oidc_sessions o JOIN sessions s ON s.id=o.session_id
			WHERE o.revoked_at IS NULL AND s.expires_at<=statement_timestamp()
			ORDER BY s.expires_at LIMIT 1000 FOR UPDATE OF o SKIP LOCKED);
		DELETE FROM oidc_requests WHERE digest IN (
			SELECT digest FROM oidc_requests WHERE expires_at<=statement_timestamp()
			ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED);
		DELETE FROM oidc_logouts WHERE digest IN (
			SELECT digest FROM oidc_logouts WHERE expires_at<=statement_timestamp()
			ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED);
		DELETE FROM oidc_codes WHERE digest IN (
			SELECT c.digest FROM oidc_codes c LEFT JOIN oidc_tokens t ON t.code_digest=c.digest
			WHERE c.expires_at<=statement_timestamp() AND
				(t.expires_at<=statement_timestamp() OR (t.digest IS NULL AND c.used_at IS NULL))
			ORDER BY c.expires_at LIMIT 1000 FOR UPDATE OF c SKIP LOCKED);
		DELETE FROM oidc_sessions WHERE sid IN (
			SELECT o.sid FROM oidc_sessions o WHERE o.revoked_at<=statement_timestamp()-interval '24 hours'
			AND NOT EXISTS (SELECT FROM oidc_codes c WHERE c.sid=o.sid)
			AND NOT EXISTS (SELECT FROM oidc_outbox b WHERE b.sid=o.sid AND b.delivered_at IS NULL AND b.failed_at IS NULL)
			ORDER BY o.revoked_at LIMIT 1000 FOR UPDATE OF o SKIP LOCKED);
		DELETE FROM oidc_outbox WHERE id IN (
			SELECT id FROM oidc_outbox WHERE delivered_at<=statement_timestamp()-interval '24 hours'
			OR (failed_at<=statement_timestamp()-interval '30 days'
				AND (SELECT state FROM oidc_provider) NOT IN ('paused','draining'))
			ORDER BY coalesce(delivered_at,failed_at) LIMIT 1000 FOR UPDATE SKIP LOCKED)`)
	return err
}
