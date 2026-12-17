//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/accounthttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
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
	var summary struct {
		Account map[string]json.RawMessage `json:"account"`
		Profile map[string]json.RawMessage `json:"profile"`
	}
	if json.Unmarshal(me, &summary) != nil || summary.Account["login_name"] != nil || summary.Account["real_name"] != nil ||
		string(summary.Profile["login_name"]) != `"alice"` || string(summary.Profile["real_name"]) != `""` || bytes.Contains(me, []byte(`"display_name"`)) {
		t.Fatalf("unexpected self profile identity: %s", me)
	}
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

	profile := `{"login_name":"alice","real_name":"Alice Portal","bio":"Hello","avatar_style":"forest","version":1,"college":"法学院","major":"法学","class_name":"2015级1班"}`
	request(http.MethodPut, accounthttp.ProfilePath, strings.Replace(profile, `"法学院"`, `""`, 1), cfg.PublicOrigin, alice, http.StatusBadRequest)
	request(http.MethodPut, accounthttp.ProfilePath, strings.Replace(profile, `"法学"`, `""`, 1), cfg.PublicOrigin, alice, http.StatusBadRequest)
	request(http.MethodPut, accounthttp.ProfilePath, strings.Replace(profile, "2015级1班", "", 1), cfg.PublicOrigin, alice, http.StatusBadRequest)
	request(http.MethodPut, accounthttp.ProfilePath, profile, "", alice, http.StatusForbidden)
	request(http.MethodPut, accounthttp.ProfilePath, profile, cfg.PublicOrigin, nil, http.StatusUnauthorized)
	request(http.MethodPut, accounthttp.ProfilePath, strings.TrimSuffix(profile, "}")+`,"membership":"active"}`, cfg.PublicOrigin, alice, http.StatusBadRequest)
	request(http.MethodPut, accounthttp.ProfilePath, strings.Replace(profile, "forest", "external", 1), cfg.PublicOrigin, alice, http.StatusBadRequest)
	request(http.MethodGet, accounthttp.MePath, "", "https://other.example.invalid", alice, http.StatusForbidden)
	taken := strings.Replace(profile, `"alice"`, `" BOB "`, 1)
	conflict := request(http.MethodPut, accounthttp.ProfilePath, taken, cfg.PublicOrigin, alice, http.StatusConflict)
	if !bytes.Contains(conflict, []byte(`"code":"login_name_unavailable"`)) {
		t.Fatalf("unexpected login conflict response: %s", conflict)
	}
	first := request(http.MethodPut, accounthttp.ProfilePath, profile, cfg.PublicOrigin, alice, http.StatusOK)
	if !bytes.Contains(first, []byte(`"version":2`)) || !bytes.Contains(first, []byte(`"real_name":"Alice Portal"`)) ||
		!bytes.Contains(first, []byte(`"login_name":"alice"`)) || bytes.Contains(first, []byte(`"display_name"`)) {
		t.Fatalf("unexpected saved profile: %s", first)
	}
	conflict = request(http.MethodPut, accounthttp.ProfilePath, taken, cfg.PublicOrigin, alice, http.StatusConflict)
	if !bytes.Contains(conflict, []byte(`"code":"profile_version_conflict"`)) {
		t.Fatalf("unexpected conflict response: %s", conflict)
	}
	actual := request(http.MethodGet, accounthttp.ProfilePath, "", "", bob, http.StatusOK)
	if !bytes.Contains(actual, []byte(`"version":1`)) || !bytes.Contains(actual, []byte(`"login_name":"bob"`)) ||
		!bytes.Contains(actual, []byte(`"real_name":""`)) || bytes.Contains(actual, []byte(`"display_name"`)) || bytes.Contains(actual, []byte("Alice Portal")) {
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

func TestProfileLoginWaitsForInvitationReservation(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cookie, _ := accountFixture(t, pool, "owner")
	svc := account.New(pool)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	invite, _, err := invitation.CreateInTx(ctx, tx, invitation.CreateInput{
		Email: "invited@example.invalid", LoginName: "reserved", DisplayName: "Invitation", TTL: time.Hour,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	change := account.ProfileUpdate{Version: 1, LoginName: " RESERVED ", AvatarStyle: "default", College: "法学院", Major: "法学", ClassName: "2015级1班"}
	done := make(chan error, 1)
	go func() {
		_, err := svc.UpdateProfile(ctx, cookie.Value, change)
		done <- err
	}()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		var waiting bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks WHERE NOT granted
			AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("profile rename bypassed the uncommitted reservation: %v", err)
		case <-tick.C:
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, account.ErrLoginNameUnavailable) {
		t.Fatalf("profile rename ignored the winning invitation: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE invitations SET created_at = now() - interval '2 hours',
		expires_at = now() - interval '1 hour' WHERE id = $1`, invite.ID); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.UpdateProfile(ctx, cookie.Value, change)
	if err != nil || saved.LoginName != "reserved" || saved.Version != 2 {
		t.Fatalf("expired invitation prevented a rename: %+v, %v", saved, err)
	}
}
