//go:build integration

package authorization_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func TestRBACCandidatesEligibilityAndLiteralSearch(t *testing.T) {
	f := setup(t)
	actor, token := f.user(t, "grantor", true)
	_, err := f.op("bootstrap", actor, "", "")
	check(t, err, nil)
	assigned, _ := f.user(t, "assigned", true)
	_, err = f.op("grant", assigned, "", az.MembershipAdmin)
	check(t, err, nil)
	disabled, _ := f.user(t, "disabled", true)
	_, err = f.op("disable-account", disabled, "", "")
	check(t, err, nil)
	members := account.New(f.db)
	for _, status := range []string{"none", "pending", "suspended", "left"} {
		id, _ := f.user(t, status, status == "suspended" || status == "left")
		if status != "none" {
			check(t, members.SetMembershipStatus(f.ctx, id, status), nil)
		}
	}
	former, _ := f.user(t, "name_member", true)
	old, err := f.op("grant", former, "", az.MembershipAdmin)
	check(t, err, nil)
	_, err = f.op("revoke", "", old.ID, "")
	check(t, err, nil)
	other, _ := f.user(t, "namexmember", true)
	_, err = f.op("grant", other, "", az.ActivityAdmin)
	check(t, err, nil)
	name := strings.Repeat("界", 64)
	_, err = f.db.Exec(f.ctx, `UPDATE users SET display_name=$2 WHERE id=$1`, other, name)
	check(t, err, nil)
	_, err = f.db.Exec(f.ctx, `UPDATE users SET display_name='50%\AI' WHERE id=$1`, former)
	check(t, err, nil)

	ids := []string{former, other}
	slices.Sort(ids)
	for _, row := range []struct {
		query string
		want  []string
	}{
		{"", ids}, {"NAME_", []string{former}}, {`%\a`, []string{former}},
		{name, []string{other}}, {strings.ToUpper(former), []string{former}}, {"example.invalid", nil},
	} {
		page, err := f.service.Candidates(f.ctx, token, az.CandidateFilter{Q: row.query, Limit: 50})
		check(t, err, nil)
		if page.Candidates == nil || page.NextCursor != nil || len(page.Candidates) != len(row.want) {
			t.Fatalf("query %q: page %+v; want %v", row.query, page, row.want)
		}
		for i, want := range row.want {
			if page.Candidates[i].UserID != want {
				t.Fatalf("query %q, index %d: got %s; want %s", row.query, i, page.Candidates[i].UserID, want)
			}
		}
	}
}
