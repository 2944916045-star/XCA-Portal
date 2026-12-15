//go:build integration

package emailcode

import (
	"crypto/sha256"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
)

func profileUser(t *testing.T, env *integrationEnv, email, login string) string {
	t.Helper()
	var id string
	if err := env.pool.QueryRow(t.Context(), `INSERT INTO users(email, login_name, display_name)
		VALUES ($1, $2, 'Test') RETURNING id::text`, email, login).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func profileProof(t *testing.T, env *integrationEnv, user, email string, binding []byte, exceptID string) (account.ProfileProof, string) {
	t.Helper()
	flow, err := env.svc.RequestProfileCode(t.Context(), user, email, netip.MustParseAddr("192.0.2.10"), binding)
	if err != nil {
		t.Fatal(err)
	}
	id, code := mailpitMessage(t, email, exceptID)
	waitDelivered(t, env.pool, flow.FlowID)
	return account.ProfileProof{Email: email, FlowID: flow.FlowID, Code: code}, id
}

func verifyProfile(t *testing.T, env *integrationEnv, user string, binding []byte, proofs ...account.ProfileProof) bool {
	t.Helper()
	ctx := t.Context()
	tx, err := env.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT FROM users WHERE id = $1 FOR UPDATE`, user); err != nil {
		t.Fatal(err)
	}
	ok, err := env.svc.VerifyProfileCodes(ctx, tx, user, binding, proofs)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return ok
}

func expireCooldown(t *testing.T, env *integrationEnv) {
	t.Helper()
	if _, err := env.pool.Exec(t.Context(), `UPDATE auth_rate_limits SET expires_at = clock_timestamp() - interval '1 second'
		WHERE scope = 'email_cooldown'`); err != nil {
		t.Fatal(err)
	}
}

func wrongProfileCode(proof account.ProfileProof) account.ProfileProof {
	if proof.Code == "000000" {
		proof.Code = "111111"
	} else {
		proof.Code = "000000"
	}
	return proof
}

func TestProfileCodeEligibilityAndCooldown(t *testing.T) {
	env := setupIntegration(t)
	ctx, ip := t.Context(), netip.MustParseAddr("192.0.2.10")
	env.cfg.DependencyTimeout, env.cfg.SMTPTimeout = time.Second, time.Second
	svc, err := New(ctx, env.pool, env.cfg, env.sender, nil, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	binding := sha256.Sum256([]byte("profile"))
	owner := profileUser(t, env, testEmail(t), "profile-owner")
	occupied, disabled, invited := testEmail(t), testEmail(t), testEmail(t)
	profileUser(t, env, occupied, "profile-active")
	other := profileUser(t, env, disabled, "profile-other")
	createInvitation(t, env, invited, "profile-invited")
	if _, err := env.pool.Exec(ctx, `UPDATE users SET status = 'disabled' WHERE id = $1`, other); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ user, email string }{
		{owner, occupied}, {owner, disabled}, {owner, invited}, {other, testEmail(t)},
	} {
		flow, err := svc.RequestProfileCode(ctx, tc.user, tc.email, ip, binding[:])
		if err != nil || !validFlow(flow.FlowID) || time.Until(flow.ExpiresAt) < 9*time.Minute || flow.RetryAfterSeconds != 60 {
			t.Fatalf("ineligible profile request did not receive an opaque flow: %v", err)
		}
		var limited *ratelimit.Error
		if _, err := env.svc.Request(ctx, tc.email, "", ip); !errors.As(err, &limited) || limited.RetryAfterSeconds < 1 {
			t.Fatal("ineligible profile request bypassed shared cooldown")
		}
	}
	poll(t, func() bool { return len(svc.slots) == 0 })
	var charged bool
	if err := env.pool.QueryRow(ctx, `SELECT EXISTS (SELECT FROM auth_rate_limits WHERE scope = $1)`, MailDailyScope).Scan(&charged); err != nil || charged {
		t.Fatalf("ineligible profile request charged mail delivery: %v", err)
	}
}

func TestProfileCodePurposeIsolation(t *testing.T) {
	env := setupIntegration(t)
	ctx, ip := t.Context(), netip.MustParseAddr("192.0.2.11")
	email, invited := testEmail(t), testEmail(t)
	user := profileUser(t, env, email, "profile-user")
	binding := sha256.Sum256([]byte("same binding"))
	login := request(t, env.svc, email, "", ip.String())
	loginID, loginCode := mailpitMessage(t, email, "")
	waitDelivered(t, env.pool, login.FlowID)
	expireCooldown(t, env)
	profile, profileID := profileProof(t, env, user, email, binding[:], loginID)
	expireCooldown(t, env)
	reauth, err := env.svc.RequestReauthentication(ctx, email, ip, binding[:])
	if err != nil {
		t.Fatal(err)
	}
	waitDelivered(t, env.pool, reauth.FlowID)
	_, reauthCode := mailpitMessage(t, email, profileID)
	_, token := createInvitation(t, env, invited, "profile-invite")
	invite := request(t, env.svc, invited, token, ip.String())
	_, inviteCode := mailpitMessage(t, invited, "")
	waitDelivered(t, env.pool, invite.FlowID)
	expireCooldown(t, env)
	if _, err := env.svc.RequestProfileCode(ctx, user, invited, ip, binding[:]); err != nil {
		t.Fatal(err)
	}
	for _, proof := range []account.ProfileProof{
		{Email: email, FlowID: login.FlowID, Code: loginCode},
		{Email: email, FlowID: reauth.FlowID, Code: reauthCode},
		{Email: invited, FlowID: invite.FlowID, Code: inviteCode},
	} {
		if verifyProfile(t, env, user, binding[:], proof) {
			t.Fatal("profile verification accepted another purpose")
		}
	}
	if !errors.Is(env.svc.WithVerifiedChallenge(ctx, profile.FlowID, profile.Code, acceptVerification), ErrInvalidCode) ||
		!errors.Is(env.svc.VerifyReauthentication(ctx, profile.FlowID, profile.Code, binding[:], acceptVerification), ErrInvalidCode) {
		t.Fatal("profile proof authenticated a session or OIDC request")
	}
	if err := env.svc.WithVerifiedChallenge(ctx, login.FlowID, loginCode, acceptVerification); err != nil {
		t.Fatalf("profile challenge invalidated login: %v", err)
	}
	if err := env.svc.WithVerifiedChallenge(ctx, invite.FlowID, inviteCode, acceptVerification); err != nil {
		t.Fatalf("profile challenge invalidated invitation: %v", err)
	}
	if err := env.svc.VerifyReauthentication(ctx, reauth.FlowID, reauthCode, binding[:], acceptVerification); err != nil {
		t.Fatalf("profile verification invalidated OIDC: %v", err)
	}
	if !verifyProfile(t, env, user, binding[:], profile) || verifyProfile(t, env, user, binding[:], profile) {
		t.Fatal("profile challenge must remain usable exactly once")
	}
}

func TestProfileCodesBindBothAddressesAndConsumeTogether(t *testing.T) {
	env := setupIntegration(t)
	ctx, email := t.Context(), testEmail(t)
	user := profileUser(t, env, email, "profile-user")
	other := profileUser(t, env, testEmail(t), "profile-other")
	binding, stale := sha256.Sum256([]byte("change email")), sha256.Sum256([]byte("another session"))
	current, _ := profileProof(t, env, user, email, binding[:], "")
	next, _ := profileProof(t, env, user, testEmail(t), binding[:], "")
	swapped := current
	swapped.Email = next.Email
	if verifyProfile(t, env, other, binding[:], current) || verifyProfile(t, env, user, stale[:], current) ||
		verifyProfile(t, env, user, binding[:], swapped) || verifyProfile(t, env, user, binding[:], current, current) {
		t.Fatal("proof crossed account, binding or email boundaries")
	}
	for range maxAttempts - 1 {
		if verifyProfile(t, env, user, binding[:], current, wrongProfileCode(next)) {
			t.Fatal("accepted a pair with one wrong code")
		}
	}
	tx, err := env.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	ok, err := env.svc.VerifyProfileCodes(ctx, tx, user, binding[:], []account.ProfileProof{next, current})
	if err != nil || !ok {
		t.Fatalf("partial failure consumed a valid proof: %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if !verifyProfile(t, env, user, binding[:], current, next) {
		t.Fatal("profile write rollback did not restore both proofs")
	}
	if verifyProfile(t, env, user, binding[:], current) || verifyProfile(t, env, user, binding[:], next) {
		t.Fatal("one proof survived pair consumption")
	}
}

func TestProfileCodesCountFailuresAndInvalidateResends(t *testing.T) {
	env := setupIntegration(t)
	email := testEmail(t)
	user := profileUser(t, env, email, "profile-user")
	binding := sha256.Sum256([]byte("change email"))
	first, firstID := profileProof(t, env, user, email, binding[:], "")
	expireCooldown(t, env)
	current, _ := profileProof(t, env, user, email, binding[:], firstID)
	if verifyProfile(t, env, user, binding[:], first) {
		t.Fatal("profile resend did not invalidate the prior code")
	}
	next, _ := profileProof(t, env, user, testEmail(t), binding[:], "")
	for range maxAttempts {
		if verifyProfile(t, env, user, binding[:], wrongProfileCode(current), wrongProfileCode(next)) {
			t.Fatal("wrong profile codes verified")
		}
	}
	if verifyProfile(t, env, user, binding[:], current) || verifyProfile(t, env, user, binding[:], next) {
		t.Fatal("one or both profile flows bypassed the attempt limit")
	}
}

func TestProfilePairRechecksExpiryAfterLockWait(t *testing.T) {
	env := setupIntegration(t)
	ctx, email := t.Context(), testEmail(t)
	user := profileUser(t, env, email, "profile-user")
	binding := sha256.Sum256([]byte("change email"))
	current, _ := profileProof(t, env, user, email, binding[:], "")
	next, _ := profileProof(t, env, user, testEmail(t), binding[:], "")
	tx, err := env.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT FROM users WHERE id = $1 FOR UPDATE`, user); err != nil {
		t.Fatal(err)
	}
	blocker, err := env.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var verifier sync.WaitGroup
	defer verifier.Wait()
	defer blocker.Rollback(ctx)
	if _, err := blocker.Exec(ctx, `SELECT FROM email_challenges WHERE flow_id = $1 FOR UPDATE`, next.FlowID); err != nil {
		t.Fatal(err)
	}
	var verified bool
	var verifyErr error
	verifier.Add(1)
	go func() {
		defer verifier.Done()
		verified, verifyErr = env.svc.VerifyProfileCodes(ctx, tx, user, binding[:], []account.ProfileProof{current, next})
	}()
	waitForInvitationLock(t, blocker, blocker.Conn().PgConn().PID())
	if _, err := blocker.Exec(ctx, `UPDATE email_challenges SET expires_at = clock_timestamp() WHERE flow_id = $1`, next.FlowID); err != nil {
		t.Fatal(err)
	}
	if err := blocker.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	verifier.Wait()
	if verified || verifyErr != nil {
		t.Fatalf("accepted a pair that expired while locked or returned a system error: %v", verifyErr)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if !verifyProfile(t, env, user, binding[:], current) {
		t.Fatal("failure consumed the unexpired proof")
	}
}
