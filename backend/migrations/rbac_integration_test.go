//go:build integration

package migrations_test

import (
	"crypto/sha256"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
)

func TestRBACMigrationPreservesD2AndOnlyLosesRBACOnRollback(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrateToD2(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	ctx := t.Context()
	var id string
	err := c.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name) VALUES('rbac@example.invalid','rbac-test','Fixture') RETURNING id::text`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("session migration fixture"))
	for _, statement := range []string{
		`INSERT INTO account_profiles(user_id,bio,avatar_style,version) VALUES($1,'preserve','default',3)`,
		`INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`,
		`INSERT INTO membership_departments(user_id,department_slug) VALUES($1,'ai')`,
	} {
		if _, err = c.Exec(ctx, statement, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = c.Exec(ctx, `INSERT INTO sessions(user_id,session_digest,expires_at) VALUES($1,$2,now()+interval '1 hour')`, id, digest[:]); err != nil {
		t.Fatal(err)
	}
	if err = migrations.MigrateTo(dsn, 5); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 5)
	var count int
	if err = c.QueryRow(ctx, "SELECT count(*) FROM role_assignments").Scan(&count); err != nil || count != 0 {
		t.Fatalf("unexpected role grants: %d %v", count, err)
	}
	assertPostgresCode(t, c, "23514", "INSERT INTO roles VALUES ('unknown',false,false)")
	assertPostgresCode(t, c, "23514", "INSERT INTO permissions VALUES ('unknown')")
	assertPostgresCode(t, c, "23514", "INSERT INTO role_permissions VALUES ('membership_admin','rbac.assignment.grant')")
	assertPostgresCode(t, c, "23514", "UPDATE roles SET web_delegable=true WHERE id='access_admin'")
	insert := `INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
		VALUES($1,'membership_admin',$2,'cli','test operator','fixture')`
	assertPostgresCode(t, c, "23514", insert, id, "department")
	if _, err = c.Exec(ctx, insert, id, "global"); err != nil {
		t.Fatal(err)
	}
	assertPostgresCode(t, c, "23505", insert, id, "global")
	assertPostgresCode(t, c, "23514", "DELETE FROM role_assignments WHERE user_id=$1", id)
	if err = migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 4)
	var version int
	var membership, session, rbacRemoved bool
	err = c.QueryRow(ctx, `SELECT version,
		EXISTS(SELECT 1 FROM membership_departments WHERE user_id=$1 AND department_slug='ai'),
		EXISTS(SELECT 1 FROM sessions WHERE user_id=$1 AND session_digest=$2),
		to_regclass('role_assignments') IS NULL FROM account_profiles WHERE user_id=$1`, id, digest[:]).Scan(&version, &membership, &session, &rbacRemoved)
	if err != nil || version != 3 || !membership || !session || !rbacRemoved {
		t.Fatalf("rollback changed D2 data: %d %v %v %v %v", version, membership, session, rbacRemoved, err)
	}
}
