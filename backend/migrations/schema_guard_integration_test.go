//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestSquashedAccountMigrationRejectsIncompatibleRecordedSchemas(t *testing.T) {
	cases := []struct {
		name, setup, want string
		version           int
		hasVersionColumn  bool
	}{
		{"old 000004", "ALTER TABLE account_profiles DROP COLUMN version", "lacks the expected account_profiles.version column", 4, false},
		{"profile-only 000005", "UPDATE schema_migrations SET version = 5", "without the expected D3 RBAC schema", 5, true},
		{"incomplete 000005", "CREATE TABLE roles(id text); UPDATE schema_migrations SET version = 5", "without the expected D3 RBAC schema", 5, true},
		{"unpublished 000006", "UPDATE schema_migrations SET version = 6", "no migration found for version 6", 6, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := testdb.New(t)
			if err := migrateToD2(dsn); err != nil {
				t.Fatal(err)
			}
			conn := connect(t, dsn)
			ctx := t.Context()
			if _, err := conn.Exec(ctx, tc.setup); err != nil {
				t.Fatal(err)
			}
			for _, run := range []func(string) error{migrations.Up, migrations.Down} {
				err := run(dsn)
				if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), dsn) {
					t.Fatalf("expected safe migration diagnostic %q, got %v", tc.want, err)
				}
				assertMigrationVersion(t, conn, tc.version)
				var hasVersionColumn bool
				err = conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns
					WHERE table_schema = current_schema() AND table_name = 'account_profiles' AND column_name = 'version')`).
					Scan(&hasVersionColumn)
				if err != nil || hasVersionColumn != tc.hasVersionColumn {
					t.Fatalf("migration changed schema: version column present=%v, error=%v", hasVersionColumn, err)
				}
				var count int
				if err := conn.QueryRow(ctx, "SELECT count(*) FROM departments").Scan(&count); err != nil || count != 4 {
					t.Fatalf("migration changed departments: count=%d, error=%v", count, err)
				}
			}
		})
	}
}
