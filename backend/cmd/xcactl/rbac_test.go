package main

import "testing"

func TestRBACCLIRequiresExplicitOperationAndAuditMetadata(t *testing.T) {
	id := "51230422-4382-4204-9233-40cb9ca78776"
	for _, args := range [][]string{
		{"recover", "--user-id", id, "--confirm", "recover"},
		{"recover", "--user-id", id, "--operator", "local-test", "--reason", "restore access", "--confirm", "bootstrap"},
		{"grant", "--user-id", id, "--role", "department_admin", "--operator", "local-test", "--reason", "fixture", "--confirm", "grant"},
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
