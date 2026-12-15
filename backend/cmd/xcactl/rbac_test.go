package main

import "testing"

func TestRBACCLIRequiresExplicitOperationAndAuditMetadata(t *testing.T) {
	id := "51230422-4382-4204-9233-40cb9ca78776"
	for _, args := range [][]string{
		{"recover", "--user-id", id, "--confirm", "recover"},
		{"recover", "--user-id", id, "--operator", "local-test", "--reason", "restore access", "--confirm", "bootstrap"},
		{"grant", "--user-id", id, "--role", "department_admin", "--operator", "local-test", "--reason", "fixture", "--confirm", "grant"},
		{"grant", "--user-id", id, "--role", "access_admin", "--operator", "local-test", "--reason", "fixture", "--confirm", "grant"},
		{"grant", "--user-id", id, "--role", "access_admin", "--role", "activity_admin", "--operator", "local-test", "--reason", "fixture", "--confirm", "grant"},
	} {
		if _, _, err := parseRBAC(args); err == nil {
			t.Errorf("accepted unsupported or unconfirmed action: %v", args)
		}
	}
	op, production, err := parseRBAC([]string{"recover", "--user-id", id, "--operator", "local-test", "--reason", "restore access", "--confirm", "recover"})
	if err != nil || production || op.UserID != id || op.Operator != "local-test" {
		t.Fatalf("valid recovery parsed incorrectly: %v %t %v", op, production, err)
	}
}

func TestRBACBundleCLI(t *testing.T) {
	id := "51230422-4382-4204-9233-40cb9ca78776"
	base := []string{"--user-id", id, "--operator", "local-test", "--reason", "approved bundle", "--confirm", "grant-bundle"}
	for _, name := range []string{"full_admin", "operations_admin"} {
		args := append([]string{"grant-bundle", "--bundle", name, "--allow-production"}, base...)
		op, allow, err := parseRBAC(args)
		if err != nil || !allow || op.Bundle != name || op.Role != "" {
			t.Fatalf("invalid parse: %v %t %v", op, allow, err)
		}
	}
	for _, extra := range [][]string{
		{"--bundle", "unknown"},
		{"--bundle", "operations_admin", "--bundle", "full_admin"},
		{"--bundle", "full_admin", "--role", "access_admin"},
		{"--bundle", "full_admin", "--confirm", "grant"},
	} {
		args := append(append([]string{"grant-bundle"}, base...), extra...)
		if _, _, err := parseRBAC(args); err == nil {
			t.Fatalf("accepted invalid bundle arguments: %v", args)
		}
	}
}
