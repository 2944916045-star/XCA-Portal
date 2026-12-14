//go:build integration

package migrations_test

import (
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestAccountMigrationRoundTripRestoresProfileVersionConstraint(t *testing.T) {
	dsn := testdb.New(t)
	conn := connect(t, dsn)
	ctx := t.Context()
	for range 2 {
		if err := migrations.Up(dsn); err != nil {
			t.Fatal(err)
		}
		assertMigrationVersion(t, conn, 6)
		var id string
		if err := conn.QueryRow(ctx, `INSERT INTO users (email, login_name, display_name)
			VALUES ('profile-version@example.invalid', 'version-test', 'Version Test')
			ON CONFLICT (login_name) DO UPDATE SET display_name = EXCLUDED.display_name
			RETURNING id::text`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		var version int64
		if err := conn.QueryRow(ctx, `INSERT INTO account_profiles (user_id, bio, avatar_style)
			VALUES ($1, '', 'default') RETURNING version`, id).Scan(&version); err != nil || version != 1 {
			t.Fatalf("profile default version=%d: %v", version, err)
		}
		for _, invalid := range []int64{0, 9007199254740992} {
			if _, err := conn.Exec(ctx, "UPDATE account_profiles SET version = $2 WHERE user_id = $1", id, invalid); err == nil {
				t.Fatalf("profile accepted out-of-range version %d", invalid)
			}
		}
		for range 2 {
			if err := migrations.Down(dsn); err != nil {
				t.Fatal(err)
			}
		}
		assertMigrationVersion(t, conn, 3)
		var dropped, userPreserved bool
		if err := conn.QueryRow(ctx, `SELECT to_regclass('account_profiles') IS NULL,
			EXISTS (SELECT 1 FROM users WHERE id = $1)`, id).Scan(&dropped, &userPreserved); err != nil || !dropped || !userPreserved {
			t.Fatalf("rollback: profile table removed=%t user preserved=%t: %v", dropped, userPreserved, err)
		}
	}
}
