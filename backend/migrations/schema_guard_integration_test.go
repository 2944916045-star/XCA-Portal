//go:build integration

package migrations_test

import (
	"os"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestLegacyGalleryVersionThreeUpgradesWithoutLosingData(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := migrations.Down(dsn); err != nil {
			t.Fatal(err)
		}
	}
	conn := connect(t, dsn)
	assertMigrationVersion(t, conn, 2)
	gallerySQL, err := os.ReadFile("000006_gallery.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := conn.Exec(ctx, string(gallerySQL)); err != nil {
		t.Fatal(err)
	}
	const projectID = "23635e82-ca69-4bb2-bad4-d31650c82b59"
	if _, err := conn.Exec(ctx, `WITH author AS (
		INSERT INTO users (email, login_name, display_name)
		VALUES ('legacy-gallery@example.test', 'legacy-gallery', 'Legacy Gallery') RETURNING id
	)
	INSERT INTO gallery.projects (id, author_id, request_id, content)
	SELECT $1, id, gen_random_uuid(), '{}'::jsonb FROM author`, projectID); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "UPDATE schema_migrations SET version = 3"); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "legacy gallery migration") {
		t.Fatalf("expected rollback to reject legacy version 3: %v", err)
	}
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, conn, 6)
	assertAuthTables(t, conn, 6, 4)
	var status string
	if err := conn.QueryRow(ctx, "SELECT status FROM gallery.projects WHERE id = $1", projectID).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("legacy gallery project status=%q: %v", status, err)
	}
}

func TestSquashedAccountMigrationRejectsIncompatibleRecordedSchemas(t *testing.T) {
	cases := []struct {
		name, setup, want string
		version           int
		hasVersionColumn  bool
	}{
		{"old 000004", "ALTER TABLE account_profiles DROP COLUMN version", "lacks the expected account_profiles.version column", 4, false},
		{"orphaned 000005", "UPDATE schema_migrations SET version = 5", "schema records legacy migration 000005", 5, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := testdb.New(t)
			if err := migrations.Up(dsn); err != nil {
				t.Fatal(err)
			}
			if err := migrations.Down(dsn); err != nil {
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
