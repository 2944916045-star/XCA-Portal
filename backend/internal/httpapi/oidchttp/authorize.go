package oidchttp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"
)

var (
	stateValue  = regexp.MustCompile(`^[\x20-\x7e]{0,512}$`)
	age         = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})$`)
	errConflict = errors.New("interaction invalid")
)

type subject struct {
	UserID          string `json:"user_id"`
	User            string `json:"user"`
	Label           string `json:"label"`
	sessionID       string
	digest          []byte
	created, now    time.Time
	reauthenticated *time.Time
	method          *string
}

func (p *provider) current(ctx context.Context, tx pgx.Tx, h http.Header) (subject, error) {
	var s subject
	digest, valid := session.Digest(p.cookie.Token(&http.Request{Header: h}))
	if !valid {
		return s, nil
	}
	principal, err := session.LockPrincipal(ctx, tx, digest)
	if err != nil || principal == nil {
		return s, err
	}
	s.digest = digest
	s.UserID = principal.UserID
	err = tx.QueryRow(ctx, `SELECT s.id,u.login_name,u.display_name,s.created_at,clock_timestamp()`+session.PrincipalSourceSQL+session.ActivePrincipalWhereSQL, digest).Scan(&s.sessionID, &s.User, &s.Label, &s.created, &s.now)
	return s, err
}
func (s subject) recheck(ctx context.Context, tx pgx.Tx) error {
	owner, err := session.RecheckPrincipal(ctx, tx, s.digest)
	if err != nil {
		return err
	}
	if owner == nil || owner.UserID != s.UserID {
		return errConflict
	}
	return nil
}

func validNonce(value string) bool {
	return len(value) <= 512 && utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func validateRequest(c *client, a *oidc.AuthRequest, f url.Values) error {
	if f.Get("response_type") != "code" {
		return &oidc.Error{ErrorType: "unsupported_response_type"}
	}
	if f.Has("request") {
		return oidc.ErrRequestNotSupported()
	}
	if !validNonce(a.Nonce) || a.CodeChallengeMethod != oidc.CodeChallengeMethodS256 {
		return oidc.ErrInvalidRequest()
	}
	if _, ok := session.Digest(a.CodeChallenge); !ok {
		return oidc.ErrInvalidRequest()
	}
	if f.Has("request_uri") || f.Has("claims") || f.Has("id_token_hint") || f.Has("registration") || f.Has("resource") || f.Has("authorization_details") {
		return oidc.ErrInvalidRequest()
	}
	if f.Has("max_age") && (!age.MatchString(f.Get("max_age")) || a.MaxAge == nil) {
		return oidc.ErrInvalidRequest()
	}
	if f.Has("prompt") {
		switch f.Get("prompt") {
		case "none", "consent", "login", "login consent", "consent login":
		default:
			return oidc.ErrInvalidRequest()
		}
	}
	scopes := strings.Split(f.Get("scope"), " ")
	if !slices.Contains(scopes, "openid") || !slices.Equal(scopes, a.Scopes) {
		return oidc.ErrInvalidScope()
	}
	for i, scope := range scopes {
		if !c.IsScopeAllowed(scope) || slices.Contains(scopes[:i], scope) {
			return oidc.ErrInvalidScope()
		}
	}
	return nil
}

func (p *provider) Authorize(ctx context.Context, r *op.ClientRequest[oidc.AuthRequest]) (*op.Redirect, error) {
	a := r.Data
	if err := validateRequest(r.Client.(*client), a, r.Form); err != nil {
		return nil, err
	}
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	defer tx.Rollback(ctx)
	c, err := lockClient(ctx, tx, a.ClientID)
	if err != nil {
		return nil, err
	}
	s, err := p.current(ctx, tx, r.Header)
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	none := slices.Contains(a.Prompt, "none")
	force := slices.Contains(a.Prompt, "consent")
	reauth := s.UserID != "" && (slices.Contains(a.Prompt, "login") || (a.MaxAge != nil && (*a.MaxAge == 0 || s.now.Sub(s.created) >= time.Duration(*a.MaxAge)*time.Second)))
	if s.UserID == "" || reauth {
		if none {
			return nil, oidc.ErrLoginRequired()
		}
	} else if !force {
		var covered, previous bool
		err = tx.QueryRow(ctx, `SELECT coalesce(bool_or(revoked_at IS NULL AND scopes @> $3::text[]),false),count(*)>0 FROM oidc_grants WHERE user_id=$1 AND client_id=$2`, s.UserID, c.id, []string(a.Scopes)).Scan(&covered, &previous)
		if err != nil {
			return nil, oidc.ErrServerError()
		}
		if covered || (!previous && c.preauthorized) {
			target, err := issue(ctx, tx, c, s, a, !covered)
			if err != nil || tx.Commit(ctx) != nil {
				return nil, oidc.ErrServerError()
			}
			return op.NewRedirect(target), nil
		}
		if none {
			return nil, &oidc.Error{ErrorType: "consent_required"}
		}
	}
	redirect, digest, browser, err := p.beginFlow("consent")
	if err != nil {
		return nil, oidc.ErrServerError()
	}
	_, err = tx.Exec(ctx, `INSERT INTO oidc_requests(digest,browser_digest,client_id,redirect_uri,state,nonce,
		challenge,scopes,user_id,session_id,reauth,max_age)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,'')::uuid,NULLIF($10,'')::uuid,$11,$12)`,
		digest, browser, c.id, a.RedirectURI, a.State, a.Nonce, a.CodeChallenge, []string(a.Scopes),
		s.UserID, s.sessionID, reauth, a.MaxAge)
	if err != nil || tx.Commit(ctx) != nil {
		return nil, oidc.ErrServerError()
	}
	return redirect, nil
}

func (p *provider) flowCookie() *http.Cookie {
	secure := strings.HasPrefix(p.cfg.OIDCIssuer, "https:")
	name := "xca_oidc_dev"
	if secure {
		name = "__Host-xca_oidc"
	}
	return &http.Cookie{Name: name, Secure: secure, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 300}
}
func (p *provider) beginFlow(page string) (*op.Redirect, []byte, []byte, error) {
	handle, digest, err := session.NewToken()
	if err != nil {
		return nil, nil, nil, err
	}
	raw, browser, err := session.NewToken()
	if err != nil {
		return nil, nil, nil, err
	}
	cookie := p.flowCookie()
	cookie.Value = raw
	red := op.NewRedirect(p.cfg.OIDCIssuer + "/auth/" + page + "#" + handle)
	red.Header.Add("Set-Cookie", cookie.String())
	return red, digest[:], browser[:], nil
}

func callback(uri, state, param, value string) string {
	query := url.Values{}
	if state != "" {
		query.Set("state", state)
	}
	if param != "" {
		query.Set(param, value)
	}
	if len(query) == 0 {
		return uri
	}
	return uri + "?" + query.Encode()
}

func issue(ctx context.Context, tx pgx.Tx, c *client, s subject, a *oidc.AuthRequest, grant bool) (string, error) {
	if err := audit.AttributeWeb(ctx, tx, s.UserID, "OIDC authorization"); err != nil {
		return "", err
	}
	if grant {
		_, err := tx.Exec(ctx, `INSERT INTO oidc_grants(user_id,client_id,scopes) VALUES($1,$2,$3) ON CONFLICT(user_id,client_id) DO UPDATE SET
   scopes=CASE WHEN oidc_grants.revoked_at IS NOT NULL THEN excluded.scopes ELSE ARRAY(SELECT DISTINCT scope FROM unnest(oidc_grants.scopes || excluded.scopes) scope ORDER BY scope) END,
   granted_at=clock_timestamp(),revoked_at=NULL`, s.UserID, c.id, []string(a.Scopes))
		if err != nil {
			return "", err
		}
	}
	var sid string
	err := tx.QueryRow(ctx, `WITH new_session AS (
 INSERT INTO oidc_sessions(session_id,user_id,client_id) VALUES($1,$2,$3)
 ON CONFLICT(session_id,client_id) WHERE revoked_at IS NULL DO NOTHING RETURNING sid)
 SELECT sid FROM new_session UNION ALL SELECT sid FROM oidc_sessions WHERE session_id=$1 AND client_id=$3 AND revoked_at IS NULL`, s.sessionID, s.UserID, c.id).Scan(&sid)
	if err != nil {
		return "", err
	}
	code, digest, err := session.NewToken()
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO oidc_codes(digest,sid,redirect_uri,challenge,nonce,scopes,reauthenticated_at,reauth_method)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, digest[:], sid, a.RedirectURI, a.CodeChallenge, a.Nonce, []string(a.Scopes), s.reauthenticated, s.method)
	if err != nil {
		return "", err
	}
	return callback(a.RedirectURI, a.State, "code", code), s.recheck(ctx, tx)
}
