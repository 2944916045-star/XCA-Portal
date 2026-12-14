//go:build integration

package migrations_test

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestAccountMigrationUpgradesVersionThreeWithoutInventingIdentity(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := migrations.Down(dsn); err != nil {
			t.Fatal(err)
		}
	}
	conn := connect(t, dsn)
	assertMigrationVersion(t, conn, 3)
	ctx := context.Background()
	digest := sha256.Sum256([]byte("pre-account-migration-session"))
	var userID, sessionID string
	err := conn.QueryRow(ctx, `WITH account AS (
		INSERT INTO users (email, login_name, display_name)
		VALUES ('existing-d2@example.invalid', 'existing-d2', 'Existing') RETURNING id
	) INSERT INTO sessions (user_id, session_digest, expires_at, otp_verified_at)
	SELECT id, $1, clock_timestamp() + interval '1 hour', clock_timestamp() FROM account RETURNING user_id::text, id::text`,
		digest[:]).Scan(&userID, &sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, conn, 6)
	var stillAssociated string
	var method *string
	var hasProfile, hasMembership, hadOTP bool
	err = conn.QueryRow(ctx, `SELECT s.user_id::text, s.authentication_method, s.otp_verified_at IS NOT NULL,
		EXISTS(SELECT 1 FROM account_profiles p WHERE p.user_id = s.user_id),
		EXISTS(SELECT 1 FROM memberships m WHERE m.user_id = s.user_id)
		FROM sessions s WHERE s.id = $1`, sessionID).Scan(&stillAssociated, &method, &hadOTP, &hasProfile, &hasMembership)
	if err != nil || stillAssociated != userID || method != nil || !hadOTP || hasProfile || hasMembership {
		t.Fatalf("migration altered existing identity: method=%v, hasOTP=%v, profile=%v, membership=%v, err=%v",
			method, hadOTP, hasProfile, hasMembership, err)
	}
	var departmentCount int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM departments`).Scan(&departmentCount); err != nil || departmentCount != 4 {
		t.Fatalf("department seed count=%d: %v", departmentCount, err)
	}
}
