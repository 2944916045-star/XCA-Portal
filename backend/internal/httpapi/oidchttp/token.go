package oidchttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

var verifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

const activeCode = ` FROM oidc_codes k JOIN oidc_sessions o USING(sid) JOIN sessions s ON s.id=o.session_id AND s.user_id=o.user_id
 JOIN users u ON u.id=s.user_id JOIN oidc_grants g ON (g.user_id,g.client_id)=(o.user_id,o.client_id) JOIN oidc_clients c ON c.id=o.client_id `
const activeWhere = ` o.revoked_at IS NULL AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp() AND u.status='active'
 AND g.revoked_at IS NULL AND c.enabled AND c.secret_digest IS NOT NULL AND g.scopes @> k.scopes AND c.scopes @> k.scopes `

func authenticated(ctx context.Context, tx pgx.Tx, prior op.Client) (*client, error) {
	current, err := lockClient(ctx, tx, prior.GetID())
	if err != nil && !errors.Is(err, oidc.ErrInvalidClient()) {
		return nil, err
	}
	if err != nil || current.version != prior.(*client).version {
		return nil, op.NewStatusError(oidc.ErrInvalidClient(), http.StatusUnauthorized)
	}
	return current, nil
}
func grantFailure(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return oidc.ErrInvalidGrant()
	}
	return oidc.ErrServerError()
}

func (p *provider) CodeExchange(ctx context.Context, r *op.ClientRequest[oidc.AccessTokenRequest]) (*op.Response, error) {
	digest, ok := session.Digest(r.Data.Code)
	if !ok || !verifier.MatchString(r.Data.CodeVerifier) {
		return nil, oidc.ErrInvalidGrant()
	}
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	defer tx.Rollback(ctx)
	c, err := authenticated(ctx, tx, r.Client)
	if err != nil {
		return nil, err
	}
	// Lock in the same order as account disablement, then re-read all revocation predicates.
	// 沿用停用账户的锁顺序，获得锁后重新读取全部撤销条件。
	var portalDigest []byte
	err = tx.QueryRow(ctx, `SELECT s.session_digest `+activeCode+` WHERE k.digest=$1 AND c.id=$2`, digest, c.id).Scan(&portalDigest)
	if err != nil {
		return nil, grantFailure(err)
	}
	owner, err := session.LockPrincipal(ctx, tx, portalDigest)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	if owner == nil {
		return nil, oidc.ErrInvalidGrant()
	}
	var sid, challenge, nonce, amr string
	var scopes []string
	var used bool
	var authTime time.Time
	err = tx.QueryRow(ctx, `SELECT o.sid,k.challenge,k.nonce,k.scopes,k.used_at IS NOT NULL,
		coalesce(k.reauthenticated_at,s.created_at),coalesce(k.reauth_method,s.authentication_method,'') `+activeCode+` WHERE k.digest=$1 AND c.id=$2 AND k.redirect_uri=$3 AND s.session_digest=$4 AND (k.expires_at>clock_timestamp() OR k.used_at IS NOT NULL) AND `+activeWhere+` FOR UPDATE OF k`, digest, c.id, r.Data.RedirectURI, portalDigest).Scan(&sid, &challenge, &nonce, &scopes, &used, &authTime, &amr)
	if err != nil {
		return nil, grantFailure(err)
	}
	if err = op.AuthorizeCodeChallenge(r.Data.CodeVerifier, &oidc.CodeChallenge{Challenge: challenge, Method: oidc.CodeChallengeMethodS256}); err != nil {
		return nil, err
	}
	if used {
		slog.Warn("oidc code reuse")
		_, err = tx.Exec(ctx, `UPDATE oidc_tokens SET revoked_at=clock_timestamp() WHERE code_digest=$1 AND revoked_at IS NULL`, digest)
		if err != nil || tx.Commit(ctx) != nil {
			return nil, oidc.ErrServerError()
		}
		return nil, oidc.ErrInvalidGrant()
	}
	raw, token, err := session.NewToken()
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	now := time.Now().UTC()
	claims := map[string]any{"iss": p.cfg.OIDCIssuer, "sub": owner.UserID, "aud": c.id, "iat": now.Unix(), "exp": now.Add(c.IDTokenLifetime()).Unix(), "auth_time": authTime.Unix(), "sid": sid}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	switch amr {
	case "email_otp":
		claims["amr"] = []string{"otp"}
	case "passkey":
		claims["amr"] = []string{"passkey"}
	}
	id, err := oidcstore.Sign(ctx, tx, p.cfg.OIDCIssuer, p.cfg.OIDCKey, "JWT", claims)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	var seconds int
	err = tx.QueryRow(ctx, `WITH consumed AS (UPDATE oidc_codes SET used_at=clock_timestamp() WHERE digest=$1 AND used_at IS NULL AND expires_at>clock_timestamp() RETURNING digest)
 INSERT INTO oidc_tokens(digest,code_digest) SELECT $2,digest FROM consumed RETURNING round(extract(epoch FROM expires_at-clock_timestamp()))::int`, digest, token[:]).Scan(&seconds)
	if err != nil {
		return nil, grantFailure(err)
	}
	if principal, err := session.RecheckPrincipal(ctx, tx, portalDigest); err != nil {
		return nil, oidc.ErrServerError()
	} else if principal == nil {
		return nil, oidc.ErrInvalidGrant()
	}
	if tx.Commit(ctx) != nil {
		return nil, oidc.ErrServerError()
	}
	return op.NewResponse(map[string]any{"access_token": raw, "token_type": "Bearer", "expires_in": seconds, "id_token": id, "scope": strings.Join(scopes, " ")}), nil
}

