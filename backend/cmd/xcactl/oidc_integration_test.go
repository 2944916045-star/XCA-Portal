//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
)

type oidcCLI struct {
	db  *pgx.Conn
	env map[string]string
}

func newOIDCCLI(t *testing.T) oidcCLI {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal("cannot connect to test database")
	}
	t.Cleanup(func() { db.Close(context.Background()) })
	return oidcCLI{db: db, env: oidcTestEnvironment(dsn)}
}

func (c oidcCLI) lookup(name string) (string, bool) {
	v, ok := c.env[name]
	return v, ok
}

func (c oidcCLI) invoke(t *testing.T, success bool, args []string) []byte {
	t.Helper()
	var out, diagnostics bytes.Buffer
	err := run(t.Context(), append([]string{"oidc"}, args...), c.lookup, &out, &diagnostics)
	if diagnostics.String() != "APP_ENV=test\n" {
		t.Fatal("unexpected diagnostic output")
	}
	if success {
		if err != nil || !json.Valid(out.Bytes()) {
			t.Fatalf("OIDC %s did not return a JSON result: %v", args[0], err)
		}
	} else if err == nil || err.Error() != "OIDC operation failed; inspect state before retrying" || out.Len() != 0 {
		t.Fatalf("OIDC %s reported success or leaked failure details", args[0])
	}
	return out.Bytes()
}

func (c oidcCLI) credential(t *testing.T, args []string) string {
	t.Helper()
	var result map[string]string
	if err := json.Unmarshal(c.invoke(t, true, args), &result); err != nil || len(result) != 2 || result["client_id"] != "app" {
		t.Fatal("unexpected credential output")
	}
	secret := result["client_secret"]
	digest, ok := session.Digest(secret)
	var stored []byte
	var row string
	err := c.db.QueryRow(t.Context(), `SELECT secret_digest, to_jsonb(c)::text FROM oidc_clients c WHERE id='app'`).Scan(&stored, &row)
	if err != nil || !ok || !bytes.Equal(digest, stored) || strings.Contains(row, secret) {
		t.Fatal("client secret was not stored as its digest alone")
	}
	return secret
}

func (c oidcCLI) assertClient(t *testing.T, version int, enabled, hasSecret bool, secrets ...string) {
	t.Helper()
	show := c.invoke(t, true, []string{"show", "--id", "app"})
	var client oidcstore.Client
	if err := json.Unmarshal(show, &client); err != nil || client.ID != "app" || client.Enabled != enabled ||
		client.HasSecret != hasSecret || client.SecretVersion != version || client.Type != "confidential" ||
		client.AuthMethod != "client_secret_basic" || client.CreatedAt.IsZero() || client.RotatedAt.IsZero() {
		t.Fatal("incorrect client metadata or credential state")
	}
	var history string
	var attributed bool
	err := c.db.QueryRow(t.Context(), `SELECT jsonb_agg(a)::text,
		bool_and(actor_source='cli' AND operator='shift-one' AND reason='approved' AND actor_id IS NULL)
		FROM oidc_audit a WHERE client_id='app'`).Scan(&history, &attributed)
	if err != nil || !attributed || bytes.Contains(show, []byte("secret_digest")) || bytes.Contains(show, []byte("client_secret\"")) {
		t.Fatal("missing attribution or sensitive metadata returned")
	}
	for _, secret := range secrets {
		digest, _ := session.Digest(secret)
		if strings.Contains(history, secret) || strings.Contains(history, hex.EncodeToString(digest)) ||
			bytes.Contains(show, []byte(secret)) || bytes.Contains(show, []byte(hex.EncodeToString(digest))) {
			t.Fatal("credential leaked through show or audit")
		}
	}
}

func TestOIDCClientLifecycle(t *testing.T) {
	c := newOIDCCLI(t)
	create := oidcMutation("create", "--id", "app", "--name", "Campus", "--scopes", "openid profile",
		"--redirect-uri", "http://127.0.0.1:4102/return", "--post-logout-uri", "http://127.0.0.1:4102/")
	rotate := oidcMutation("rotate-secret", "--id", "app")
	revoke := oidcMutation("revoke-secret", "--id", "app")
	disable := oidcMutation("disable", "--id", "app")
	if _, err := c.db.Exec(t.Context(), `CREATE FUNCTION reject_oidc_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'private audit failure'; END $$;
		CREATE CONSTRAINT TRIGGER reject_oidc_audit AFTER INSERT ON oidc_audit
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_oidc_audit()`); err != nil {
		t.Fatal(err)
	}
	c.invoke(t, false, create)
	if _, err := c.db.Exec(t.Context(), `DROP TRIGGER reject_oidc_audit ON oidc_audit`); err != nil {
		t.Fatal(err)
	}
	first := c.credential(t, create)
	c.invoke(t, false, create)
	c.assertClient(t, 1, true, true, first)
	second := c.credential(t, rotate)
	if first == second {
		t.Fatal("credential rotation left the old secret usable")
	}
	c.assertClient(t, 2, true, true, first, second)
	if got := c.invoke(t, true, revoke); string(got) != "{\"client_id\":\"app\"}\n" {
		t.Fatal("revocation exposed additional fields")
	}
	c.invoke(t, false, revoke)
	c.assertClient(t, 2, true, false, first, second)
	third := c.credential(t, rotate)
	if got := c.invoke(t, true, disable); string(got) != "{\"client_id\":\"app\"}\n" {
		t.Fatal("disable exposed additional fields")
	}
	c.invoke(t, false, rotate)
	c.invoke(t, false, disable)
	c.assertClient(t, 3, false, true, first, second, third)
	var events bool
	err := c.db.QueryRow(t.Context(), `SELECT count(*)=5 AND count(DISTINCT correlation_id)=5
		AND count(*) FILTER (WHERE operation='client.created')=1
		AND count(*) FILTER (WHERE operation='client.secret_rotated')=2
		AND count(*) FILTER (WHERE operation='client.secret_revoked')=1
		AND count(*) FILTER (WHERE operation='client.disabled')=1 FROM oidc_audit WHERE client_id='app'`).Scan(&events)
	if err != nil || !events {
		t.Fatal("successful mutations did not each produce an attributed event")
	}
}

type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) {
	return 0, errors.New("private output failure")
}

func TestOIDCLostSecretIsNotRetried(t *testing.T) {
	c := newOIDCCLI(t)
	var diagnostics bytes.Buffer
	args := oidcMutation("create", "--id", "app", "--name", "Campus", "--redirect-uri", "https://rp.example/return")
	err := run(t.Context(), append([]string{"oidc"}, args...), c.lookup, brokenOutput{}, &diagnostics)
	if err == nil || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "rotate") || diagnostics.String() != "APP_ENV=test\n" {
		t.Fatal("lost credential did not produce safe recovery instructions")
	}
	c.assertClient(t, 1, true, true)
	secret := c.credential(t, oidcMutation("rotate-secret", "--id", "app"))
	c.assertClient(t, 2, true, true, secret)
}
