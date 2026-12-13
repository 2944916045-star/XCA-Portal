//go:build integration

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (c oidcCLI) keyOperation(t *testing.T, args []string) string {
	t.Helper()
	var result map[string]string
	if err := json.Unmarshal(c.invoke(t, true, args), &result); err != nil || len(result) != 1 || len(result["kid"]) != 22 {
		t.Fatal("key command must return only the key ID")
	}
	return result["kid"]
}

func (c oidcCLI) keys(t *testing.T, issuer string, ids ...string) jose.JSONWebKeySet {
	t.Helper()
	ctx := t.Context()
	var set jose.JSONWebKeySet
	err := pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		var err error
		set, err = oidcstore.PublicKeys(ctx, tx, issuer)
		return err
	})
	if err != nil || len(set.Keys) != len(ids) || set.Keys == nil {
		t.Fatal("unexpected JWKS membership")
	}
	for _, id := range ids {
		keys := set.Key(id)
		if len(keys) != 1 || !keys[0].IsPublic() || keys[0].Algorithm != "RS256" || keys[0].Use != "sig" {
			t.Fatal("JWKS missing public verification key or exposed private material")
		}
	}
	return set
}

func (c oidcCLI) sign(t *testing.T, typ, kid string) *jose.JSONWebSignature {
	t.Helper()
	ctx := t.Context()
	key, err := base64.StdEncoding.DecodeString(c.env["OIDC_KEY_ENCRYPTION_KEY"])
	if err != nil {
		t.Fatal("invalid test key configuration")
	}
	var token string
	err = pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		var err error
		token, err = oidcstore.Sign(ctx, tx, c.env["OIDC_ISSUER"], key, typ, map[string]string{"aud": "app"})
		return err
	})
	if kid == "" {
		if err == nil || token != "" {
			t.Fatal("issued an unexpected token")
		}
		return nil
	}
	if err != nil {
		t.Fatal("failed to sign with the active key")
	}
	jws, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(jws.Signatures) != 1 {
		t.Fatal("expected a compact RS256 token")
	}
	h := jws.Signatures[0].Protected
	if h.KeyID != kid || h.ExtraHeaders[jose.HeaderType] != typ || h.JSONWebKey != nil {
		t.Fatal("signed header does not identify the expected key and token type")
	}
	return jws
}

func TestOIDCSigningKeyLifecycle(t *testing.T) {
	c := newOIDCCLI(t)
	issuer := c.env["OIDC_ISSUER"]
	c.sign(t, "JWT", "")
	rotate := oidcMutation("rotate-key")
	first := c.keyOperation(t, rotate)
	cached := c.keys(t, issuer, first)
	c.keys(t, "https://other.example")
	oldToken := c.sign(t, "JWT", first)
	c.sign(t, "at+jwt", "")
	wrappingKey := c.env["OIDC_KEY_ENCRYPTION_KEY"]
	c.env["OIDC_KEY_ENCRYPTION_KEY"] = base64.StdEncoding.EncodeToString([]byte("0987654321abcdef0987654321abcdef"))
	c.sign(t, "JWT", "")
	c.invoke(t, false, rotate)
	c.env["OIDC_KEY_ENCRYPTION_KEY"] = wrappingKey
	c.keys(t, issuer, first)
	second := c.keyOperation(t, rotate)
	if first == second {
		t.Fatal("rotation reused a kid")
	}
	both := c.keys(t, issuer, first, second)
	newToken := c.sign(t, "logout+jwt", second)
	if _, err := newToken.Verify(cached); err == nil {
		t.Fatal("new token verified using stale JWKS")
	}
	for _, token := range []*jose.JSONWebSignature{oldToken, newToken} {
		payload, err := token.Verify(both)
		if err != nil || !bytes.Equal(payload, []byte(`{"aud":"app"}`)) {
			t.Fatal("current JWKS did not verify both sides of the rotation")
		}
	}
	var onlyActive bool
	err := c.db.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE private_key IS NOT NULL)=1 AND
		bool_and((kid=$1 AND retired_at IS NOT NULL AND private_key IS NULL) OR
		(kid=$2 AND retired_at IS NULL AND private_key IS NOT NULL)) FROM oidc_keys`, first, second).Scan(&onlyActive)
	if err != nil || !onlyActive {
		t.Fatal("rotation retained an old private key")
	}
	c.keyOperation(t, oidcMutation("revoke-key", "--kid", first))
	fresh := c.keys(t, issuer, second)
	if _, err := oldToken.Verify(fresh); err == nil {
		t.Fatal("revoked key was still available to fresh verifiers")
	}
	if _, err := newToken.Verify(fresh); err != nil {
		t.Fatal("revoking retired key affected active verifier")
	}
	c.keyOperation(t, oidcMutation("revoke-key", "--kid", second))
	c.invoke(t, false, oidcMutation("revoke-key", "--kid", second))
	c.keys(t, issuer)
	c.sign(t, "JWT", "")
	var audited, removed bool
	var history string
	err = c.db.QueryRow(t.Context(), `SELECT count(*)=5 AND count(DISTINCT correlation_id)=4
		AND count(*) FILTER (WHERE operation='key.activated')=2 AND count(*) FILTER (WHERE operation='key.retired')=1
		AND count(*) FILTER (WHERE operation='key.revoked')=2 AND bool_and(actor_source='cli' AND operator='shift-one'),
		(SELECT bool_and(private_key IS NULL AND revoked_at IS NOT NULL) FROM oidc_keys),
		jsonb_agg(a)::text FROM oidc_audit a WHERE kid IS NOT NULL`).Scan(&audited, &removed, &history)
	if err != nil || !audited || !removed || strings.Contains(history, wrappingKey) || strings.Contains(history, "private_key") {
		t.Fatal("emergency revocation failed to erase signing material or audit safely")
	}
}

func TestOIDCSigningPreventsMidTransactionRotation(t *testing.T) {
	c := newOIDCCLI(t)
	kid := c.keyOperation(t, oidcMutation("rotate-key"))
	ctx := t.Context()
	other, err := pgx.Connect(ctx, c.env["DATABASE_URL"])
	if err != nil {
		t.Fatal("cannot open second connection")
	}
	defer other.Close(ctx)
	key, err := base64.StdEncoding.DecodeString(c.env["OIDC_KEY_ENCRYPTION_KEY"])
	if err != nil {
		t.Fatal("invalid test key")
	}
	err = pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		if _, err := oidcstore.Sign(ctx, tx, c.env["OIDC_ISSUER"], key, "JWT", map[string]string{"aud": "app"}); err != nil {
			return err
		}
		_, err := other.Exec(ctx, `SELECT kid FROM oidc_keys WHERE kid=$1 FOR UPDATE NOWAIT`, kid)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			return errors.New("rotation could acquire an in-use signing key")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOIDCRetiredKeyExpiresFromJWKS(t *testing.T) {
	c := newOIDCCLI(t)
	kid := c.keyOperation(t, oidcMutation("rotate-key"))
	ctx := t.Context()
	err := pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		if err := audit.AttributeCLI(ctx, tx, "ops", "scheduled retirement"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE oidc_keys SET private_key=NULL,
			retired_at=clock_timestamp()-interval '25 hours' WHERE kid=$1`, kid)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	c.keys(t, c.env["OIDC_ISSUER"])
	c.sign(t, "JWT", "")
}
