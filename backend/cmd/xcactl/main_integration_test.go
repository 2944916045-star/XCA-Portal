//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
)

func cliTestLookup(dsn string) func(string) (string, bool) {
	env := map[string]string{
		"APP_ENV": "test", "DATABASE_URL": dsn, "MAIL_FROM": "xca@example.invalid",
		"OTP_HMAC_KEY":        base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
		"RATE_LIMIT_HMAC_KEY": base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210")),
	}
	return func(name string) (string, bool) { value, ok := env[name]; return value, ok }
}

func TestCLIInvitationLifecycle(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	lookup := cliTestLookup(dsn)
	var out, diagnostics bytes.Buffer
	ctx := context.Background()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if _, err := db.Exec(ctx, `CREATE FUNCTION reject_invitation_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'private failure details'; END $$`); err != nil {
		t.Fatal(err)
	}
	rejectAtCommit := func(args []string) {
		t.Helper()
		if _, err := db.Exec(ctx, `CREATE CONSTRAINT TRIGGER reject_invitation_audit AFTER INSERT ON audit_events
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.target_type = 'invitation')
			EXECUTE FUNCTION reject_invitation_audit()`); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		diagnostics.Reset()
		err := run(ctx, args, lookup, &out, &diagnostics)
		if err == nil || err.Error() != "database operation failed" || out.Len() != 0 || diagnostics.String() != "APP_ENV=test\n" {
			t.Fatal("failed invitation audit reported success or exposed private output")
		}
		if _, err := db.Exec(ctx, `DROP TRIGGER reject_invitation_audit ON audit_events`); err != nil {
			t.Fatal(err)
		}
	}
	create := []string{"create", "--email", "cli@example.invalid", "--ttl", "24h",
		"--operator", "  shift-one  ", "--reason", "  Approved application  "}
	rejectAtCommit(create)
	if err := run(ctx, create, lookup, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	var id, token string
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "id: ") {
			id = strings.TrimPrefix(line, "id: ")
		}
		if strings.HasPrefix(line, "token (shown once): ") {
			token = strings.TrimPrefix(line, "token (shown once): ")
		}
	}
	if id == "" || len(token) != 43 || strings.Contains(diagnostics.String(), token) {
		t.Fatal("create did not return a one-time token safely")
	}
	var login string
	if err := db.QueryRow(ctx, `SELECT login_name FROM invitations WHERE id=$1 AND display_name=login_name AND login_name ~ '^user-[0-9a-f]{16}$'`, id).Scan(&login); err != nil ||
		!strings.Contains(out.String(), "login: "+login+"\ndisplay-name: "+login+"\n") {
		t.Fatal("email-only creation did not return the stored initial names")
	}
	out.Reset()
	diagnostics.Reset()
	if err := run(ctx, []string{"show", "--id", id}, lookup, &out, &diagnostics); err != nil || !strings.Contains(out.String(), "status: active") || strings.Contains(out.String(), token) || strings.Contains(diagnostics.String(), token) {
		t.Fatal("show did not return safe active status")
	}
	out.Reset()
	revoke := []string{"revoke", "--id", id, "--operator", "shift-two", "--reason", "Withdrawn application"}
	rejectAtCommit(revoke)
	if err := run(ctx, revoke, lookup, &out, &diagnostics); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), token) || strings.Contains(diagnostics.String(), token) {
		t.Fatal("revocation disclosed the invitation secret")
	}
	out.Reset()
	if err := run(ctx, []string{"show", "--id", id}, lookup, &out, &diagnostics); err != nil || !strings.Contains(out.String(), "status: revoked") || strings.Contains(out.String(), token) {
		t.Fatal("revocation did not persist safely")
	}
	var attributed bool
	var history string
	err = db.QueryRow(ctx, `SELECT count(*) = 2 AND count(DISTINCT a.correlation_id) = 2 AND
		bool_and(a.actor_source = 'cli' AND a.actor_id IS NULL AND a.target_user_id IS NULL AND i.request_id IS NULL AND
			((a.operation = 'invitation.created' AND a.operator = 'shift-one' AND a.reason = 'Approved application') OR
			 (a.operation = 'invitation.revoked' AND a.operator = 'shift-two' AND a.reason = 'Withdrawn application'))),
		jsonb_agg(a)::text FROM audit_events a JOIN invitations i ON i.id = a.invitation_id WHERE i.id = $1`, id).
		Scan(&attributed, &history)
	if err != nil || !attributed || strings.Contains(history, token) || strings.Contains(history, "cli@example.invalid") {
		t.Fatal("CLI attribution missing or invitation secrets present in audit history")
	}
}
