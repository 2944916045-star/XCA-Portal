package account

import (
	"context"
	"net/mail"
	"strings"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

// NormalizeEmail validates the same account identifier for invitations, sign-in and profile changes.
// NormalizeEmail 为邀请、登录和资料变更统一校验账户邮箱。
func NormalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) < 3 || len(value) > 254 {
		return "", auth.ErrInvalidRequest
	}
	for _, c := range value {
		if c < 33 || c > 126 {
			return "", auth.ErrInvalidRequest
		}
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || address.Name != "" || strings.Count(value, "@") != 1 {
		return "", auth.ErrInvalidRequest
	}
	return value, nil
}

// NormalizeLogin applies the same login rules to invitations and self-service profile changes.
// NormalizeLogin 为邀请和本人资料变更统一校验登录名。
func NormalizeLogin(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) == 0 || len(value) > 128 {
		return "", auth.ErrInvalidRequest
	}
	for i, c := range value {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || (i > 0 && (c == '-' || c == '_')) {
			continue
		}
		return "", auth.ErrInvalidRequest
	}
	switch value {
	case "guest", "anonymous", "admin", "administrator", "root", "system", "support", "null":
		return "", auth.ErrInvalidRequest
	}
	return value, nil
}

// LockIdentities serializes email and login changes with invitation creation and activation in a stable order.
// LockIdentities 按邮箱、登录名、请求编号的顺序加锁，串行处理邮箱和登录名变更、邀请创建与激活。
func LockIdentities(ctx context.Context, tx pgx.Tx, emails, logins, requests []string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(k, 0)) FROM (
        SELECT 'xca-invitation-email:' || unnest($1::text[]) AS k
        UNION ALL SELECT 'xca-invitation-login:' || unnest($2::text[])
        UNION ALL SELECT 'xca-invitation-request:' || unnest($3::text[])
    ) keys ORDER BY k COLLATE "C"`, emails, logins, requests)
	return err
}
