//go:build integration

package passkey

import (
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testpasskey"
)

func TestPasskeyStepUpRegistrationIsBoundAndSingleUse(t *testing.T) {
	f := setupPasskeyLogin(t)
	user, otpSession := f.account(t)
	secondSession := f.session(t, user)
	_, otherAccountSession := f.account(t)
	existing := f.registerLogin(t, otpSession, testpasskey.Options{})
	f.exec(t, `UPDATE sessions SET otp_verified_at = NULL`)

	_, err := f.keys.Options(f.ctx, otpSession)
	passkeyError(t, err, ErrPasskeyRecentOTP)
	step, err := f.keys.StepUpOptions(f.ctx, otpSession, StepUpRegister)
	passkeyError(t, err, nil)
	_, err = f.keys.OptionsWithStepUp(f.ctx, otpSession, step.FlowID)
	passkeyError(t, err, ErrPasskeyRecentOTP)

	assertion := existing.assertion(t, step, testpasskey.AssertionOptions{SignCount: 1})
	for _, tc := range []struct{ token, purpose string }{
		{secondSession, StepUpRegister},
		{otherAccountSession, StepUpRegister},
		{otpSession, StepUpRevoke},
	} {
		passkeyError(t, f.keys.VerifyStepUp(f.ctx, tc.token, tc.purpose, step.FlowID, assertion), ErrPasskeyInvalidStepUp)
	}
	passkeyError(t, f.keys.VerifyStepUp(f.ctx, otpSession, StepUpRegister, step.FlowID, assertion), nil)
	passkeyError(t, f.keys.VerifyStepUp(f.ctx, otpSession, StepUpRegister, step.FlowID, assertion), ErrPasskeyInvalidStepUp)
	_, err = f.keys.OptionsWithStepUp(f.ctx, secondSession, step.FlowID)
	passkeyError(t, err, ErrPasskeyRecentOTP)
	passkeyError(t, f.keys.RevokeWithStepUp(f.ctx, otpSession, existing.recordID, f.operation(t), step.FlowID), ErrPasskeyRecentOTP)

	creation, err := f.keys.OptionsWithStepUp(f.ctx, otpSession, step.FlowID)
	passkeyError(t, err, nil)
	added, err := f.keys.VerifyWithStepUp(f.ctx, otpSession, creation.FlowID, f.operation(t), step.FlowID,
		registrationResponse(t, creation, passkeyRandom(t, 32)))
	passkeyError(t, err, nil)
	if added.ID == "" {
		t.Fatal("registration did not return the added credential")
	}
	_, err = f.keys.OptionsWithStepUp(f.ctx, otpSession, step.FlowID)
	passkeyError(t, err, ErrPasskeyRecentOTP)
}

func TestPasskeyStepUpRevocationPreservesRecovery(t *testing.T) {
	f := setupPasskeyLogin(t)
	user, token := f.account(t)
	existing := f.registerLogin(t, token, testpasskey.Options{})
	second := f.registerLogin(t, token, testpasskey.Options{})
	f.exec(t, `UPDATE sessions SET otp_verified_at = NULL`)
	newProof := func(counter uint32) string {
		t.Helper()
		step, err := f.keys.StepUpOptions(f.ctx, token, StepUpRevoke)
		passkeyError(t, err, nil)
		assertion := existing.assertion(t, step, testpasskey.AssertionOptions{SignCount: counter})
		passkeyError(t, f.keys.VerifyStepUp(f.ctx, token, StepUpRevoke, step.FlowID, assertion), nil)
		return step.FlowID
	}
	proof := newProof(1)
	passkeyError(t, f.keys.RevokeWithStepUp(f.ctx, token, second.recordID, f.operation(t), proof), nil)
	passkeyError(t, f.keys.RevokeWithStepUp(f.ctx, token, existing.recordID, f.operation(t), proof), ErrPasskeyRecentOTP)
	proof = newProof(2)
	passkeyError(t, f.keys.RevokeWithStepUp(f.ctx, token, existing.recordID, f.operation(t), proof), ErrPasskeyRecoveryOTP)
	remaining, err := f.keys.List(f.ctx, token)
	passkeyError(t, err, nil)
	if len(remaining) != 1 || remaining[0].ID != existing.recordID {
		t.Fatalf("last credential changed without OTP: %+v", remaining)
	}
	recovery := f.session(t, user)
	passkeyError(t, f.keys.Revoke(f.ctx, recovery, existing.recordID, f.operation(t)), nil)
}

func TestPasskeyStepUpExpires(t *testing.T) {
	f := setupPasskeyLogin(t)
	_, token := f.account(t)
	existing := f.registerLogin(t, token, testpasskey.Options{})
	f.exec(t, `UPDATE sessions SET otp_verified_at = NULL`)
	step, err := f.keys.StepUpOptions(f.ctx, token, StepUpRegister)
	passkeyError(t, err, nil)
	assertion := existing.assertion(t, step, testpasskey.AssertionOptions{SignCount: 1})
	f.exec(t, `UPDATE passkey_step_up SET expires_at = clock_timestamp() - interval '1 second'`)
	passkeyError(t, f.keys.VerifyStepUp(f.ctx, token, StepUpRegister, step.FlowID, assertion), ErrPasskeyInvalidStepUp)
}

// Two recently verified devices must not both succeed in revoking the last two credentials.
// 两台刚完成增强认证的设备不能同时撤销仅剩的两项凭据。
func TestPasskeyParallelStepUpRevocationsRequireRecovery(t *testing.T) {
	f := setupPasskeyLogin(t)
	user, one := f.account(t)
	two := f.session(t, user)
	first := f.registerLogin(t, one, testpasskey.Options{})
	second := f.registerLogin(t, two, testpasskey.Options{})
	f.exec(t, `UPDATE sessions SET otp_verified_at = NULL`)
	prepare := func(token string, existing loginCredential) func() error {
		t.Helper()
		proof, err := f.keys.StepUpOptions(f.ctx, token, StepUpRevoke)
		passkeyError(t, err, nil)
		assertion := existing.assertion(t, proof, testpasskey.AssertionOptions{SignCount: 1})
		passkeyError(t, f.keys.VerifyStepUp(f.ctx, token, StepUpRevoke, proof.FlowID, assertion), nil)
		operation := f.operation(t)
		return func() error { return f.keys.RevokeWithStepUp(f.ctx, token, existing.recordID, operation, proof.FlowID) }
	}
	passkeyRace(t, prepare(one, first), prepare(two, second), ErrPasskeyRecoveryOTP)
	remaining, err := f.keys.List(f.ctx, one)
	passkeyError(t, err, nil)
	if len(remaining) != 1 {
		t.Fatalf("parallel revocations left %d active credentials, want one", len(remaining))
	}
}
