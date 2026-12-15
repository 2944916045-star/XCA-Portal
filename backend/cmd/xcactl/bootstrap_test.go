package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRBACBootstrapGuards(t *testing.T) {
	const id = "51230422-4382-4204-9233-40cb9ca78776"
	base := []string{"bootstrap", "--user-id", id, "--operator", "on-call", "--reason", "approved", "--confirm", "bootstrap"}
	for _, args := range [][]string{
		nil, {"recover"}, base[:7], append(base[:7:7], "--confirm", "grant"),
		{"bootstrap", "--user-id", "invalid", "--operator", "on-call", "--reason", "approved", "--confirm", "bootstrap"},
		{"bootstrap", "--user-id", id, "--reason", "approved", "--confirm", "bootstrap"},
		{"bootstrap", "--user-id", id, "--operator", "on-call", "--confirm", "bootstrap"},
		{"bootstrap", "--user-id", id, "--operator", "private@example.invalid", "--reason", "approved", "--confirm", "bootstrap"},
		{"bootstrap", "--user-id", id, "--operator", "on-call", "--reason", "token=private", "--confirm", "bootstrap"},
		append(base, "--role", "membership_admin"), append(base, "--assignment-id", id),
		append(base, "--user-id", id), append(base, "--confirm", "bootstrap"), append(base, "--operator", "other"),
		append(base, "--reason", "other"), append(base, "--allow-production=false", "--allow-production"),
		append(base, "--allow-production=maybe"), append(base, "extra"),
	} {
		if _, _, err := parseRBAC(args); err == nil || strings.Contains(err.Error(), "private") {
			t.Error("unsafe or ambiguous bootstrap accepted or private input disclosed")
		}
	}
	for _, flag := range []string{"", "--allow-production=false", "--allow-production"} {
		args := base
		if flag != "" {
			args = append(args, flag)
		}
		op, allow, err := parseRBAC(args)
		if err != nil || op.UserID != id || allow != (flag == "--allow-production") {
			t.Fatalf("rbac bootstrap with %q: allow=%t err=%v", flag, allow, err)
		}
	}
	var out, diagnostics bytes.Buffer
	if err := run(t.Context(), append([]string{"membership"}, base...), nil, &out, &diagnostics); err == nil {
		t.Fatal("obsolete independent membership bootstrap was accepted")
	}
	for _, action := range []string{"bootstrap", "recover", "disable-account"} {
		args := []string{"rbac", action, "--user-id", id, "--operator", "on-call", "--reason", "approved", "--confirm", action, "--allow-production"}
		err := run(t.Context(), args, func(string) (string, bool) { return "", false }, &out, &diagnostics)
		if err == nil || !strings.Contains(err.Error(), "explicit APP_ENV") || out.Len() != 0 || diagnostics.Len() != 0 {
			t.Fatalf("rbac %s silently defaulted to development", action)
		}
	}
}

func TestRBACBootstrapHelp(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"rbac", "-h"}, {"rbac", "bootstrap", "--help"}, {"rbac", "recover", "--help"}} {
		var out, diagnostics bytes.Buffer
		if err := run(t.Context(), args, nil, &out, &diagnostics); err != nil || diagnostics.Len() != 0 {
			t.Fatalf("%v failed: %v", args, err)
		}
		for _, term := range []string{"rbac bootstrap", "rbac recover", "--user-id", "--operator", "--reason", "--confirm bootstrap", "--confirm recover", "--allow-production", "access_admin", "rbac grant"} {
			if !strings.Contains(out.String(), term) {
				t.Errorf("%v missing %q", args, term)
			}
		}
	}
}
