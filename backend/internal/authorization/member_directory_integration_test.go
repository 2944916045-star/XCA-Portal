//go:build integration

package authorization_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

func (f fixture) memberPage(token string, filter az.MemberFilter) (az.MemberPage, error) {
	return az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (az.MemberPage, error) {
		return tx.Members(filter)
	})
}

func TestMemberDirectoryFiltersCurrentFactsAndSearchesLiterally(t *testing.T) {
	f := setup(t)
	_, token, _ := f.memberAdmin(t, "directory-manager")
	active, _ := f.user(t, "search_member", true)
	former, _ := f.user(t, "searchxmember", true)
	unaffiliated, _ := f.user(t, "new-account", false)
	pending, _ := f.user(t, "pending-account", false)
	members := account.New(f.db)
	check(t, members.SetMembershipStatus(f.ctx, pending, "pending"), nil)
	for _, id := range []string{active, former} {
		check(t, members.SetDepartmentAssignment(f.ctx, id, "ai", true), nil)
	}
	check(t, members.SetDepartmentAssignment(f.ctx, active, "hardware", true), nil)
	check(t, members.SetMembershipStatus(f.ctx, former, "left"), nil)
	check(t, members.SetMembershipStatus(f.ctx, active, "suspended"), nil)
	_, err := f.op("disable-account", unaffiliated, "", "")
	check(t, err, nil)
	name := strings.Repeat("界", 64)
	_, err = f.db.Exec(f.ctx, `UPDATE users SET display_name=$2 WHERE id=$1`, unaffiliated, name)
	check(t, err, nil)
	_, err = f.db.Exec(f.ctx, `UPDATE users SET display_name='Research 50%\AI' WHERE id=$1`, active)
	check(t, err, nil)
	for _, row := range []struct {
		filter az.MemberFilter
		id     string
	}{
		{az.MemberFilter{Department: "ai", AccountStatus: "active", Status: "suspended"}, active},
		{az.MemberFilter{Department: "ai", Status: "left"}, ""},
		{az.MemberFilter{Department: "hardware", Status: "pending"}, ""},
		{az.MemberFilter{Status: "pending"}, pending},
		{az.MemberFilter{Status: "left"}, former},
		{az.MemberFilter{Status: "none", AccountStatus: "disabled"}, unaffiliated},
		{az.MemberFilter{Q: strings.ToUpper(active)}, active},
		{az.MemberFilter{Q: "SEARCH_"}, active},
		{az.MemberFilter{Q: `%\a`}, active},
		{az.MemberFilter{Q: name}, unaffiliated},
		{az.MemberFilter{Q: "example.invalid"}, ""},
	} {
		row.filter.Limit = 50
		page, err := f.memberPage(token, row.filter)
		check(t, err, nil)
		if row.id == "" {
			if page.Members == nil || len(page.Members) != 0 || page.NextCursor != nil {
				t.Fatalf("%+v returned %+v; expected empty page", row.filter, page)
			}
			continue
		}
		if len(page.Members) != 1 || page.Members[0].UserID != row.id || page.NextCursor != nil {
			t.Fatalf("%+v returned %+v; expected only %s", row.filter, page, row.id)
		}
	}
}

func TestMemberDirectoryUUIDPaginationIgnoresNameChanges(t *testing.T) {
	f := setup(t)
	_, token, _ := f.memberAdmin(t, "manager")
	ids := make([]string, 0, 3)
	for _, name := range []string{"paged-c", "paged-a", "paged-b"} {
		id, _ := f.user(t, name, false)
		ids = append(ids, id)
	}
	slices.Sort(ids)
	filter := az.MemberFilter{Status: "none", Q: "paged-", Limit: 2}
	first, err := f.memberPage(token, filter)
	check(t, err, nil)
	if len(first.Members) != 2 || first.Members[0].UserID != ids[0] || first.Members[1].UserID != ids[1] ||
		first.NextCursor == nil || *first.NextCursor != ids[1] {
		t.Fatalf("unexpected first page %+v for %v", first, ids)
	}
	_, err = f.db.Exec(f.ctx, `UPDATE users SET login_name='renamed' WHERE id=$1`, ids[1])
	check(t, err, nil)
	filter.Cursor = *first.NextCursor
	second, err := f.memberPage(token, filter)
	check(t, err, nil)
	if len(second.Members) != 1 || second.Members[0].UserID != ids[2] || second.NextCursor != nil {
		t.Fatalf("unexpected continuation %+v", second)
	}
}

func TestMemberDirectoryRejectsMalformedFiltersAndPoisonsLease(t *testing.T) {
	f := setup(t)
	id, token, _ := f.memberAdmin(t, "manager")
	for _, filter := range []az.MemberFilter{
		{Limit: 0}, {Limit: -1}, {Limit: 51}, {Limit: 1, Status: "Active"},
		{Limit: 1, AccountStatus: "pending"}, {Limit: 1, Department: "missing"},
		{Limit: 1, Cursor: "broken"}, {Limit: 1, Q: strings.Repeat("界", 65)},
		{Limit: 1, Q: "a\x00b"}, {Limit: 1, Q: "\xff"},
	} {
		result, err := az.WithAuthorizedRead(f.ctx, f.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (string, error) {
			_, err := tx.Members(filter)
			check(t, err, az.ErrInvalid)
			_, err = tx.Member(id)
			check(t, err, az.ErrInvalid)
			return id, nil
		})
		check(t, err, az.ErrInvalid)
		if result != "" {
			t.Fatalf("malformed filter %+v allowed result %q", filter, result)
		}
	}
}
