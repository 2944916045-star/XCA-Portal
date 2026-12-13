//go:build integration

package emailcode

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/netip"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/jackc/pgx/v5"
)

func TestMailpitReauthenticationCannotCreateSession(t *testing.T) {
	env := setupIntegration(t)
	ctx, email, ip := t.Context(), testEmail(t), netip.MustParseAddr("192.0.2.9")
	if _, err := env.pool.Exec(ctx, `INSERT INTO users(email,login_name,display_name) VALUES ($1,'reauth','Test')`, email); err != nil {
		t.Fatal(err)
	}
	target, other := sha256.Sum256([]byte("request")), sha256.Sum256([]byte("second request"))
	c, err := env.svc.RequestReauthentication(ctx, email, ip, target[:])
	if err != nil {
		t.Fatal(err)
	}
	var limited *ratelimit.Error
	if _, err = env.svc.Request(ctx, email, "", ip); !errors.As(err, &limited) || limited.RetryAfterSeconds < 1 {
		t.Fatal("reauthentication did not share the mail cooldown")
	}
	_, code := mailpitMessage(t, email, "")
	waitDelivered(t, env.pool, c.FlowID)
	if !errors.Is(env.svc.WithVerifiedChallenge(ctx, c.FlowID, code, acceptVerification), ErrInvalidCode) {
		t.Fatal("ordinary login accepted a reauthentication OTP")
	}
	verify := func(target []byte, finish func(context.Context, pgx.Tx, auth.Identity) error) error {
		return env.svc.VerifyReauthentication(ctx, c.FlowID, code, target, finish)
	}
	if !errors.Is(verify(other[:], acceptVerification), ErrInvalidCode) {
		t.Fatal("proof crossed request boundary")
	}
	rollback := errors.New("authorization was cancelled")
	if !errors.Is(verify(target[:], func(context.Context, pgx.Tx, auth.Identity) error { return rollback }), rollback) {
		t.Fatal("proof was not coordinated with the operation")
	}
	if err = verify(target[:], acceptVerification); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(verify(target[:], acceptVerification), ErrInvalidCode) {
		t.Fatal("OTP replayed")
	}
}