func (p *provider) UserInfo(ctx context.Context, r *op.Request[oidc.UserInfoRequest]) (*op.Response, error) {
	invalid := op.NewStatusError(&oidc.Error{ErrorType: "invalid_token"}, http.StatusUnauthorized)
	digest, ok := session.Digest(r.Data.AccessToken)
	if !ok {
		return nil, invalid
	}
	var id, name, user, email string
	var scopes []string
	err := p.db.QueryRow(ctx, `SELECT u.id,u.display_name,u.login_name,CASE WHEN 'email'=ANY(k.scopes) THEN u.email ELSE '' END,k.scopes `+activeCode+` JOIN oidc_tokens t ON t.code_digest=k.digest WHERE t.digest=$1 AND t.revoked_at IS NULL AND t.expires_at>clock_timestamp() AND `+activeWhere, digest).Scan(&id, &name, &user, &email, &scopes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, invalid
	}
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	info := map[string]string{"sub": id}
	if slices.Contains(scopes, "profile") {
		info["name"] = name
		info["preferred_username"] = user
	}
	if slices.Contains(scopes, "email") {
		info["email"] = email
	}
	return op.NewResponse(info), nil
}

func (p *provider) Revocation(ctx context.Context, r *op.ClientRequest[oidc.RevocationRequest]) (*op.Response, error) {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	defer tx.Rollback(ctx)
	c, err := authenticated(ctx, tx, r.Client)
	if err != nil {
		return nil, err
	}
	if digest, ok := session.Digest(r.Data.Token); ok {
		_, err = tx.Exec(ctx, `UPDATE oidc_tokens t SET revoked_at=clock_timestamp() FROM oidc_codes k JOIN oidc_sessions o USING(sid) WHERE t.digest=$1 AND t.code_digest=k.digest AND o.client_id=$2 AND t.revoked_at IS NULL`, digest, c.id)
		if err != nil {
			return nil, oidc.ErrServerError()
		}
	}
	if tx.Commit(ctx) != nil {
		return nil, oidc.ErrServerError()
	}
	return op.NewResponse(struct{}{}), nil
}
