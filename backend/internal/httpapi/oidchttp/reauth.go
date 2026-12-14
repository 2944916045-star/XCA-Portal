package oidchttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strconv"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/emailcode"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/passkeyhttp"
	"github.com/jackc/pgx/v5"
)

const (
	passkeyOptions = base + "reauth/passkey/options"
	passkeyVerify  = base + "reauth/passkey/verify"
	otpRequest     = base + "reauth/otp/request"
	otpVerify      = base + "reauth/otp/verify"
)

type ceremony struct {
	flow, code string
	credential json.RawMessage
}

func (p *provider) reauthenticate(w http.ResponseWriter, r *http.Request, ip netip.Addr, i interaction, a ceremony) {
	result, err := p.ceremony(r, ip, i, a)
	var rate *ratelimit.Error
	switch {
	case errors.As(err, &rate):
		w.Header().Set("Retry-After", strconv.Itoa(rate.RetryAfterSeconds))
		reject(w, 429, "rate_limited")
	case errors.Is(err, errConflict), errors.Is(err, pgx.ErrNoRows), errors.Is(err, passkey.ErrPasskeyUnauthenticated):
		reject(w, 409, "invalid_request")
	case errors.Is(err, auth.ErrInvalidRequest), errors.Is(err, emailcode.ErrInvalidCode), errors.Is(err, passkey.ErrPasskeyRecentOTP), errors.Is(err, passkey.ErrPasskeyInvalidStepUp):
		reject(w, 400, "invalid_proof")
	case err != nil:
		reject(w, 503, "temporarily_unavailable")
	case result != nil:
		reply(w, 200, result)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (p *provider) ceremony(r *http.Request, ip netip.Addr, i interaction, a ceremony) (any, error) {
	ctx, token := r.Context(), p.cookie.Token(r)
	digest, ok := session.Digest(token)
	if !ok || i.expected == "" {
		return nil, errConflict
	}
	var email string
	err := p.db.QueryRow(ctx, `SELECT u.email `+session.PrincipalSourceSQL+`
		JOIN oidc_requests q ON q.session_id=s.id AND q.user_id=u.id
		JOIN oidc_clients c ON c.id=q.client_id `+session.ActivePrincipalWhereSQL+`
		AND q.digest=$2 AND q.browser_digest=$3 AND q.user_id::text=$4 AND q.reauth
		AND q.reauthenticated_at IS NULL AND q.expires_at>clock_timestamp() AND c.enabled AND c.secret_digest IS NOT NULL`, digest, i.digest, i.browser, i.expected).Scan(&email)
	if err != nil {
		return nil, err
	}
	// Both verifiers hold the account lock. Consume the challenge and record the proof in their transaction.
	// 两种验证均持有账户锁，挑战消费与请求证明写入共用验证事务。
	finish := func(tx pgx.Tx, userID, method string) error {
		if userID != i.expected {
			return errConflict
		}
		owner, err := session.LockPrincipalSession(ctx, tx, digest, userID)
		if err != nil {
			return err
		}
		if owner == nil {
			return errConflict
		}
		tag, err := tx.Exec(ctx, `UPDATE oidc_requests q SET reauthenticated_at=clock_timestamp(),reauth_method=$5
			FROM sessions s WHERE q.digest=$1 AND q.browser_digest=$2 AND q.user_id=$3 AND q.session_id=s.id
			AND s.session_digest=$4 AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp()
			AND q.reauth AND q.reauthenticated_at IS NULL AND q.expires_at>clock_timestamp()`, i.digest, i.browser, userID, digest, method)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errConflict
		}
		return nil
	}
	switch r.URL.Path {
	case passkeyOptions:
		if !p.passkeys.AuthenticationEnabled() {
			return nil, passkey.ErrPasskeyRecentOTP
		}
		return p.passkeys.ReauthenticationOptions(ctx, token, i.digest)
	case passkeyVerify:
		assertion, valid := passkeyhttp.DecodeBoundAssertion(a.credential)
		if !valid {
			return nil, auth.ErrInvalidRequest
		}
		return nil, p.passkeys.VerifyReauthentication(ctx, token, a.flow, i.digest, assertion, func(tx pgx.Tx, userID string) error { return finish(tx, userID, "passkey") })
	case otpRequest:
		challenge, err := p.email.RequestReauthentication(ctx, email, ip, i.digest)
		if err != nil {
			return nil, err
		}
		return map[string]any{"flow_id": challenge.FlowID, "retry_after_seconds": challenge.RetryAfterSeconds}, nil
	case otpVerify:
		return nil, p.email.VerifyReauthentication(ctx, a.flow, a.code, i.digest, func(_ context.Context, tx pgx.Tx, id auth.Identity) error { return finish(tx, id.UserID, "email_otp") })
	}
	return nil, auth.ErrInvalidRequest
}
