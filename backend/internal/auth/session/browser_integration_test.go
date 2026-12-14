//go:build integration

package session_test

import (
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestBrowserSessionReadThrottlesActivityWithoutCachingIdentity(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	token, digest, err := session.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	var userID string
	var expiry, freshness, activity time.Time
	err = db.QueryRow(ctx, `WITH account AS (
		INSERT INTO users(email, login_name, display_name)
		VALUES ('browser@example.invalid', 'browser-test', 'First') RETURNING id
	) INSERT INTO sessions (user_id, session_digest, expires_at, otp_verified_at, last_used_at)
	SELECT id, $1, now() + interval '1 hour', now(), now() - interval '2 minutes'
	FROM account RETURNING user_id::text, expires_at, otp_verified_at, last_used_at`, digest[:]).
		Scan(&userID, &expiry, &freshness, &activity)
	if err != nil {
		t.Fatal(err)
	}
	sessions := session.NewSessions(db, time.Hour)
	check := func(name string) {
		t.Helper()
		id, err := sessions.ReadBrowser(ctx, token)
		if id == nil || id.DisplayName != name || err != nil {
			t.Fatalf("identity incorrect: %v %v", id, err)
		}
	}
	readTimes := func() time.Time {
		t.Helper()
		var actualExpiry, actualFreshness, actualActivity time.Time
		err := db.QueryRow(ctx, `SELECT expires_at, otp_verified_at, last_used_at
			FROM sessions WHERE session_digest=$1`, digest[:]).Scan(&actualExpiry, &actualFreshness, &actualActivity)
		if err != nil || !actualExpiry.Equal(expiry) || !actualFreshness.Equal(freshness) {
			t.Fatalf("browser read extended authentication: expiry=%v freshness=%v err=%v", actualExpiry, actualFreshness, err)
		}
		return actualActivity
	}
	check("First")
	first := readTimes()
	if !first.After(activity) {
		t.Fatal("stale activity was not touched")
	}
	if _, err := db.Exec(ctx, "UPDATE users SET display_name='Changed' WHERE id=$1", userID); err != nil {
		t.Fatal(err)
	}
	check("Changed")
	if second := readTimes(); !second.Equal(first) {
		t.Fatal("a recent activity timestamp was needlessly rewritten")
	}
	if err := sessions.Revoke(ctx, token); err != nil {
		t.Fatal(err)
	}
	if id, err := sessions.ReadBrowser(ctx, token); err != nil || id != nil {
		t.Fatalf("server did not observe revocation: %v %v", id, err)
	}
}
