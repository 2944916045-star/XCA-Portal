//go:build integration

package account

import (
	"errors"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
)

func TestProfileRevisionSerializesConcurrentReplacement(t *testing.T) {
	f := setup(t)
	id := f.user(t, "profile-race")
	tokens := []string{f.issueSession(t, id, "email_otp"), f.issueSession(t, id, "passkey")}
	for _, version := range []int64{1, 2} {
		a := ProfileUpdate{Version: version, DisplayName: "First editor", Bio: "First bio", AvatarStyle: "ocean"}
		b := ProfileUpdate{Version: version, DisplayName: "Second editor", Bio: "Second bio", AvatarStyle: "forest"}
		winner := raceProfileEditors(t, f, tokens, []ProfileUpdate{a, b})
		latest, err := f.svc.Profile(t.Context(), tokens[0])
		checkErr(t, err, nil)
		if latest.Version != version+1 || latest.DisplayName != winner.DisplayName ||
			latest.Bio != winner.Bio || latest.AvatarStyle != winner.AvatarStyle {
			t.Fatalf("losing transaction changed profile; stored=%+v, winner=%+v", latest, winner)
		}
		stale := ProfileUpdate{Version: version, DisplayName: "Stale name", Bio: "Stale bio", AvatarStyle: "amber"}
		_, err = f.svc.UpdateProfile(t.Context(), tokens[0], stale)
		checkErr(t, err, ErrProfileVersionConflict)
		after, err := f.svc.Profile(t.Context(), tokens[1])
		checkErr(t, err, nil)
		if after != latest {
			t.Fatalf("stale replacement changed stored profile: %+v, wanted %+v", after, latest)
		}
	}
}

func raceProfileEditors(t *testing.T, f fixture, tokens []string, edits []ProfileUpdate) Profile {
	t.Helper()
	type outcome struct {
		profile Profile
		err     error
	}
	start := make(chan struct{})
	done := make(chan outcome, len(edits))
	for i, edit := range edits {
		go func() {
			<-start
			profile, err := f.svc.UpdateProfile(t.Context(), tokens[i], edit)
			done <- outcome{profile, err}
		}()
	}
	close(start)
	var winner Profile
	successes := 0
	for range edits {
		got := <-done
		if got.err == nil {
			successes++
			winner = got.profile
		} else if !errors.Is(got.err, ErrProfileVersionConflict) {
			t.Errorf("concurrent update returned %v", got.err)
		}
	}
	if successes != 1 {
		t.Fatalf("same base version had %d successful updates, want one", successes)
	}
	return winner
}

func TestPrincipalIsStableAndDoesNotRequireMembership(t *testing.T) {
	f := setup(t)
	id := f.user(t, "principal-owner")
	token := f.issueSession(t, id, "passkey")
	sessions := session.NewSessions(f.pool, 0)
	principal, err := sessions.ResolvePrincipal(t.Context(), token)
	checkErr(t, err, nil)
	if principal == nil || principal.UserID != id {
		t.Fatalf("active session resolved into wrong principal: %+v", principal)
	}
	f.exec(t, `INSERT INTO memberships (user_id, status) VALUES ($1, 'pending')`, id)
	principal, err = sessions.ResolvePrincipal(t.Context(), token)
	checkErr(t, err, nil)
	if principal == nil || principal.UserID != id {
		t.Fatalf("membership influenced session principal: %+v", principal)
	}
	f.exec(t, `UPDATE sessions SET revoked_at = clock_timestamp() WHERE session_digest = $1`, mustDigest(t, token))
	principal, err = sessions.ResolvePrincipal(t.Context(), token)
	checkErr(t, err, nil)
	if principal != nil {
		t.Fatal("revoked session still resolved to an authenticated principal")
	}
}
