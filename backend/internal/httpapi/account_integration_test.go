//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/accounthttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/jackc/pgx/v5/pgxpool"
)

func accountFixture(t *testing.T, pool *pgxpool.Pool, name string) (*http.Cookie, string) {
	t.Helper()
	ctx := context.Background()
	var id string
	if err := pool.QueryRow(ctx, `INSERT INTO users(email,login_name,display_name)
  VALUES ($1,$2,$3) RETURNING id`, name+"@example.invalid", name, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return accountSession(t, pool, id), id
}

func accountSession(t *testing.T, pool *pgxpool.Pool, id string) *http.Cookie {
	t.Helper()
	ctx := t.Context()
	token, digest, err := session.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := session.Insert(ctx, tx, digest, id, time.Hour, true); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: "xca_session_dev", Value: token}
}

type accountRequest func(method, path, body, origin string, cookie *http.Cookie, status int) []byte

func accountRequester(t *testing.T, handler http.Handler) accountRequest {
	t.Helper()
	ctx := t.Context()
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	routing, err := legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}

	return func(method, path, body, origin string, cookie *http.Cookie, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != status || rr.Header().Get("Cache-Control") != "no-store" || rr.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s %s: status=%d want=%d headers=%v body=%s", method, path, rr.Code, status, rr.Header(), rr.Body.String())
		}
		if (status == http.StatusAccepted || status == http.StatusTooManyRequests) && rr.Header().Get("Retry-After") == "" {
			t.Fatal("missing verification cooldown")
		}
		route, params, err := routing.FindRoute(req)
		if err != nil {
			t.Fatal(err)
		}
		input := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, Route: route, PathParams: params},
			Status:                 rr.Code, Header: rr.Header(), Body: io.NopCloser(bytes.NewReader(rr.Body.Bytes())),
		}
		if err := openapi3filter.ValidateResponse(ctx, input); err != nil {
			t.Fatal(err)
		}
		return rr.Body.Bytes()
	}
}

func TestAccountHTTPPrivacyAndOwnership(t *testing.T) {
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
	alice, aliceID := accountFixture(t, pool, "alice")
	bob, _ := accountFixture(t, pool, "bob")
	cfg := config.Config{PublicOrigin: "http://localhost:4100", MaxBodyBytes: 2048, SessionTTL: time.Hour, DependencyTimeout: time.Second}
	handler, err := NewAuthHandler(pool, nil, cfg)
	if err != nil {
		t.Fatal(err)
	}
	request := accountRequester(t, handler)
	for _, path := range []string{accounthttp.MePath, accounthttp.ProfilePath, accounthttp.MembershipPath} {
		request(http.MethodGet, path, "", "", nil, http.StatusUnauthorized)
	}
	me := request(http.MethodGet, accounthttp.MePath, "", "", alice, http.StatusOK)
	if !bytes.Contains(me, []byte(fmt.Sprintf(`"id":"%s"`, aliceID))) ||
		!bytes.Contains(me, []byte(`"authentication_method":"email_otp"`)) ||
		!bytes.Contains(me, []byte(`"membership":null`)) || !bytes.Contains(me, []byte(`"email":"alice@example.invalid"`)) ||
		bytes.Contains(me, []byte("bob@example.invalid")) {
		t.Fatalf("unexpected account payload: %s", me)
	}
	directory := request(http.MethodGet, accounthttp.DepartmentsPath, "", "", nil, http.StatusOK)
	var list struct{ Departments []struct{ Slug string } }
	if json.Unmarshal(directory, &list) != nil || len(list.Departments) != 4 {
		t.Fatalf("unexpected directory: %s", directory)
	}

	profile := `{"display_name":"Alice Portal","bio":"Hello","avatar_style":"forest","version":1,"college":"","major":"","class_name":""}`
	request(http.MethodPut, accounthttp.ProfilePath, profile, "", alice, http.StatusForbidden)
	request(http.MethodPut, accounthttp.ProfilePath, profile, cfg.PublicOrigin, nil, http.StatusUnauthorized)
	request(http.MethodPut, accounthttp.ProfilePath, strings.TrimSuffix(profile, "}")+`,"membership":"active"}`, cfg.PublicOrigin, alice, http.StatusBadRequest)
	request(http.MethodPut, accounthttp.ProfilePath, strings.Replace(profile, "forest", "external", 1), cfg.PublicOrigin, alice, http.StatusBadRequest)
	request(http.MethodGet, accounthttp.MePath, "", "https://other.example.invalid", alice, http.StatusForbidden)
	first := request(http.MethodPut, accounthttp.ProfilePath, profile, cfg.PublicOrigin, alice, http.StatusOK)
	if !bytes.Contains(first, []byte(`"version":2`)) {
		t.Fatalf("profile must advance revision: %s", first)
	}
	conflict := request(http.MethodPut, accounthttp.ProfilePath, profile, cfg.PublicOrigin, alice, http.StatusConflict)
	if !bytes.Contains(conflict, []byte(`"code":"profile_version_conflict"`)) {
		t.Fatalf("unexpected conflict response: %s", conflict)
	}
	actual := request(http.MethodGet, accounthttp.ProfilePath, "", "", bob, http.StatusOK)
	if !bytes.Contains(actual, []byte(`"version":1`)) || !bytes.Contains(actual, []byte(`"display_name":"bob"`)) || bytes.Contains(actual, []byte("Alice Portal")) {
		t.Fatalf("other account changed: %s", actual)
	}
	actual = request(http.MethodGet, accounthttp.MePath, "", "", alice, http.StatusOK)
	if !bytes.Contains(actual, []byte("Alice Portal")) || !bytes.Contains(actual, []byte(`"membership":null`)) {
		t.Fatalf("profile change did not preserve membership: %s", actual)
	}
	aliceDigest, _ := session.Digest(alice.Value)
	if _, err := pool.Exec(ctx, `UPDATE sessions SET revoked_at=clock_timestamp() WHERE session_digest=$1`, aliceDigest); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, accounthttp.ProfilePath, profile, cfg.PublicOrigin, alice, http.StatusUnauthorized)
}
