package oidchttp

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type client struct {
	id, name, description         string
	redirects, postLogout, scopes []string
	preauthorized                 bool
	version                       int
	secret                        []byte
}

func (c *client) GetID() string                       { return c.id }
func (c *client) RedirectURIs() []string              { return c.redirects }
func (c *client) PostLogoutRedirectURIs() []string    { return c.postLogout }
func (c *client) ApplicationType() op.ApplicationType { return op.ApplicationTypeWeb }
func (c *client) AuthMethod() oidc.AuthMethod         { return oidc.AuthMethodBasic }
func (c *client) ResponseTypes() []oidc.ResponseType {
	return []oidc.ResponseType{oidc.ResponseTypeCode}
}
func (c *client) GrantTypes() []oidc.GrantType        { return []oidc.GrantType{oidc.GrantTypeCode} }
func (c *client) LoginURL(id string) string           { return "/auth/consent#" + id }
func (c *client) AccessTokenType() op.AccessTokenType { return op.AccessTokenTypeBearer }

const idLifetime = 5 * time.Minute

func (c *client) IDTokenLifetime() time.Duration { return idLifetime }
func (c *client) DevMode() bool                  { return false }
func (c *client) RestrictAdditionalIdTokenScopes() func([]string) []string {
	return func([]string) []string { return nil }
}
func (c *client) RestrictAdditionalAccessTokenScopes() func([]string) []string {
	return func([]string) []string { return nil }
}
func (c *client) IsScopeAllowed(s string) bool         { return slices.Contains(c.scopes, s) }
func (c *client) IDTokenUserinfoClaimsAssertion() bool { return false }
func (c *client) ClockSkew() time.Duration             { return 0 }

const clientQuery = `SELECT id,name,description,redirect_uris,post_logout_uris,scopes,preauthorized,secret_version,secret_digest FROM oidc_clients WHERE id=$1 AND enabled AND secret_digest IS NOT NULL`

func scanClient(row pgx.Row) (*client, error) {
	var c client
	err := row.Scan(&c.id, &c.name, &c.description, &c.redirects, &c.postLogout, &c.scopes, &c.preauthorized, &c.version, &c.secret)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, oidc.ErrInvalidClient()
	}
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	return &c, nil
}
func lockClient(ctx context.Context, tx pgx.Tx, id string) (*client, error) {
	var active bool
	if err := tx.QueryRow(ctx, `SELECT state='active' FROM oidc_provider FOR SHARE`).Scan(&active); err != nil {
		return nil, oidc.ErrServerError()
	}
	if !active {
		return nil, op.NewStatusError(&oidc.Error{ErrorType: "temporarily_unavailable"}, http.StatusServiceUnavailable)
	}
	return scanClient(tx.QueryRow(ctx, clientQuery+` FOR SHARE`, id))
}
func (p *provider) VerifyAuthRequest(ctx context.Context, r *op.Request[oidc.AuthRequest]) (*op.ClientRequest[oidc.AuthRequest], error) {
	c, err := scanClient(p.db.QueryRow(ctx, clientQuery, r.Data.ClientID))
	if err != nil {
		return nil, err
	}
	if !slices.Contains(c.redirects, r.Data.RedirectURI) {
		return nil, oidc.ErrInvalidRequestRedirectURI().WithDescription("Invalid redirect_uri")
	}
	if r.Data.ResponseMode != "" && r.Data.ResponseMode != oidc.ResponseModeQuery {
		return nil, oidc.ErrInvalidRequest()
	}
	return &op.ClientRequest[oidc.AuthRequest]{Request: r, Client: c}, nil
}
func (p *provider) VerifyClient(ctx context.Context, r *op.Request[op.ClientCredentials]) (op.Client, error) {
	c, err := scanClient(p.db.QueryRow(ctx, clientQuery, r.Data.ClientID))
	if errors.Is(err, oidc.ErrServerError()) {
		return nil, err
	}
	digest, valid := session.Digest(r.Data.ClientSecret)
	if err != nil || !valid || subtle.ConstantTimeCompare(c.secret, digest) != 1 || (r.Form.Has("client_id") && r.Form.Get("client_id") != c.id) {
		return nil, op.NewStatusError(oidc.ErrInvalidClient(), http.StatusUnauthorized)
	}
	return c, nil
}
