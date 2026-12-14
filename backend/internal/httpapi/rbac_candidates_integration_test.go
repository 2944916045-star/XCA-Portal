//go:build integration

package httpapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"strings"
	"testing"
)

const candidatePath = "/api/v1/rbac/candidates"

func TestRBACCandidatesHTTPBoundsAndAccess(t *testing.T) {
	f := adminSetup(t)
	f.request(t, nil, "", "GET", candidatePath, "", "", 401)
	f.request(t, f.ordinary, "", "GET", candidatePath, "", "", 403)
	f.request(t, f.manager, f.managerID, "GET", candidatePath, "", "", 403)
	f.request(t, f.access, f.managerID, "GET", candidatePath, "", "", 401)
	f.request(t, f.access, f.accessID, "POST", candidatePath, "", adminOrigin, 405)
	f.request(t, f.access, f.accessID, "GET", candidatePath+"?role=membership_admin", "", "", 200)
	f.request(t, f.access, f.accessID, "GET", candidatePath+"?role=activity_admin", "", "", 200)
	for _, raw := range []string{"status=active", "role=access_admin", "role=unknown", "role=", "role=membership_admin&role=activity_admin", "user_id=" + f.ordinaryID, "limit=0", "limit=51", "cursor=invalid", "q=", "q=x&q=y", "q=%FF", "q=%00", "q=%20", "q=" + url.QueryEscape(strings.Repeat("界", 65))} {
		f.request(t, f.access, f.accessID, "GET", candidatePath+"?"+raw, "", "", 400)
	}
}

func TestRBACCandidatesHTTPMinimalProjectionAndPagination(t *testing.T) {
	f := adminSetup(t)
	_, err := f.pool.Exec(t.Context(), `WITH accounts AS (
		INSERT INTO users(id,email,login_name,display_name)
		SELECT ('00000000-0000-4000-8000-'||lpad(i::text,12,'0'))::uuid,
			'page'||i||'@example.invalid', 'page'||(27-i), 'Display '||i
		FROM generate_series(1,26) AS i RETURNING id)
		INSERT INTO memberships(user_id,status,joined_at) SELECT id,'active',now() FROM accounts`)
	if err != nil {
		t.Fatal(err)
	}
	id := func(i int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", i) }
	cursor := ""
	for _, span := range []struct{ start, end int }{{1, 25}, {26, 26}, {27, 26}} {
		body := f.request(t, f.access, f.accessID, "GET", candidatePath+"?q=PAGE"+cursor, "", "", 200)
		var page struct {
			Candidates []map[string]string `json:"candidates"`
			NextCursor json.RawMessage     `json:"next_cursor"`
		}
		decoder := json.NewDecoder(strings.NewReader(body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&page); err != nil {
			t.Fatal(err)
		}
		if page.Candidates == nil || len(page.Candidates) != span.end-span.start+1 {
			t.Fatalf("unexpected page: %s", body)
		}
		for index, got := range page.Candidates {
			i := span.start + index
			want := map[string]string{"user_id": id(i), "login_name": fmt.Sprintf("page%d", 27-i), "display_name": fmt.Sprintf("Display %d", i)}
			if !maps.Equal(got, want) {
				t.Fatalf("candidate %d: got %v, want %v", i, got, want)
			}
		}
		if span.end == 25 {
			if string(page.NextCursor) != fmt.Sprintf("%q", id(25)) {
				t.Fatalf("expected last delivered UUID as cursor; got %s", page.NextCursor)
			}
		} else if string(page.NextCursor) != "null" {
			t.Fatalf("expected a null terminal cursor; got %s", page.NextCursor)
		}
		cursor = "&limit=1&cursor=" + id(span.end)
	}
}
