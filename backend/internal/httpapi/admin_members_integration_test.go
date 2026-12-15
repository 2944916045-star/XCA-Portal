//go:build integration

package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/jackc/pgx/v5/pgxpool"
)

const adminOrigin = "http://localhost:4100"

type adminFixture struct {
	pool                            *pgxpool.Pool
	h                               http.Handler
	routes                          routers.Router
	manager, access, ordinary       *http.Cookie
	managerID, accessID, ordinaryID string
}

func adminSetup(t *testing.T) adminFixture {
	t.Helper()
	ctx := t.Context()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	f := adminFixture{pool: pool}
	f.manager, f.managerID = f.activeMember(t, "member-manager")
	f.access, f.accessID = accountFixture(t, pool, "access-manager")
	f.ordinary, f.ordinaryID = accountFixture(t, pool, "applicant")
	roles := az.New(pool)
	for _, op := range []az.Operation{{Action: "bootstrap", UserID: f.accessID}, {Action: "grant", UserID: f.managerID, Role: az.MembershipAdmin}} {
		op.Operator = "test"
		op.Reason = "integration fixture"
		if _, err := roles.Operate(ctx, op); err != nil {
			t.Fatal(err)
		}
	}
	f.h, err = NewAuthHandler(pool, nil, config.Config{Environment: "test", PublicOrigin: adminOrigin, DependencyTimeout: time.Second, SessionTTL: time.Hour, MaxBodyBytes: 2048, RateLimitHMACKey: make([]byte, 32), Passkeys: config.PasskeyConfig{Enabled: true, RPID: "localhost", RPName: "D4 test", RecentOTP: time.Minute}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	f.routes, err = legacy.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f adminFixture) activeMember(t *testing.T, name string) (*http.Cookie, string) {
	t.Helper()
	cookie, id := accountFixture(t, f.pool, name)
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO memberships(user_id,status,joined_at) VALUES($1,'active',now())`, id); err != nil {
		t.Fatal(err)
	}
	return cookie, id
}

func (f adminFixture) activityAdmin(t *testing.T) *http.Cookie {
	t.Helper()
	cookie, id := f.activeMember(t, "activity-manager")
	if _, err := az.New(f.pool).Operate(t.Context(), az.Operation{
		Action: "grant", UserID: id, Role: az.ActivityAdmin, Operator: "test", Reason: "activity management",
	}); err != nil {
		t.Fatal(err)
	}
	return cookie
}

func (f adminFixture) request(t *testing.T, cookie *http.Cookie, subject, method, path, body, origin string, want int) string {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if subject != "" {
		r.Header.Set("X-XCA-Expected-User", subject)
	}
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s: %d want %d, cache=%q", method, path, w.Code, want, w.Header().Get("Cache-Control"))
	}
	if want == http.StatusMethodNotAllowed {
		r = r.Clone(r.Context())
		r.Method, _, _ = strings.Cut(w.Header().Get("Allow"), ", ")
		if r.Method == "" || r.Method == method {
			t.Fatalf("invalid Allow header for rejected method %s", method)
		}
	}
	route, params, err := f.routes.FindRoute(r)
	if err != nil {
		t.Fatal(err)
	}
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: r, Route: route, PathParams: params},
		Status:                 w.Code, Header: w.Header(), Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	if err := openapi3filter.ValidateResponse(t.Context(), input); err != nil {
		if w.Code == http.StatusCreated {
			t.Fatalf("invalid creation response, details withheld: %T", err)
		}
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return w.Body.String()
}

func TestMemberAdminHTTP(t *testing.T) {
	f := adminSetup(t)
	const dir = "/api/v1/admin/members"
	target := dir + "/" + f.ordinaryID
	f.request(t, nil, "", "GET", dir, "", "", 401)
	f.request(t, f.ordinary, f.ordinaryID, "GET", target, "", "", 403)
	f.request(t, f.activityAdmin(t), "", "GET", dir, "", "", 403)
	f.request(t, f.access, f.accessID, "GET", dir, "", "", 200)
	f.request(t, f.manager, f.ordinaryID, "GET", target, "", "", 401)
	body := f.request(t, f.manager, f.managerID, "GET", dir+"?status=none&q=applicant&limit=1", "", "", 200)
	if !strings.Contains(body, f.ordinaryID) || strings.Contains(body, "@") || strings.Contains(body, "session") {
		t.Fatal("directory did not minimize and filter fields")
	}
	f.request(t, f.manager, "", "GET", dir+"?status=active&status=left", "", "", 400)
	step := `{"method":"email_otp","target":{"status":"pending","version":0,"reason":"application"}}`
	f.request(t, f.manager, "", "POST", target+"/step-up/options", step, "https://untrusted.invalid", 403)
	f.request(t, f.manager, "", "POST", dir+"/"+f.managerID+"/step-up/options", step, adminOrigin, 403)
	f.request(t, f.manager, "", "POST", target+"/step-up/options", strings.Replace(step, "pending", "active", 1), adminOrigin, 409)
	body = f.request(t, f.manager, f.managerID, "POST", target+"/step-up/options", step, adminOrigin, 200)
	var proof struct {
		ID string `json:"step_up_id"`
	}
	if err := json.Unmarshal([]byte(body), &proof); err != nil || proof.ID == "" {
		t.Fatal("missing bound OTP proof")
	}
	write := fmt.Sprintf(`{"reason":"application","status":"pending","version":0,"step_up_id":%q}`, proof.ID)
	f.request(t, f.manager, "", "PUT", target+"/status", strings.Replace(write, `"status"`, `"granted_by":"other","status"`, 1), adminOrigin, 400)
	f.request(t, f.manager, "", "PUT", target+"/status", write, adminOrigin, 204)
	f.request(t, f.manager, "", "PUT", target+"/status", write, adminOrigin, 409)
	body = f.request(t, f.manager, "", "GET", target, "", "", 200)
	if !strings.Contains(body, `"membership_status":"pending"`) || !strings.Contains(body, `"version":1`) {
		t.Fatalf("unexpected detail: %s", body)
	}
	f.request(t, f.manager, "", "PUT", target+"/departments", `{"reason":"assignment","departments":["ai"],"version":1}`, adminOrigin, 409)
}

func TestMemberHTTPProtectsLastGlobalAdministrator(t *testing.T) {
	f := adminSetup(t)
	path := "/api/v1/admin/members/" + f.accessID
	change := func(status string, want int) {
		t.Helper()
		target := fmt.Sprintf(`{"status":%q,"version":2,"reason":"Membership review"}`, status)
		body := f.request(t, f.manager, f.managerID, "POST", path+"/step-up/options",
			`{"method":"email_otp","target":`+target+`}`, adminOrigin, 200)
		var proof struct {
			ID string `json:"step_up_id"`
		}
		if json.Unmarshal([]byte(body), &proof) != nil || proof.ID == "" {
			t.Fatal("missing membership status proof")
		}
		write := strings.TrimSuffix(target, "}") + `,"step_up_id":"` + proof.ID + `"}`
		result := f.request(t, f.manager, f.managerID, "PUT", path+"/status", write, adminOrigin, want)
		if want == 409 && !strings.Contains(result, `"code":"assignment_conflict"`) {
			t.Fatal("last administrator guard must return a generic assignment conflict")
		}
	}
	change("suspended", 409)
	change("left", 409)
	body := f.request(t, f.manager, f.managerID, "GET", path, "", "", 200)
	var detail az.MemberSummary
	if json.Unmarshal([]byte(body), &detail) != nil || detail.MembershipStatus != "active" || detail.Version != 2 {
		t.Fatal("a blocked transition changed the bootstrapped membership")
	}
	f.request(t, f.access, f.accessID, "GET", "/api/v1/rbac/roles", "", "", 200)
	if _, err := az.New(f.pool).GrantBundle(t.Context(), az.Operation{
		Action: "grant-bundle", Bundle: "full_admin", UserID: f.managerID, Operator: "test", Reason: "approved successor",
	}); err != nil {
		t.Fatal(err)
	}
	change("suspended", 204)
	f.request(t, f.access, f.accessID, "GET", "/api/v1/rbac/roles", "", "", 403)
	f.request(t, f.access, f.accessID, "GET", path, "", "", 403)
	f.request(t, f.manager, f.managerID, "GET", "/api/v1/rbac/roles", "", "", 200)
}
