package oidchttp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

const hintLifetime = 24 * time.Hour

// Never leave an error document at a hint-bearing URL. The local page without a handle cannot confirm logout.
// 携带退出提示的地址不展示错误正文，无句柄的本地页面不能确认退出。
type logoutNavigation struct {
	http.ResponseWriter
	rejected bool
}

func (w *logoutNavigation) WriteHeader(status int) {
	if status >= 400 {
		w.rejected = true
		w.Header().Del("Content-Length")
		w.Header().Set("Location", "/auth/logout#")
		status = http.StatusSeeOther
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *logoutNavigation) Write(body []byte) (int, error) {
	if w.rejected {
		return len(body), nil
	}
	return w.ResponseWriter.Write(body)
}

type logoutHint struct {
	jwt.Claims
	SID   string  `json:"sid"`
	Nonce *string `json:"nonce"`
	Party string  `json:"azp"`
	kid   string
}

func (p *provider) verifyHint(ctx context.Context, tx pgx.Tx, raw, expected string) (*logoutHint, error) {
	bad := oidc.ErrInvalidRequest()
	token, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(token.Headers) != 1 || token.Headers[0].ExtraHeaders["typ"] != "JWT" || token.Headers[0].KeyID == "" {
		return nil, bad
	}
	keys, err := oidcstore.PublicKeys(ctx, tx, p.cfg.OIDCIssuer)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	h := &logoutHint{kid: token.Headers[0].KeyID}
	key := keys.Key(h.kid)
	if len(key) != 1 || token.Claims(key[0].Key, h) != nil || len(h.Audience) != 1 || h.Subject == "" || h.SID == "" || h.IssuedAt == nil || h.Expiry == nil {
		return nil, bad
	}
	if h.Nonce != nil && (*h.Nonce == "" || !validNonce(*h.Nonce)) {
		return nil, bad
	}
	clientID := h.Audience[0]
	if (expected != "" && expected != clientID) || (h.Party != "" && h.Party != clientID) {
		return nil, bad
	}
	// Expiry alone is tolerable for a logout hint, never for authentication. Require a live matching sid below.
	// 仅退出提示可容忍过期，不能据此认证，下方仍须核实存续的同一会话。
	now, issued := time.Now(), h.IssuedAt.Time()
	if issued.After(now) || now.Sub(issued) >= hintLifetime || h.Expiry.Time().Sub(issued) != idLifetime || h.NotBefore != nil && h.NotBefore.Time().After(now) {
		return nil, bad
	}
	err = h.ValidateWithLeeway(jwt.Expected{Issuer: p.cfg.OIDCIssuer, AnyAudience: jwt.Audience{clientID}, Time: now}, 0)
	if err != nil && !errors.Is(err, jwt.ErrExpired) {
		return nil, bad
	}
	return h, nil
}

func (p *provider) EndSession(ctx context.Context, r *op.Request[oidc.EndSessionRequest]) (*op.Redirect, error) {
	a := r.Data
	if a.LogoutHint != "" || (a.ClientID == "" && a.IdTokenHint == "") {
		return nil, oidc.ErrInvalidRequest()
	}
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	defer tx.Rollback(ctx)
	var hint *logoutHint
	if a.IdTokenHint != "" {
		hint, err = p.verifyHint(ctx, tx, a.IdTokenHint, a.ClientID)
		if err != nil {
			return nil, err
		}
		a.ClientID = hint.Audience[0]
	}
	c, err := lockClient(ctx, tx, a.ClientID)
	if err != nil {
		return nil, err
	}
	if a.PostLogoutRedirectURI != "" && !slices.Contains(c.postLogout, a.PostLogoutRedirectURI) {
		return nil, oidc.ErrInvalidRequest()
	}
	s, err := p.current(ctx, tx, r.Header)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	// A cross-site POST may not carry the Lax cookie. The confirmation must carry the matching one.
	// 跨站 POST 可能不携带 Lax Cookie，确认时必须验证同一门户会话。
	var sid, bound string
	var kid *string
	var deadline *time.Time
	const live = `SELECT o.sid,s.id FROM oidc_sessions o JOIN sessions s ON s.id=o.session_id
		JOIN users u ON u.id=s.user_id JOIN oidc_grants g ON g.user_id=o.user_id AND g.client_id=o.client_id
		WHERE o.client_id=$1 AND o.revoked_at IS NULL AND g.revoked_at IS NULL AND s.revoked_at IS NULL
		AND u.status='active' AND s.expires_at>clock_timestamp() `
	if hint != nil {
		kid = &hint.kid
		until := hint.IssuedAt.Time().Add(hintLifetime)
		deadline = &until
		err = tx.QueryRow(ctx, live+`AND o.sid::text=$2 AND u.id::text=$3 AND date_trunc('second',o.created_at)<=$4
			AND EXISTS (SELECT FROM oidc_keys WHERE kid=$5 AND issuer=$6 AND revoked_at IS NULL
			AND (retired_at IS NULL OR retired_at>clock_timestamp()-interval '24 hours') FOR SHARE)`, c.id, hint.SID, hint.Subject, hint.IssuedAt.Time(), *kid, p.cfg.OIDCIssuer).Scan(&sid, &bound)
	} else if s.sessionID != "" {
		err = tx.QueryRow(ctx, live+`AND s.id=$2`, c.id, s.sessionID).Scan(&sid, &bound)
	} else {
		return nil, oidc.ErrInvalidRequest()
	}
	if err == nil && s.sessionID != "" && s.sessionID != bound {
		return nil, oidc.ErrInvalidRequest()
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, oidc.ErrInvalidRequest()
	}
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	redirect, digest, browser, err := p.beginFlow("logout")
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	_, err = tx.Exec(ctx, `INSERT INTO oidc_logouts(digest,browser_digest,client_id,session_id,sid,redirect_uri,state,hint_kid,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,least(clock_timestamp()+interval '5 minutes',$9::timestamptz))`, digest, browser, c.id, bound, sid, a.PostLogoutRedirectURI, a.State, kid, deadline)
	if err != nil || tx.Commit(ctx) != nil {
		return nil, oidc.ErrServerError()
	}
	return redirect, nil
}

func (i interaction) logout(ctx context.Context, tx pgx.Tx, c *client, s subject) (any, error) {
	if s.UserID == "" || (i.decision && i.expected != s.UserID) {
		return nil, errConflict
	}
	var uri, state string
	err := tx.QueryRow(ctx, `SELECT l.redirect_uri,l.state FROM oidc_logouts l JOIN oidc_sessions o ON o.sid=l.sid AND o.session_id=l.session_id AND o.client_id=l.client_id
 WHERE l.digest=$1 AND l.browser_digest=$2 AND l.session_id=$3 AND l.expires_at>clock_timestamp() AND o.revoked_at IS NULL
 AND (l.hint_kid IS NULL OR EXISTS (SELECT FROM oidc_keys k WHERE k.kid=l.hint_kid AND k.revoked_at IS NULL
 AND (k.retired_at IS NULL OR k.retired_at>clock_timestamp()-interval '24 hours') FOR SHARE)) FOR UPDATE OF l`, i.digest, i.browser, s.sessionID).Scan(&uri, &state)
	if err != nil {
		return nil, err
	}
	if uri != "" && !slices.Contains(c.postLogout, uri) {
		return nil, errConflict
	}
	if !i.decision {
		return view(s, c, "logout", []string{}), nil
	}
	if !i.allow {
		return destination("/"), nil
	}
	if err = audit.AttributeWeb(ctx, tx, s.UserID, "OIDC sign out"); err != nil {
		return nil, err
	}
	tag, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at=clock_timestamp() WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp()`, s.sessionID, s.UserID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, errConflict
	}
	if uri == "" {
		return destination("/"), nil
	}
	return destination(callback(uri, state, "", "")), nil
}
