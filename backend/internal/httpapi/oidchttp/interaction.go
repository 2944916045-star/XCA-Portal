package oidchttp

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
)

type interaction struct {
	kind            string
	digest, browser []byte
	decision, allow bool
	expected        string
}

func view(s subject, c *client, status string, scopes []string) map[string]any {
	return map[string]any{"user_id": s.UserID, "user": s.User, "label": s.Label, "name": c.name, "description": c.description, "client_id": c.id, "status": status, "scopes": scopes}
}
func destination(uri string) map[string]string { return map[string]string{"redirect_uri": uri} }

func (p *provider) portal(w http.ResponseWriter, r *http.Request, ip netip.Addr) {
	origins := r.Header.Values("Origin")
	if (r.Method != "GET" || len(origins) > 0) && (len(origins) != 1 || origins[0] != p.cfg.PublicOrigin) {
		reject(w, 403, "invalid_request")
		return
	}
	if r.URL.RawQuery != "" || len(r.Header.Values("X-XCA-Expected-User")) > 1 {
		reject(w, 400, "invalid_request")
		return
	}
	if r.URL.Path == base+"applications" {
		p.applications(w, r)
		return
	}
	if r.Method != "POST" {
		reject(w, 405, "invalid_request")
		return
	}
	var raw string
	req := interaction{expected: r.Header.Get("X-XCA-Expected-User"), decision: r.URL.Path == base+"decision"}
	fields := map[string]any{"request": &raw}
	var a ceremony
	switch r.URL.Path {
	case base + "decision":
		fields["allow"] = &req.allow
		fallthrough
	case base + "interaction":
		fields["kind"] = &req.kind
	case passkeyVerify:
		fields["flow_id"], fields["credential"] = &a.flow, &a.credential
	case otpVerify:
		fields["flow_id"], fields["code"] = &a.flow, &a.code
	}
	if !transport.DecodeObject(w, r, p.cfg.MaxBodyBytes, fields) {
		return
	}
	cookies := r.CookiesNamed(p.flowCookie().Name)
	var ok bool
	if req.digest, ok = session.Digest(raw); !ok || len(cookies) != 1 {
		reject(w, 409, "invalid_request")
		return
	}
	if req.browser, ok = session.Digest(cookies[0].Value); !ok {
		reject(w, 409, "invalid_request")
		return
	}
	if !req.decision && r.URL.Path != base+"interaction" {
		p.reauthenticate(w, r, ip, req, a)
		return
	}
	result, err := p.interact(r.Context(), r.Header, req)
	if errors.Is(err, errConflict) || errors.Is(err, pgx.ErrNoRows) || errors.Is(err, oidc.ErrInvalidClient()) {
		reject(w, 409, "invalid_request")
		return
	}
	if err != nil {
		reject(w, 503, "temporarily_unavailable")
		return
	}
	reply(w, 200, result)
}

func (p *provider) interact(ctx context.Context, h http.Header, i interaction) (any, error) {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	table := "oidc_requests"
	if i.kind == "logout" {
		table = "oidc_logouts"
	} else if i.kind != "authorize" {
		return nil, errConflict
	}
	var clientID string
	err = tx.QueryRow(ctx, `SELECT client_id FROM `+table+` WHERE digest=$1 AND browser_digest=$2 AND expires_at>clock_timestamp()`, i.digest, i.browser).Scan(&clientID)
	if err != nil {
		return nil, err
	}
	c, err := lockClient(ctx, tx, clientID)
	if err != nil {
		return nil, err
	}
	s, err := p.current(ctx, tx, h)
	if err != nil {
		return nil, err
	}
	if (i.expected != "" && s.UserID != i.expected) || (i.decision && i.allow && i.expected != s.UserID) {
		return nil, errConflict
	}
	var result any
	if i.kind == "logout" {
		result, err = i.logout(ctx, tx, c, s)
	} else {
		result, err = i.authorize(ctx, tx, c, s)
	}
	if err != nil {
		return nil, err
	}
	if i.decision {
		tag, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE digest=$1 AND expires_at>clock_timestamp()`, i.digest)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() != 1 {
			return nil, errConflict
		}
	}
	return result, tx.Commit(ctx)
}

func (i interaction) authorize(ctx context.Context, tx pgx.Tx, c *client, s subject) (any, error) {
	var owner, bound string
	var reauth bool
	var created time.Time
	var a oidc.AuthRequest
	var scopes []string
	var maxAge *int32
	err := tx.QueryRow(ctx, `SELECT coalesce(user_id::text,''),coalesce(session_id::text,''),reauth,
		created_at,redirect_uri,state,nonce,challenge,scopes,max_age,reauthenticated_at,reauth_method,clock_timestamp()
		FROM oidc_requests WHERE digest=$1 AND browser_digest=$2 AND expires_at>clock_timestamp() FOR UPDATE`,
		i.digest, i.browser).Scan(&owner, &bound, &reauth, &created, &a.RedirectURI, &a.State, &a.Nonce,
		&a.CodeChallenge, &scopes, &maxAge, &s.reauthenticated, &s.method, &s.now)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(c.redirects, a.RedirectURI) || (owner != "" && (s.UserID != owner || bound != s.sessionID)) {
		return nil, errConflict
	}
	for _, scope := range scopes {
		if !c.IsScopeAllowed(scope) {
			return nil, errConflict
		}
	}
	if i.decision && !i.allow {
		return destination(callback(a.RedirectURI, a.State, "error", "access_denied")), nil
	}
	if s.UserID == "" || (reauth && s.reauthenticated == nil) {
		if i.decision {
			return nil, errConflict
		}
		status := "login"
		if s.UserID != "" {
			status = "reauth"
		}
		return view(s, c, status, scopes), nil
	}
	// A positive max_age can elapse during consent. Zero requires a fresh ceremony, not zero latency.
	// 确认期间可能超出认证时限。零表示必须重新认证，不是要求耗时为零。
	authTime := s.created
	if s.reauthenticated != nil {
		authTime = *s.reauthenticated
		if authTime.Before(created) || authTime.After(s.now) || s.now.Sub(authTime) >= 2*time.Minute {
			return nil, errConflict
		}
	}
	if maxAge != nil && *maxAge > 0 && s.now.Sub(authTime) >= time.Duration(*maxAge)*time.Second {
		if i.decision || bound == "" || reauth {
			return nil, errConflict
		}
		_, err = tx.Exec(ctx, `UPDATE oidc_requests SET reauth=true WHERE digest=$1`, i.digest)
		return view(s, c, "reauth", scopes), err
	}
	if bound == "" {
		// An unbound request must first be presented to the freshly authenticated subject.
		// 未绑定请求必须先向新认证的主体展示，不能直接提交。
		if i.decision || s.created.Before(created) {
			return nil, errConflict
		}
		_, err = tx.Exec(ctx, `UPDATE oidc_requests SET session_id=$2,user_id=$3 WHERE digest=$1`, i.digest, s.sessionID, s.UserID)
		if err != nil {
			return nil, err
		}
	}
	if !i.decision {
		return view(s, c, "consent", scopes), nil
	}
	a.Scopes = scopes
	uri, err := issue(ctx, tx, c, s, &a, true)
	return destination(uri), err
}
