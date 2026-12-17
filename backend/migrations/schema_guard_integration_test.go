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
	t.Run("version 11", func(t *testing.T) { testLegacyGalleryUpgrade(t, 10, 11) })
	t.Run("version 14", func(t *testing.T) { testLegacyGalleryUpgrade(t, 13, 14) })
}

func testLegacyGalleryUpgrade(t *testing.T, sharedVersion uint, legacyVersion int) {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, sharedVersion); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, dsn)
	assertMigrationVersion(t, conn, int(sharedVersion))
	gallerySQL, err := os.ReadFile("000018_gallery.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := conn.Exec(ctx, string(gallerySQL)); err != nil {
		t.Fatal(err)
	}
	execPreset(t, conn, `INSERT INTO users (email, login_name, display_name) VALUES
		('legacy-gallery@example.test', 'legacy-gallery', 'Legacy Gallery'),
		('reviewer@example.test', 'reviewer', 'Reviewer');
		INSERT INTO gallery.access (user_id, is_member, can_review)
			SELECT id, login_name='legacy-gallery', login_name='reviewer' FROM users;
		INSERT INTO gallery.projects (author_id, request_id, content, status)
			SELECT id, gen_random_uuid(), jsonb_build_object('title', 'Original', 'state', state), state
			FROM users CROSS JOIN (VALUES ('pending'),('rejected')) AS states(state) WHERE login_name='legacy-gallery';
		INSERT INTO gallery.reviews (project_id, reviewer_id, decision, reason)
			SELECT p.id, u.id, 'rejected', 'Missing link' FROM gallery.projects p CROSS JOIN users u
			WHERE p.status='rejected' AND u.login_name='reviewer'`)
	snapshot := func() string {
		t.Helper()
		var rows string
		err := conn.QueryRow(ctx, `SELECT jsonb_build_array(
			(SELECT jsonb_agg(a ORDER BY user_id) FROM gallery.access a),
			(SELECT jsonb_agg(p ORDER BY id) FROM gallery.projects p),
			(SELECT jsonb_agg(r ORDER BY project_id, decision) FROM gallery.reviews r))::text`).Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := snapshot()
	if _, err := conn.Exec(ctx, "UPDATE schema_migrations SET version = $1", legacyVersion); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Down(dsn); err == nil || !strings.Contains(err.Error(), "legacy gallery migration") {
		t.Fatalf("expected rollback to reject legacy version %d: %v", legacyVersion, err)
	}
	assertMigrationVersion(t, conn, legacyVersion)
	if legacyVersion == 11 {
		// Resume after official v11 with the old gallery still present.
		// 正式 v11 迁移完成后，旧版创意大厅表仍在，后续升级应能继续。
		if err := migrations.MigrateTo(dsn, 11); err != nil {
			t.Fatal(err)
		}
		requirePreset(t, conn, "missing official invitation preset", `SELECT EXISTS (SELECT FROM information_schema.columns
			WHERE table_schema=current_schema() AND table_name='invitations' AND column_name='account_type')`)
	}
	for range 2 {
		if err := migrations.Up(dsn); err != nil {
			t.Fatal(err)
		}
		assertMigrationVersion(t, conn, latestMigration)
		assertAuthTables(t, conn, 6, 4)
		if snapshot() != before {
			t.Fatal("upgrade changed gallery access, projects or reviews")
		}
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
		{"partial invitation preset", "ALTER TABLE invitations ADD COLUMN account_type text", "without the expected D6 activity schema", 10, 10, true},
		{"mislabelled 000011", "UPDATE schema_migrations SET version = 11", "without the expected D4.1 invitation preset schema", 10, 11, true},
		{"downgraded preset number only", "UPDATE schema_migrations SET version = 10", "without the expected D6 activity schema", 11, 10, true},
		{"unsafe invitation default", "ALTER TABLE invitations ALTER COLUMN account_type SET DEFAULT 'member'", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"nullable department list", "ALTER TABLE invitations ALTER COLUMN department_slugs DROP NOT NULL", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"missing approval reference", "ALTER TABLE invitations DROP CONSTRAINT invitations_approval_assignment_id_fkey", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"unvalidated preset", "ALTER TABLE invitations DROP CONSTRAINT invitations_preset_check, ADD CONSTRAINT invitations_preset_check CHECK (true)", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"disabled preset trigger", "ALTER TABLE invitations DISABLE TRIGGER invitation_guard_preset", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"unprotected activation check", "ALTER FUNCTION invitation_require_membership() RESET search_path", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"missing activation check", "DROP TRIGGER invitation_require_membership ON invitations", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"writable invitation identity", "GRANT UPDATE(email) ON invitations TO PUBLIC", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"mislabelled 000012", "UPDATE schema_migrations SET version = 12", "without the expected D4.2 role approval schema", 11, 12, true},
		{"partially added roles", "ALTER TABLE invitations ADD COLUMN roles text[]", "without the expected D4.1 invitation preset schema", 11, 11, true},
		{"downgraded role number only", "UPDATE schema_migrations SET version = 11", "without the expected D4.1 invitation preset schema", 12, 11, true},
		{"unsafe role default", "ALTER TABLE invitations ALTER COLUMN roles SET DEFAULT '{activity_admin}'", "without the expected D4.2 role approval schema", 12, 12, true},
		{"missing access approval", "ALTER TABLE invitations DROP CONSTRAINT invitations_approval_access_id_fkey", "without the expected D4.2 role approval schema", 12, 12, true},
		{"disabled role activation", "ALTER TABLE invitations DISABLE TRIGGER invitation_require_roles", "without the expected D4.2 role approval schema", 12, 12, true},
		{"missing last administrator guard", "DROP TRIGGER rbac_guard_last_full ON memberships", "without the expected D4.2 role approval schema", 12, 12, true},
		{"unprotected loss of access", "ALTER FUNCTION rbac_end_access() RESET search_path", "without the expected D4.2 role approval schema", 12, 12, true},
		{"writable grant", "GRANT UPDATE(granted_by) ON role_assignments TO PUBLIC", "without the expected D4.2 role approval schema", 12, 12, true},
		{"mislabelled 000013", "UPDATE schema_migrations SET version = 13", "without the expected activity rotation and account profile schema", 12, 13, true},
		{"downgraded version only", "UPDATE schema_migrations SET version = 12", "without the expected D4.2 role approval schema", 13, 12, true},
		{"partial profile upgrade", "ALTER TABLE account_profiles ADD COLUMN college text", "without the expected D4.2 role approval schema", 12, 12, true},
		{"partial profile code upgrade", "ALTER TABLE email_challenges ADD COLUMN profile_request bytea", "without the expected D4.2 role approval schema", 12, 12, true},
		{"rotation-only 000013", "ALTER TABLE account_profiles DROP COLUMN college, DROP COLUMN major, DROP COLUMN class_name; ALTER TABLE email_challenges DROP COLUMN profile_request", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"missing checkpoint rotation limit", "ALTER TABLE activity_checkpoints DROP CONSTRAINT activity_checkpoints_rotation_seconds_check", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"wrong checkpoint rotation default", "ALTER TABLE activity_checkpoints ALTER COLUMN rotation_seconds SET DEFAULT 15", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"stale session rotation limit", "ALTER TABLE activity_checkin_sessions ADD CHECK (rotation_seconds BETWEEN 15 AND 120)", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"nonunique login email", "ALTER TABLE users DROP CONSTRAINT users_email_key", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"nullable profile major", "ALTER TABLE account_profiles ALTER COLUMN major DROP NOT NULL", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"unsafe class default", "ALTER TABLE account_profiles ALTER COLUMN class_name SET DEFAULT 'unknown'", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"missing profile education check", "ALTER TABLE account_profiles DROP CONSTRAINT account_profiles_education_check", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"mixed profile code purpose", "ALTER TABLE email_challenges DROP CONSTRAINT email_challenges_profile_purpose, ADD CONSTRAINT email_challenges_profile_purpose CHECK (profile_request IS NULL OR octet_length(profile_request) = 32)", "without the expected activity rotation and account profile schema", 13, 13, true},
		{"mislabelled 000014", "UPDATE schema_migrations SET version = 14", "without the expected activity category schema", 13, 14, true},
		{"missing category validation", "ALTER TABLE activities DISABLE TRIGGER activities_validate_categories", "without the expected activity category schema", 14, 14, true},
		{"missing checkpoint deletion audit", "ALTER TABLE activity_checkpoints DISABLE TRIGGER audit_activity_checkpoint_delete", "without the expected checkpoint deletion schema", 15, 15, true},
		{"mislabelled 000016", "UPDATE schema_migrations SET version = 16", "without the expected profile setup schema", 15, 16, true},
		{"partial profile setup", "ALTER TABLE users ADD COLUMN profile_setup_pending boolean NOT NULL DEFAULT false", "without the expected checkpoint deletion schema", 15, 15, true},
		{"downgraded profile setup version only", "UPDATE schema_migrations SET version = 15", "without the expected checkpoint deletion schema", 16, 15, true},
		{"unsafe profile setup default", "ALTER TABLE users ALTER COLUMN profile_setup_pending SET DEFAULT true", "without the expected profile setup schema", 16, 16, true},
		{"nullable real name", "ALTER TABLE account_profiles ALTER COLUMN real_name DROP NOT NULL", "without the expected profile setup schema", 16, 16, true},
		{"weak real name check", "ALTER TABLE account_profiles DROP CONSTRAINT account_profiles_real_name_check, ADD CONSTRAINT account_profiles_real_name_check CHECK (char_length(real_name) <= 64)", "without the expected profile setup schema", 16, 16, true},
		{"nonunique login name", "ALTER TABLE users DROP CONSTRAINT users_login_name_key", "without the expected profile setup schema", 16, 16, true},
		{"mislabelled 000017", "UPDATE schema_migrations SET version = 17", "without the expected checkpoint history schema", 16, 17, true},
		{"downgraded checkpoint history version only", "UPDATE schema_migrations SET version = 16", "without the expected profile setup schema", 17, 16, true},
		{"missing checkpoint history audit", "ALTER TABLE activity_checkpoints DISABLE TRIGGER audit_activity_checkpoint_retire", "without the expected checkpoint history schema", 17, 17, true},
		{"missing current attendance", "DROP VIEW activity_current_attendance", "without the expected checkpoint history schema", 17, 17, true},
		{"mislabelled 000018", "UPDATE schema_migrations SET version = 18", "without the expected gallery tables", 17, 18, true},
		{"incomplete gallery", "ALTER TABLE gallery.reviews DROP COLUMN reason", "without the expected gallery tables", 18, 18, true},
		{"partial legacy gallery", "CREATE SCHEMA gallery; CREATE TABLE gallery.access(user_id uuid); UPDATE schema_migrations SET version=11", "without the expected gallery tables", 10, 11, true},
		{"future 000019", "UPDATE schema_migrations SET version = 19", "no migration found for version 19", 18, 19, true},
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
