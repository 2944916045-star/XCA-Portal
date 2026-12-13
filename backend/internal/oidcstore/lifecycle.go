package oidcstore

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ProviderStatus struct {
	State   string     `json:"state"`
	Pending int64      `json:"pending"`
	Failed  int64      `json:"failed"`
	Oldest  *time.Time `json:"oldest_pending_at"`
}

func Status(ctx context.Context, tx pgx.Tx) (ProviderStatus, error) {
	var s ProviderStatus
	err := tx.QueryRow(ctx, `SELECT state,(SELECT count(*) FROM oidc_outbox WHERE delivered_at IS NULL AND failed_at IS NULL),
 (SELECT count(*) FROM oidc_outbox WHERE failed_at IS NOT NULL),
 (SELECT min(created_at) FROM oidc_outbox WHERE delivered_at IS NULL AND failed_at IS NULL) FROM oidc_provider`).Scan(&s.State, &s.Pending, &s.Failed, &s.Oldest)
	return s, err
}

// Never silently remove the only signer while clients, sessions or undelivered notifications depend on it.
// 仍有客户端、会话或待投递通知依赖签名时，不得静默移除配置。
func CheckConfiguration(ctx context.Context, pool *pgxpool.Pool, issuer string) error {
	var safe bool
	err := pool.QueryRow(ctx, `SELECT CASE WHEN $1::text='' THEN
  state NOT IN ('paused','draining') AND NOT EXISTS (SELECT FROM oidc_outbox WHERE delivered_at IS NULL AND failed_at IS NULL)
  AND NOT EXISTS (SELECT FROM oidc_clients WHERE enabled) AND NOT EXISTS (SELECT FROM oidc_grants WHERE revoked_at IS NULL)
  AND NOT EXISTS (SELECT FROM oidc_sessions WHERE revoked_at IS NULL)
  ELSE NOT EXISTS (SELECT FROM oidc_keys WHERE issuer<>$1) END FROM oidc_provider`, issuer).Scan(&safe)
	if err != nil || !safe {
		return errors.New("OIDC configuration conflicts with provider state; restore issuer and key, check queue and complete decommission before removing configuration")
	}
	return nil
}

func Transition(ctx context.Context, tx pgx.Tx, action, issuer string, key []byte) (ProviderStatus, error) {
	var next string
	switch action {
	case "pause":
		next = "paused"
	case "resume":
		next = "active"
	case "decommission":
		next = "draining"
	case "finalize", "finalize-with-failures":
		next = "retired"
	default:
		return ProviderStatus{}, errors.New("invalid provider operation")
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('xca.accept_failures',$1,true)`, strconv.FormatBool(action == "finalize-with-failures")); err != nil {
		return ProviderStatus{}, err
	}
	if err := changeOne(ctx, tx, `UPDATE oidc_provider SET state=$1`, next); err != nil {
		return ProviderStatus{}, err
	}
	if next == "active" {
		aead, err := wrappingCipher(key)
		if err != nil {
			return ProviderStatus{}, err
		}
		var kid string
		var sealed []byte
		if err = tx.QueryRow(ctx, activeKey+` FOR SHARE`, issuer).Scan(&kid, &sealed); err != nil {
			return ProviderStatus{}, err
		}
		if _, err = openKey(aead, issuer, kid, sealed); err != nil {
			return ProviderStatus{}, err
		}
	}
	return Status(ctx, tx)
}
