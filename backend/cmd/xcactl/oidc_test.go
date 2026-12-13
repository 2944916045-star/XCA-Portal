package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

func oidcMutation(action string, args ...string) []string {
	return append([]string{action, "--operator", "  shift-one  ", "--reason", "  approved  ", "--confirm", action}, args...)
}

func TestOIDCMutationGuards(t *testing.T) {
	for _, args := range [][]string{
		nil, {"unknown"}, {"show"}, {"show", "--id", "app", "--id", "other"},
		{"show", "--id", "app", "--secret", "private-value"},
		{"show", "--id", "app", "--operator", "on-call"},
		{"rotate-key", "--operator", "ops", "--reason", "approved"},
		{"rotate-key", "--operator", "ops", "--reason", "approved", "--confirm", "revoke-key"},
		{"disable", "--id", "app", "--reason", "approved", "--confirm", "disable"},
		{"disable", "--id", "app", "--operator", "ops", "--confirm", "disable"},
		{"disable", "--id", "app", "--operator", "ops", "--reason", "token=private-value", "--confirm", "disable"},
		{"disable", "--id", "app", "--operator", "ops", "--reason", "client_secret=private-value", "--confirm", "disable"},
		{"disable", "--id", "app", "--operator", "code_verifier: private-value", "--reason", "approved", "--confirm", "disable"},
		oidcMutation("disable", "--id", "app", "--id", "other"),
		oidcMutation("disable", "--id", "app", "--confirm", "disable"),
		oidcMutation("revoke-secret", "--id", "app", "--allow-production=maybe"),
		oidcMutation("rotate-secret", "--id", "app", "--secret", "private-value"),
		oidcMutation("rotate-key", "--id", "app"), oidcMutation("revoke-key", "--kid", "bad"),
		oidcMutation("revoke-key"), oidcMutation("rotate-secret"), oidcMutation("revoke-secret", "--id", "a:b"),
	} {
		if _, err := parseOIDC(args); err == nil || strings.Contains(err.Error(), "private-value") {
			t.Error("ambiguous command accepted or private argument echoed")
		}
	}
}

func TestOIDCCreatePolicy(t *testing.T) {
	base := oidcMutation("create", "--id", "web", "--name", "Campus", "--redirect-uri", "https://rp.example/a",
		"--redirect-uri", "https://rp.example/b", "--post-logout-uri", "https://rp.example/logout",
		"--post-logout-uri", "https://rp.example/home", "--backchannel-uri", "https://rp.example/session")
	parsed, err := parseOIDC(base)
	if err != nil || !parsed.client.Valid(true) || !slices.Equal(parsed.client.Scopes, []string{"openid"}) ||
		parsed.client.Preauthorized || parsed.allowProduction || parsed.operator != "shift-one" || parsed.reason != "approved" ||
		!slices.Equal(parsed.client.RedirectURIs, []string{"https://rp.example/a", "https://rp.example/b"}) ||
		!slices.Equal(parsed.client.PostLogoutURIs, []string{"https://rp.example/logout", "https://rp.example/home"}) {
		t.Fatal("create lost callback boundaries or granted default trust")
	}
	parsed, err = parseOIDC(append(base, "--scopes", "openid profile", "--allow-production", "--preauthorized"))
	if err != nil || !parsed.client.Valid(true) || !parsed.client.Preauthorized || !parsed.allowProduction ||
		!slices.Equal(parsed.client.Scopes, []string{"openid", "profile"}) {
		t.Fatal("explicit first-party registration failed")
	}
}

func oidcTestEnvironment(dsn string) map[string]string {
	return map[string]string{
		"APP_ENV": "test", "DATABASE_URL": dsn, "MAIL_FROM": "xca@example.invalid",
		"PUBLIC_ORIGIN": "http://127.0.0.1:4100", "OIDC_ISSUER": "http://127.0.0.1:4100",
		"OTP_HMAC_KEY":            base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
		"RATE_LIMIT_HMAC_KEY":     base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210")),
		"OIDC_KEY_ENCRYPTION_KEY": base64.StdEncoding.EncodeToString([]byte("abcdef0123456789abcdef0123456789")),
	}
}

func TestOIDCDisabledBeforeDatabaseAccess(t *testing.T) {
	env := oidcTestEnvironment("postgres://test:password@db.example.org/xca?sslmode=disable")
	delete(env, "OIDC_ISSUER")
	delete(env, "OIDC_KEY_ENCRYPTION_KEY")
	lookup := func(name string) (string, bool) { value, ok := env[name]; return value, ok }
	var out, diagnostics bytes.Buffer
	err := run(context.Background(), []string{"oidc", "show", "--id", "app"}, lookup, &out, &diagnostics)
	if err == nil || err.Error() != "OIDC configuration is required" || out.Len() > 0 || diagnostics.String() != "APP_ENV=test\n" {
		t.Fatal("disabled OIDC should refuse database access")
	}
	delete(env, "APP_ENV")
	diagnostics.Reset()
	err = run(context.Background(), []string{"oidc", "show", "--id", "app"}, lookup, &out, &diagnostics)
	if err == nil || !strings.Contains(err.Error(), "explicit APP_ENV") || out.Len() > 0 || diagnostics.Len() > 0 {
		t.Fatal("OIDC operations must not silently default to development")
	}
}
