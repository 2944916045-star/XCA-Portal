//go:build integration

package migrations_test

import (
	"os"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestLegacyGalleryVersionsUpgradeWithoutLosingData(t *testing.T) {
	t.Run("version 3", func(t *testing.T) { testLegacyGalleryUpgrade(t, 2, 3) })
	t.Run("version 6", func(t *testing.T) { testLegacyGalleryUpgrade(t, 4, 6) })
}

func testLegacyGalleryUpgrade(t *testing.T, sharedVersion uint, legacyVersion int) {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, sharedVersion); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, dsn)
	assertMigrationVersion(t, conn, int(sharedVersion))
	gallerySQL, err := os.ReadFile("000011_gallery.up.sql")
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
	if _, err := conn.Exec(ctx, "UPDATE schema_migrations SET version = $1", legacyVersion); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "legacy gallery migration") {
		t.Fatalf("expected rollback to reject legacy version 3: %v", err)
	}
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, conn, latestMigration)
	assertAuthTables(t, conn, 6, 4)
	var status string
	if err := conn.QueryRow(ctx, "SELECT status FROM gallery.projects WHERE id = $1", projectID).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("legacy gallery project status=%q: %v", status, err)
	}
}

func TestSquashedAccountMigrationRejectsIncompatibleRecordedSchemas(t *testing.T) {
	cases := []struct {
		name, setup, want string
		start             uint
		version           int
		hasVersionColumn  bool
	}{
		{"old 000004", "ALTER TABLE account_profiles DROP COLUMN version", "lacks the expected account_profiles.version column", 4, 4, false},
		{"profile-only 000005", "UPDATE schema_migrations SET version = 5", "without the expected D3 RBAC schema", 4, 5, true},
		{"incomplete 000005", "CREATE TABLE roles(id text); UPDATE schema_migrations SET version = 5", "without the expected D3 RBAC schema", 4, 5, true},
		{"mixed 000005", "ALTER TABLE memberships ADD COLUMN version bigint", "without the expected D3 RBAC schema", 5, 5, true},
		{"missing assignment uniqueness", "DROP INDEX role_assignments_current", "without the expected D3 RBAC schema", 5, 5, true},
		{"old RBAC 000006", "UPDATE schema_migrations SET version = 6", "without the expected D4 admin audit schema", 5, 6, true},
		{"incomplete audit table", "ALTER TABLE audit_events RENAME COLUMN occurred_at TO event_time", "without the expected D4 admin audit schema", 6, 6, true},
		{"missing audit grant", "DELETE FROM role_permissions WHERE permission_id = 'audit.rbac.read'", "without the expected D4 admin audit schema", 6, 6, true},
		{"missing version constraint", "ALTER TABLE memberships DROP CONSTRAINT memberships_version_check", "without the expected D4 admin audit schema", 6, 6, true},
		{"disabled append-only trigger", "ALTER TABLE audit_events DISABLE TRIGGER audit_events_immutable", "without the expected D4 admin audit schema", 6, 6, true},
		{"unprotected audit table", "ALTER TABLE audit_events DISABLE ROW LEVEL SECURITY", "without the expected D4 admin audit schema", 6, 6, true},
		{"malformed audit target", "ALTER TABLE audit_events DROP CONSTRAINT audit_events_target_check, ADD CONSTRAINT audit_events_target_check CHECK (true)", "without the expected D4 admin audit schema", 6, 6, true},
		{"invalid intent", "ALTER TABLE passkey_step_up DROP CONSTRAINT passkey_step_up_intent, ADD CONSTRAINT passkey_step_up_intent CHECK (true)", "without the expected D4 admin audit schema", 6, 6, true},
		{"partial invitation upgrade", "ALTER TABLE invitations ADD COLUMN request_id uuid", "without the expected D4 admin audit schema", 6, 6, true},
		{"mislabelled 000007", "UPDATE schema_migrations SET version = 7", "without the expected D4 invitation audit schema", 6, 7, true},
		{"missing invitation grant", "DELETE FROM role_permissions WHERE permission_id = 'invitation.create'", "without the expected D4 invitation audit schema", 7, 7, true},
		{"missing request uniqueness", "ALTER TABLE invitations DROP CONSTRAINT invitations_request_id_key", "without the expected D4 invitation audit schema", 7, 7, true},
		{"invalid invitation reference", "ALTER TABLE audit_events DROP CONSTRAINT audit_events_invitation_id_fkey", "without the expected D4 invitation audit schema", 7, 7, true},
		{"missing privacy check", "ALTER TABLE audit_events DROP CONSTRAINT audit_events_safe_text", "without the expected D4 invitation audit schema", 7, 7, true},
		{"disabled invitation trigger", "ALTER TABLE invitations DISABLE TRIGGER audit_invitation_transition", "without the expected D4 invitation audit schema", 7, 7, true},
		{"unprotected function", "ALTER FUNCTION audit_invitation_change() RESET search_path", "without the expected D4 invitation audit schema", 7, 7, true},
		{"audit write policy", "CREATE POLICY insert_event ON audit_events FOR INSERT WITH CHECK (true)", "without the expected D4 invitation audit schema", 7, 7, true},
		{"partial provider upgrade", "CREATE TABLE oidc_clients(id text)", "without the expected D4 invitation audit schema", 7, 7, true},
		{"mislabelled 000008", "UPDATE schema_migrations SET version = 8", "without the expected D5 OIDC schema", 7, 8, true},
		{"downgraded number only", "UPDATE schema_migrations SET version = 7", "without the expected D4 invitation audit schema", 8, 7, true},
		{"missing browser binding", "ALTER TABLE oidc_logouts DROP COLUMN browser_digest", "without the expected D5 OIDC schema", 8, 8, true},
		{"missing active signer uniqueness", "DROP INDEX oidc_keys_active", "without the expected D5 OIDC schema", 8, 8, true},
		{"missing provider session binding", "ALTER TABLE oidc_sessions DROP CONSTRAINT oidc_sessions_session_id_user_id_fkey", "without the expected D5 OIDC schema", 8, 8, true},
		{"disabled session revocation", "ALTER TABLE sessions DISABLE TRIGGER oidc_revoke_session", "without the expected D5 OIDC schema", 8, 8, true},
		{"missing provider privacy check", "ALTER TABLE oidc_audit DROP CONSTRAINT oidc_audit_safe_text", "without the expected D5 OIDC schema", 8, 8, true},
		{"readable provider audit", "GRANT SELECT ON oidc_audit TO PUBLIC", "without the expected D5 OIDC schema", 8, 8, true},
		{"unprotected provider recorder", "GRANT EXECUTE ON FUNCTION oidc_audit_change() TO PUBLIC", "without the expected D5 OIDC schema", 8, 8, true},
		{"provider revocation path", "ALTER FUNCTION oidc_revoke() RESET search_path", "without the expected D5 OIDC schema", 8, 8, true},
		{"unprotected provider lifecycle", "ALTER TABLE oidc_provider DISABLE TRIGGER oidc_provider_transition", "without the expected D5 OIDC schema", 8, 8, true},
		{"missing OTP isolation", "ALTER TABLE email_challenges DROP COLUMN reauth_request", "without the expected D5 OIDC schema", 8, 8, true},
		{"missing authentication time", "ALTER TABLE oidc_codes DROP COLUMN reauthenticated_at", "without the expected D5 OIDC schema", 8, 8, true},
		{"obsolete D5 layout", "DROP TABLE oidc_provider", "without the expected D5 OIDC schema", 8, 8, true},
		{"missing legacy nonce check", "ALTER TABLE oidc_codes DROP CONSTRAINT oidc_codes_nonce_check", "without the expected D5 OIDC schema", 8, 8, true},
		{"mislabelled 000009", "UPDATE schema_migrations SET version = 9", "without the expected D5 OIDC schema", 8, 9, true},
		{"mislabelled correlation rollback", "UPDATE schema_migrations SET version = 8", "without the expected D5 OIDC schema", 9, 8, true},
		{"missing logout state check", "ALTER TABLE oidc_logouts DROP CONSTRAINT oidc_logouts_state_check", "without the expected D5 OIDC schema", 9, 9, true},
		{"legacy request state check", "ALTER TABLE oidc_requests DROP CONSTRAINT oidc_requests_state_check, ADD CONSTRAINT oidc_requests_state_check CHECK (state <> '')", "without the expected D5 OIDC schema", 9, 9, true},
		{"unbounded request nonce", "ALTER TABLE oidc_requests DROP CONSTRAINT oidc_requests_nonce_check, ADD CONSTRAINT oidc_requests_nonce_check CHECK (nonce IS NOT NULL)", "without the expected D5 OIDC schema", 9, 9, true},
		{"unchecked code controls", "ALTER TABLE oidc_codes DROP CONSTRAINT oidc_codes_nonce_check, ADD CONSTRAINT oidc_codes_nonce_check CHECK (octet_length(nonce) <= 512)", "without the expected D5 OIDC schema", 9, 9, true},
		{"mislabelled 000010", "UPDATE schema_migrations SET version = 10", "without the expected D6 activity schema", 9, 10, true},
		{"downgraded activity number only", "UPDATE schema_migrations SET version = 9", "without the expected D5 OIDC schema", 10, 9, true},
		{"missing activity audit rls", "ALTER TABLE activity_audit_events DISABLE ROW LEVEL SECURITY", "without the expected D6 activity schema", 10, 10, true},
		{"disabled activity lifecycle trigger", "ALTER TABLE activities DISABLE TRIGGER activities_enforce_lifecycle", "without the expected D6 activity schema", 10, 10, true},
		{"missing projection token expires_at", "ALTER TABLE activity_projection_tokens DROP COLUMN expires_at", "without the expected D6 activity schema", 10, 10, true},
		{"mislabelled 000011", "UPDATE schema_migrations SET version = 11", "without the expected gallery tables", 10, 11, true},
		{"future 000012", "UPDATE schema_migrations SET version = 12", "no migration found for version 12", 11, 12, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn := testdb.New(t)
			if err := migrations.MigrateTo(dsn, tc.start); err != nil {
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

func TestDirtySchemaTakesPrecedenceOverFingerprint(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 5); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, dsn)
	if _, err := conn.Exec(t.Context(), `UPDATE schema_migrations SET version = 6, dirty = true`); err != nil {
		t.Fatal(err)
	}
	for _, run := range []func(string) error{migrations.Up, migrations.Down} {
		if err := run(dsn); err == nil || !strings.Contains(err.Error(), "dirty at version 6") {
			t.Fatalf("expected dirty diagnostic, got %v", err)
		}
		var unchanged bool
		if err := conn.QueryRow(t.Context(), `SELECT version = 6 AND dirty FROM schema_migrations`).Scan(&unchanged); err != nil || !unchanged {
			t.Fatalf("dirty migration record changed: %v", err)
		}
	}
}
