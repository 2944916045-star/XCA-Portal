//go:build integration

package passkey

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testpasskey"
	"github.com/go-webauthn/webauthn/protocol"
)

func requireStepUpLimit(t *testing.T, err error, maxSeconds int) {
	t.Helper()
	var limit *ratelimit.Error
	if !errors.As(err, &limit) || limit.RetryAfterSeconds < 1 || limit.RetryAfterSeconds > maxSeconds {
		t.Fatalf("expected bounded Retry-After, got %v (%+v)", err, limit)
	}
}

func TestStepUpFlowLimitSurvivesRejectedAssertion(t *testing.T) {
	f := setupPasskeyLogin(t)
	_, token := f.account(t)
	cred := f.registerLogin(t, token, testpasskey.Options{})
	options, err := f.keys.StepUpOptions(f.ctx, token, StepUpRegister)
	passkeyError(t, err, nil)
	noUV := cred.assertion(t, options, testpasskey.AssertionOptions{OmitFlags: protocol.FlagUserVerified})
	for range stepUpVerifyFlow {
		passkeyError(t, f.keys.VerifyStepUp(f.ctx, token, StepUpRegister, options.FlowID, noUV), ErrPasskeyInvalidStepUp)
	}
	valid := cred.assertion(t, options, testpasskey.AssertionOptions{SignCount: 1})
	requireStepUpLimit(t, f.keys.VerifyStepUp(f.ctx, token, StepUpRegister, options.FlowID, valid), int(passkeyChallengeTTL.Seconds()))

	fresh, err := f.keys.StepUpOptions(f.ctx, token, StepUpRegister)
	passkeyError(t, err, nil)
	valid = cred.assertion(t, fresh, testpasskey.AssertionOptions{SignCount: 1})
	passkeyError(t, f.keys.VerifyStepUp(f.ctx, token, StepUpRegister, fresh.FlowID, valid), nil)
}

func TestStepUpSessionAndAccountLimitsAreIndependent(t *testing.T) {
	f := setupPasskeys(t)
	now := time.Now().UTC().Truncate(stepUpWindow).Add(stepUpWindow / 2)
	charge := func(actor passkeyActor, flowID string) error {
		tx, err := f.pool.Begin(f.ctx)
		passkeyError(t, err, nil)
		defer tx.Rollback(context.Background())
		if err := f.keys.admitStepUp(f.ctx, tx, actor, now, flowID, time.Time{}); err != nil {
			return err
		}
		return tx.Commit(f.ctx)
	}
	one := passkeyActor{sessionID: "one", userID: "first"}
	for range stepUpOptionsSession {
		passkeyError(t, charge(one, ""), nil)
	}
	requireStepUpLimit(t, charge(one, ""), int(stepUpWindow.Seconds()))
	for i := range stepUpOptionsUser - stepUpOptionsSession {
		passkeyError(t, charge(passkeyActor{sessionID: fmt.Sprint(i), userID: one.userID}, ""), nil)
	}
	requireStepUpLimit(t, charge(passkeyActor{sessionID: "new", userID: one.userID}, ""), int(stepUpWindow.Seconds()))
	passkeyError(t, charge(passkeyActor{sessionID: "different", userID: "different"}, ""), nil)

	for range stepUpVerifySession {
		passkeyError(t, charge(one, "no-bound-flow"), nil)
	}
	requireStepUpLimit(t, charge(one, "no-bound-flow"), int(stepUpWindow.Seconds()))
	for i := range stepUpVerifyUser - stepUpVerifySession {
		passkeyError(t, charge(passkeyActor{sessionID: fmt.Sprint(i), userID: one.userID}, "no-bound-flow"), nil)
	}
	requireStepUpLimit(t, charge(passkeyActor{sessionID: "new", userID: one.userID}, "no-bound-flow"), int(stepUpWindow.Seconds()))
	passkeyError(t, charge(passkeyActor{sessionID: "different", userID: "different"}, "no-bound-flow"), nil)
}
