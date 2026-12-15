//go:build integration

package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
)

func TestCLIBootstrapIncludesMembershipAndIndependentGrants(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	lookup := cliTestLookup(dsn)
	var id string
	if err := db.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name)
		VALUES ('first@example.invalid','first','First') RETURNING id::text`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	invoke := func(want error, detail, action, target string, extra ...string) {
		t.Helper()
		var out, diagnostics bytes.Buffer
		args := []string{"rbac", action, "--user-id", target, "--operator", "  shift-one  ", "--reason", "  approved  ", "--confirm", action}
		err := run(ctx, append(args, extra...), lookup, &out, &diagnostics)
		if !errors.Is(err, want) || diagnostics.String() != "APP_ENV=test\n" {
			t.Fatalf("rbac %s: got %v, want %v", action, err, want)
		}
		if err != nil {
			if out.Len() != 0 || !strings.Contains(err.Error(), detail) || strings.Contains(err.Error(), "private") {
				t.Fatalf("rbac %s returned unsafe output or wrong diagnostic: %v", action, err)
			}
		} else if !strings.Contains(out.String(), detail) {
			t.Fatalf("rbac %s: missing %q in result", action, detail)
		}
	}
	invoke(az.ErrNotFound, "assignment_not_found", "bootstrap", "51230422-4382-4204-9233-40cb9ca78776")
	invoke(az.ErrConflict, "assignment_conflict", "recover", id)
	invoke(az.ErrConflict, "assignment_conflict: membership_missing", "grant", id, "--role", "membership_admin")
	if _, err := db.Exec(ctx, `CREATE FUNCTION reject_activation() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'private audit failure'; END $$;
		CREATE CONSTRAINT TRIGGER reject_activation AFTER INSERT ON audit_events DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW WHEN (NEW.operation='membership.status_changed') EXECUTE FUNCTION reject_activation()`); err != nil {
		t.Fatal(err)
	}
	invoke(az.ErrUnavailable, "service_unavailable", "bootstrap", id)
	var clean bool
	if err := db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM memberships)
		AND NOT EXISTS(SELECT FROM membership_status_history)
		AND NOT EXISTS(SELECT FROM role_assignments)
		AND NOT EXISTS(SELECT FROM audit_events)`).Scan(&clean); err != nil || !clean {
		t.Fatalf("failed audit left membership state: %v", err)
	}
	if _, err := db.Exec(ctx, `DROP TRIGGER reject_activation ON audit_events`); err != nil {
		t.Fatal(err)
	}
	invoke(nil, "role: access_admin", "bootstrap", id)
	invoke(az.ErrConflict, "assignment_conflict", "bootstrap", id)
	invoke(az.ErrConflict, "assignment_conflict", "recover", id)
	invoke(az.ErrLastAdmin, "last_full_admin", "disable-account", id)
	var initial bool
	err = db.QueryRow(ctx, `SELECT status='active' AND version=2 AND joined_at IS NOT NULL
		AND (SELECT count(*)=3 AND bool_and(revoked_at IS NULL) AND count(*) FILTER (WHERE role_id='access_admin' AND grant_source='cli_bootstrap')=1 FROM role_assignments)
		AND NOT EXISTS(SELECT FROM membership_departments)
		AND (SELECT array_agg(status ORDER BY id)=ARRAY['pending','active']
			AND array_agg(previous_status ORDER BY id)=ARRAY[NULL,'pending']::text[] FROM membership_status_history WHERE user_id=$1)
		AND (SELECT count(*)=5 AND count(DISTINCT correlation_id)=1
			AND bool_and(actor_source='cli' AND actor_id IS NULL AND operator='shift-one' AND reason='approved')
			AND count(*) FILTER (WHERE operation='membership.created' AND before_state IS NULL AND after_state='pending')=1
			AND count(*) FILTER (WHERE operation='membership.status_changed' AND before_state='pending' AND after_state='active')=1
			AND count(*) FILTER (WHERE operation='role.bootstrap' AND role_id='access_admin')=1
			AND count(*) FILTER (WHERE operation='role.granted' AND role_id IN ('membership_admin','activity_admin'))=2
			FROM audit_events WHERE target_user_id=$1)
		FROM memberships WHERE user_id=$1`, id).Scan(&initial)
	if err != nil || !initial {
		t.Fatalf("membership, history, audit or independent grants incorrect: %v", err)
	}
	for _, role := range []string{"membership_admin", "activity_admin"} {
		invoke(az.ErrConflict, "assignment_conflict: duplicate_assignment", "grant", id, "--role", role)
	}
	invoke(nil, "new assignments: 0", "grant-bundle", id, "--bundle", "full_admin")
	var granted bool
	err = db.QueryRow(ctx, `SELECT count(*)=3 AND bool_and(user_id=$1 AND revoked_at IS NULL AND grant_operator='shift-one')
		AND count(*) FILTER (WHERE grant_source='cli')=2 FROM role_assignments`, id).Scan(&granted)
	if err != nil || !granted {
		t.Fatalf("independent administrator grants incomplete: %v", err)
	}
	var other string
	if err := db.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name)
		VALUES ('second@example.invalid','second','Second') RETURNING id::text`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, other); err != nil {
			return err
		}
		return account.ActivateNewMemberInTx(ctx, tx, other)
	}); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"membership_admin", "activity_admin"} {
		invoke(nil, "role: "+role, "grant", other, "--role", role)
	}
	invoke(nil, "new assignments: 1", "grant-bundle", other, "--bundle", "full_admin")
	invoke(nil, "account disabled", "disable-account", other)
}

func TestCLIRecoverLegacyGlobalAdministratorBeforeUpgrade(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	var user, original string
	err = db.QueryRow(ctx, `WITH legacy AS (
		INSERT INTO users(email,login_name,display_name) VALUES('legacy@example.invalid','legacy','Legacy') RETURNING id
	) INSERT INTO role_assignments(user_id,role_id,scope,grant_source,grant_operator,grant_reason)
		SELECT id,'access_admin','global','cli_bootstrap','legacy','initial grant' FROM legacy
		RETURNING user_id::text,id::text`).Scan(&user, &original)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(dsn); err == nil {
		t.Fatal("upgraded an enabled legacy access holder without an eligible global administrator")
	}
	var blocked bool
	err = db.QueryRow(ctx, `SELECT version=11 AND NOT dirty FROM schema_migrations`).Scan(&blocked)
	if err != nil || !blocked {
		t.Fatalf("migration did not stop cleanly at v11: %v", err)
	}
	var out, diagnostics bytes.Buffer
	err = run(ctx, []string{"rbac", "recover", "--user-id", user, "--operator", "on-call", "--reason", "approved recovery",
		"--confirm", "recover"}, cliTestLookup(dsn), &out, &diagnostics)
	if err != nil || diagnostics.String() != "APP_ENV=test\n" || !strings.Contains(out.String(), "membership: active") ||
		!strings.Contains(out.String(), "role: access_admin") || strings.Contains(out.String(), original) {
		t.Fatalf("recovery did not report the new administrator: %v", err)
	}
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	var recovered bool
	err = db.QueryRow(ctx, `SELECT count(*)=4 AND count(*) FILTER (WHERE revoked_at IS NULL)=3
		AND count(*) FILTER (WHERE id=$1 AND revoke_source='cli' AND revoke_operator='on-call')=1
		AND count(*) FILTER (WHERE grant_source='cli_recover' AND revoked_at IS NULL AND role_id='access_admin')=1
		AND (SELECT count(*)=6 AND count(DISTINCT correlation_id)=1 FROM audit_events WHERE operator='on-call')
		FROM role_assignments WHERE user_id=$2`, original, user).Scan(&recovered)
	if err != nil || !recovered {
		t.Fatalf("recovery or upgrade failed to preserve the authorization history: %v", err)
	}
}
