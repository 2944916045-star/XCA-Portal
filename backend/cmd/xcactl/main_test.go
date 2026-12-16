package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func TestCommandOptions(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		valid bool
	}{
		{[]string{"create", "--email", "a@example.org", "--login", "a", "--display-name", "A", "--operator", "on-call", "--reason", "approved"}, true},
		{[]string{"create", "--email", "a@example.org", "--operator", "on-call", "--reason", "approved"}, true},
		{[]string{"create", "--email", "a@example.org", "--login", "guest", "--operator", "on-call", "--reason", "approved"}, false},
		{[]string{"create", "--email", "a@example.org", "--display-name", "bad\nname", "--operator", "on-call", "--reason", "approved"}, false},
		{[]string{"show", "--id", "a"}, true},
		{[]string{"revoke", "--allow-production", "--id", "a", "--operator", "on-call", "--reason", "cancelled"}, true},
		{[]string{"create", "--email", "a@example.org", "--login", "a", "--display-name", "A"}, false},
		{[]string{"revoke", "--allow-production", "--id", "a"}, false},
		{[]string{"create", "--email", "a@example.org"}, false},
		{[]string{"show", "--id", "a", "extra"}, false},
		{[]string{"remove", "--id", "a"}, false},
		{[]string{"show", "--email", "secret-value"}, false},
	} {
		_, err := parseArgs(tc.args)
		if (err == nil) != tc.valid {
			t.Errorf("parseArgs(%q) = %v", tc.args, err)
		}
		if err != nil && strings.Contains(err.Error(), "secret-value") {
			t.Error("diagnostic exposed an argument")
		}
	}
}

func TestInvitationCommandsRequireSafeAttribution(t *testing.T) {
	for _, args := range [][]string{
		{"create", "--email", "a@example.org", "--login", "a", "--display-name", "A"},
		{"revoke", "--allow-production", "--id", "a"},
	} {
		for _, invalid := range []string{" ", "name@example.org", "code 123456", "line\nbreak", strings.Repeat("x", 43)} {
			for _, labels := range [][]string{{"--operator", invalid, "--reason", "approved"}, {"--operator", "on-call", "--reason", invalid}} {
				if _, err := parseArgs(append(args, labels...)); err == nil || (invalid != " " && strings.Contains(err.Error(), invalid)) {
					t.Fatal("unsafe invitation attribution was accepted or echoed")
				}
			}
		}
		for _, labels := range [][]string{
			{"--operator", "on-call"}, {"--reason", "approved"},
			{"--operator", strings.Repeat("运", 121), "--reason", "approved"},
			{"--operator", "on-call", "--reason", strings.Repeat("准", 241)},
		} {
			if _, err := parseArgs(append(args, labels...)); err == nil {
				t.Fatal("missing or oversized attribution accepted")
			}
		}
	}
}

func TestInvitationTTLArgument(t *testing.T) {
	base := []string{"create", "--email", "a@example.org", "--login", "member", "--display-name", "Member", "--operator", "on-call", "--reason", "approved"}
	for _, tc := range []struct {
		ttl   string
		want  time.Duration
		valid bool
	}{
		{"", 7 * 24 * time.Hour, true},
		{"12h30m", 12*time.Hour + 30*time.Minute, true},
		{"1us", time.Microsecond, true},
		{"8760h", 365 * 24 * time.Hour, true},
		{"0s", 0, false},
		{"-1h", 0, false},
		{"8761h", 0, false},
		{"1ns", 0, false},
		{"invalid", 0, false},
	} {
		args := append([]string(nil), base...)
		if tc.ttl != "" {
			args = append(args, "--ttl", tc.ttl)
		}
		opts, err := parseArgs(args)
		if (err == nil) != tc.valid || (tc.valid && opts.input.TTL != tc.want) {
			t.Errorf("TTL %q: got %v, %v", tc.ttl, opts.input.TTL, err)
		}
	}
}

func TestProductionRequiresExplicitFlagBeforeDatabaseAccess(t *testing.T) {
	values := map[string]string{
		"APP_ENV":             "production",
		"DATABASE_URL":        "postgres://test:password@db.example.org/xca?sslmode=verify-full",
		"MAIL_FROM":           "xca@example.invalid",
		"MAIL_TRANSPORT":      "smtp",
		"SMTP_HOST":           "smtp.example.org",
		"SMTP_PORT":           "465",
		"SMTP_TLS_MODE":       "implicit",
		"SMTP_USERNAME":       "service",
		"SMTP_PASSWORD":       "secret-password",
		"PUBLIC_ORIGIN":       "https://example.org",
		"OTP_HMAC_KEY":        base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
		"RATE_LIMIT_HMAC_KEY": base64.StdEncoding.EncodeToString([]byte("fedcba9876543210fedcba9876543210")),
	}
	lookup := func(key string) (string, bool) { value, ok := values[key]; return value, ok }
	for _, args := range [][]string{
		{"rbac", "bootstrap", "--user-id", "51230422-4382-4204-9233-40cb9ca78776", "--operator", "on-call", "--reason", "approved", "--confirm", "bootstrap"},
		{"rbac", "bootstrap", "--user-id", "51230422-4382-4204-9233-40cb9ca78776", "--operator", "on-call", "--reason", "approved", "--confirm", "bootstrap", "--allow-production=false"},
		{"rbac", "recover", "--user-id", "51230422-4382-4204-9233-40cb9ca78776", "--operator", "on-call", "--reason", "approved", "--confirm", "recover"},
		{"rbac", "grant-bundle", "--user-id", "51230422-4382-4204-9233-40cb9ca78776", "--bundle", "full_admin", "--operator", "on-call", "--reason", "approved", "--confirm", "grant-bundle"},
		{"oidc", "show", "--id", "web"},
		{"oidc", "rotate-key", "--operator", "on-call", "--reason", "scheduled", "--confirm", "rotate-key"},
		{"show", "--id", "a"},
		{"create", "--email", "a@example.org", "--login", "a", "--display-name", "A", "--operator", "on-call", "--reason", "approved"},
		{"revoke", "--id", "a", "--operator", "on-call", "--reason", "cancelled"},
	} {
		var out, diagnostics bytes.Buffer
		err := run(context.Background(), args, lookup, &out, &diagnostics)
		if err == nil || err.Error() != "production requires --allow-production" {
			t.Fatalf("unexpected result: %v", err)
		}
		if diagnostics.String() != "APP_ENV=production\n" || out.Len() != 0 {
			t.Fatal("production refusal printed unexpected output")
		}
	}
}
