package oidcstore

import (
	"context"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

func changeOne(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	result, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return nil
}

// Client is the operator view and never includes a credential or its digest.
// 运维查询只返回客户端配置与状态，不含凭据或其摘要。
type Client struct {
	Registration
	Type          string    `json:"client_type"`
	AuthMethod    string    `json:"token_endpoint_auth_method"`
	Enabled       bool      `json:"enabled"`
	HasSecret     bool      `json:"has_secret"`
	SecretVersion int       `json:"secret_version"`
	RotatedAt     time.Time `json:"rotated_at"`
	CreatedAt     time.Time `json:"created_at"`
}

func Show(ctx context.Context, tx pgx.Tx, id string) (Client, error) {
	c := Client{Type: "confidential", AuthMethod: "client_secret_basic"}
	err := tx.QueryRow(ctx, `SELECT id, name, description, redirect_uris, post_logout_uris,
		backchannel_uri, scopes, preauthorized, enabled, secret_digest IS NOT NULL,
		secret_version, rotated_at, created_at FROM oidc_clients WHERE id=$1`, id).
		Scan(&c.ID, &c.Name, &c.Description, &c.RedirectURIs, &c.PostLogoutURIs,
			&c.BackchannelURI, &c.Scopes, &c.Preauthorized, &c.Enabled, &c.HasSecret,
			&c.SecretVersion, &c.RotatedAt, &c.CreatedAt)
	return c, err
}

// Create returns a one-time secret for release only after the caller commits.
// 仅在调用方提交事务后才可交付创建时生成的一次性凭据。
func Create(ctx context.Context, tx pgx.Tx, client Registration, production bool) (string, error) {
	if !client.Valid(production) {
		return "", errors.New("invalid OIDC registration")
	}
	secret, digest, err := session.NewToken()
	if err != nil {
		return "", err
	}
	err = changeOne(ctx, tx, `INSERT INTO oidc_clients (id, name, description, redirect_uris,
		post_logout_uris, backchannel_uri, scopes, preauthorized, secret_digest)
		VALUES ($1,$2,$3,$4,COALESCE($5::text[],'{}'),$6,$7,$8,$9)`,
		client.ID, client.Name, client.Description, client.RedirectURIs, client.PostLogoutURIs,
		client.BackchannelURI, client.Scopes, client.Preauthorized, digest[:])
	if err != nil {
		return "", err
	}
	return secret, nil
}

// RotateSecret replaces the sole accepted digest without enabling disabled clients.
// 轮换只替换唯一有效的凭据摘要，不重新启用已停用的客户端。
func RotateSecret(ctx context.Context, tx pgx.Tx, id string) (string, error) {
	secret, digest, err := session.NewToken()
	if err != nil {
		return "", err
	}
	err = changeOne(ctx, tx, `UPDATE oidc_clients SET secret_digest=$2, secret_version=secret_version+1,
		rotated_at=clock_timestamp() WHERE id=$1 AND enabled`, id, digest[:])
	if err != nil {
		return "", err
	}
	return secret, nil
}

func RevokeSecret(ctx context.Context, tx pgx.Tx, id string) error {
	return changeOne(ctx, tx, `UPDATE oidc_clients SET secret_digest=NULL
		WHERE id=$1 AND enabled AND secret_digest IS NOT NULL`, id)
}

func Disable(ctx context.Context, tx pgx.Tx, id string) error {
	return changeOne(ctx, tx, `UPDATE oidc_clients SET enabled=false
		WHERE id=$1 AND enabled`, id)
}
