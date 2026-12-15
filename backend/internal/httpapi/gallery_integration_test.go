//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGalleryLifecycle(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cfg := config.Config{PublicOrigin: "https://portal.example.test", Environment: "test", MaxBodyBytes: 8192, SessionTTL: time.Hour}
	api, err := NewAuthHandler(pool, nil, cfg)
	if err != nil {
		t.Fatal(err)
	}
	account := func(name string, member, reviewer bool) string {
		t.Helper()
		token, digest, err := session.NewToken()
		if err != nil {
			t.Fatal(err)
		}
		_, err = pool.Exec(ctx, `WITH u AS (INSERT INTO users(login_name,email,display_name)
 VALUES($1,$1::text||'@example.test',$1) RETURNING id),
 rights AS (INSERT INTO gallery.access(user_id,is_member,can_review) SELECT id,$2,$3 FROM u)
 INSERT INTO sessions(user_id,session_digest,expires_at) SELECT id,$4,now()+interval '1 hour' FROM u`, name, member, reviewer, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	author := account("author", true, false)
	guest := account("outsider", false, false)
	reviewer := account("reviewer", false, true)
	const projects = "/api/v1/gallery/projects"
	const mine = "/api/v1/gallery/mine"
	const reviews = "/api/v1/gallery/reviews"
	const body = `{"requestId":"cca16a13-f028-474d-b547-4743a569d8e7","project":{"name":"Campus","author":"Display","description":"Example","category":"web","tags":["Go"],"releaseDate":"2026-12-01","version":"1","thumbnail":"/vibe-thumbnails/demo.png","preview":{"source":"author","url":"https://example.test/"}}}`
	call := func(path, token, content string) *httptest.ResponseRecorder {
		method := http.MethodGet
		if content != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, path, strings.NewReader(content))
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "xca_session_dev", Value: token})
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", cfg.PublicOrigin)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		return w
	}
	check := func(path, token, content string, status int, part string) string {
		t.Helper()
		w := call(path, token, content)
		if w.Code != status || !strings.Contains(w.Body.String(), part) || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: expected %d with %q, got %d %s", path, status, part, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, tc := range []struct {
		origin string
		media  string
		status int
	}{
		{"", "application/json", 403},
		{"https://other.example.test", "application/json", 403},
		{cfg.PublicOrigin, "text/plain", 415},
	} {
		req := httptest.NewRequest(http.MethodPost, projects, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: "xca_session_dev", Value: author})
		req.Header.Set("Content-Type", tc.media)
		req.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("origin %q content type %q: got %d", tc.origin, tc.media, w.Code)
		}
	}
	check(projects, "", "", 200, "[]")
	check(mine, "", "", 401, "")
	check(mine+"?user=other", guest, "", 400, "")
	check(mine, author, body, 405, "")
	check(reviews+"?status=all", reviewer, "", 400, "")
	check(projects, "", body, 401, "")
	check(projects, guest, body, 403, "")
	check(reviews, author, "", 403, "")
	check(projects, author, body+"{}", 400, "")
	check(projects, author, strings.Replace(body, "https://example.test/", "javascript:alert(1)", 1), 400, "")
	check(projects, author, strings.Replace(body, "demo.png", "../other.png", 1), 400, "")
	check(projects, author, strings.Replace(body, `"name":`, `"status":"approved","name":`, 1), 400, "")
	check(projects, author, strings.Repeat(" ", 8193), 413, "")
	first := check(projects, author, body, 200, "id")
	if first != check(projects, author, body, 200, "id") {
		t.Fatal("retry created a new project")
	}
	check(projects, author, strings.Replace(body, "Campus", "Edited", 1), 409, "")
	check(projects, "", "", 200, "[]")
	check(mine, author, "", 200, "pending")
	check(mine, guest, "", 200, `"projects":[]`)
	check(reviews, reviewer, "", 200, "Campus")
	decision := func(receipt, value, reason string) string {
		var result struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal([]byte(receipt), &result); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"projectId":%q,"decision":%q,"reason":%q}`, result.ID, value, reason)
	}
	approve := decision(first, "approved", "")
	check(reviews, author, approve, 403, "")
	check(reviews, reviewer, decision(first, "rejected", " "), 400, "")
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- call(reviews, reviewer, approve).Code }()
	}
	a, b := <-codes, <-codes
	if !((a == 204 && b == 409) || (a == 409 && b == 204)) {
		t.Fatalf("concurrent reviews: %d %d", a, b)
	}
	check(reviews, reviewer, "", 200, "[]")
	public := check(projects, "", "", 200, "Campus")
	if strings.Contains(public, "reviewer") || strings.Contains(public, "author_id") {
		t.Fatal("private data exposed")
	}
	check(reviews, reviewer, decision(first, "withdrawn", "retired"), 204, "")
	check(projects, "", "", 200, "[]")
	second := check(projects, author, strings.Replace(body, "cca16", "dda16", 1), 200, "id")
	check(reviews, reviewer, decision(second, "rejected", "broken link"), 204, "")
	check(mine, author, "", 200, "broken link")
	check(mine, reviewer, "", 200, `"member":false,"canReview":true`)
	reviewerBody := strings.Replace(body, "Campus", "Reviewer project", 1)
	reviewerReceipt := check(projects, reviewer, reviewerBody, 200, "id")
	if reviewerReceipt != check(projects, reviewer, reviewerBody, 200, "id") {
		t.Fatal("reviewer retry created a new project")
	}
	check(mine, reviewer, "", 200, "pending")
	check(reviews, reviewer, "", 200, "Reviewer project")
	check(projects, "", "", 200, "[]")
	if _, err = pool.Exec(ctx, "DELETE FROM gallery.access"); err != nil {
		t.Fatal(err)
	}
	check(mine, author, "", 200, "retired")
	check(reviews, reviewer, "", 403, "")
	check(reviews, reviewer, approve, 403, "")
	check(projects, author, body, 403, "")
	check(projects, reviewer, reviewerBody, 403, "")
	check(projects, "", "", 200, "[]")
	if _, err = pool.Exec(ctx, "UPDATE users SET status='disabled' WHERE login_name='author'"); err != nil {
		t.Fatal(err)
	}
	check(mine, author, "", 401, "")
}
