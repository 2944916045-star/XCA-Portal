//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/emailcode"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/accounthttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/mail"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type profileMail chan mail.Message

func (s profileMail) Send(ctx context.Context, msg mail.Message) error {
	select {
	case s <- msg:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s profileMail) deliveredCode(t *testing.T, pool *pgxpool.Pool, flow, address string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var msg mail.Message
	select {
	case msg = <-s:
	case <-ctx.Done():
		t.Fatal("missing email")
	}
	if msg.To != address {
		t.Fatal("verification sent to the wrong address")
	}
	for {
		var delivered bool
		if err := pool.QueryRow(ctx, `SELECT delivered_at IS NOT NULL FROM email_challenges WHERE flow_id=$1`, flow).Scan(&delivered); err != nil {
			t.Fatal(err)
		}
		if delivered {
			return msg.Code
		}
		time.Sleep(10 * time.Millisecond)
	}
}

const profileOrigin = "http://localhost:4100"

type profileCodeServer struct {
	pool     *pgxpool.Pool
	codes    *emailcode.Service
	messages profileMail
	request  accountRequest
}

func newProfileCodeServer(t *testing.T) profileCodeServer {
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
	cfg := config.Config{PublicOrigin: profileOrigin, MaxBodyBytes: 2048, SessionTTL: time.Hour, DependencyTimeout: time.Second,
		OTPKeyVersion: 1, OTPHMACKey: []byte("0123456789abcdef0123456789abcdef"), RateLimitHMACKey: []byte("fedcba9876543210fedcba9876543210")}
	messages := make(profileMail, 1)
	codes, err := emailcode.New(ctx, pool, cfg, messages, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(codes.Close)
	handler, err := NewAuthHandler(pool, codes, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return profileCodeServer{pool, codes, messages, accountRequester(t, handler)}
}

func (s profileCodeServer) issue(t *testing.T, cookie *http.Cookie, body, address string) (string, string) {
	t.Helper()
	data := s.request(http.MethodPost, accounthttp.ProfileCodePath, body, profileOrigin, cookie, http.StatusAccepted)
	var flow account.ProfileChallenge
	if json.Unmarshal(data, &flow) != nil || !flow.ExpiresAt.After(time.Now()) {
		t.Fatal("invalid challenge")
	}
	return flow.FlowID, s.messages.deliveredCode(t, s.pool, flow.FlowID, address)
}

func TestPendingMemberEmailChangeDoesNotCompleteSetup(t *testing.T) {
	s := newProfileCodeServer(t)
	ctx := t.Context()
	cookie, id := accountFixture(t, s.pool, "invited")
	svc := account.New(s.pool)
	if _, err := s.pool.Exec(ctx, `UPDATE users SET profile_setup_pending=true, display_name='Invitation label' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"pending", "active"} {
		if err := svc.SetMembershipStatus(ctx, id, status); err != nil {
			t.Fatal(err)
		}
	}
	next := "changed@example.invalid"
	change := account.ProfileUpdate{LoginName: "invited", AvatarStyle: "default", Version: 1, NewEmail: &next}
	change.FlowID, change.Code = s.issue(t, cookie, `{"target":"current","version":1,"new_email":"changed@example.invalid"}`, "invited@example.invalid")
	change.NewFlowID, change.NewCode = s.issue(t, cookie, `{"target":"new","version":1,"new_email":"changed@example.invalid"}`, next)
	data, err := json.Marshal(change)
	if err != nil {
		t.Fatal(err)
	}
	put := func(body string, status int) []byte {
		t.Helper()
		return s.request(http.MethodPut, accounthttp.ProfilePath, body, profileOrigin, cookie, status)
	}
	for _, field := range []string{`"login_name":"invited",`, `"real_name":"",`} {
		put(strings.Replace(string(data), field, "", 1), http.StatusBadRequest)
	}
	put(strings.Replace(string(data), `"invited"`, `"custom-login"`, 1), http.StatusBadRequest)
	var profile account.Profile
	if json.Unmarshal(put(string(data), http.StatusOK), &profile) != nil || profile.Email != next || profile.Version != 2 ||
		profile.LoginName != "invited" || profile.RealName != "" {
		t.Fatal("verified address change did not preserve the incomplete profile")
	}
	sessions := session.NewSessions(s.pool, time.Hour)
	identity, err := sessions.Get(ctx, cookie.Value)
	if err != nil || identity == nil || !identity.ProfileSetupRequired || identity.DisplayName != "Invitation label" {
		t.Fatal("email change completed setup or changed the public label")
	}
	const draft = `{"login_name":" Custom-Login ","real_name":"Private","bio":"","avatar_style":"default","college":"信息学院","major":"软件工程","class_name":"2015级1班","version":2}`
	put(strings.Replace(draft, "2015级1班", "", 1), http.StatusBadRequest)
	if json.Unmarshal(put(draft, http.StatusOK), &profile) != nil || profile.Email != next || profile.Version != 3 ||
		profile.LoginName != "custom-login" || profile.RealName != "Private" {
		t.Fatal("setup failed to save the new username and private name")
	}
	identity, err = sessions.Get(ctx, cookie.Value)
	if err != nil || identity == nil || identity.ProfileSetupRequired || identity.DisplayName != "custom-login" || identity.LoginName != "custom-login" {
		t.Fatal("setup failed to publish only the chosen username")
	}
}

func TestAccountProfileVerifiedChanges(t *testing.T) {
	ctx := t.Context()
	const current, next = "learner@example.invalid", "new@example.invalid"
	const origin = profileOrigin
	s := newProfileCodeServer(t)
	pool, codes, messages, request := s.pool, s.codes, s.messages, s.request
	cookie, id := accountFixture(t, pool, "learner")
	other := accountSession(t, pool, id)
	put := func(change account.ProfileUpdate, session *http.Cookie, status int) {
		t.Helper()
		data, err := json.Marshal(change)
		if err != nil {
			t.Fatal(err)
		}
		request(http.MethodPut, accounthttp.ProfilePath, string(data), origin, session, status)
	}
	read := func() account.Profile {
		t.Helper()
		var me account.Me
		data := request(http.MethodGet, accounthttp.MePath, "", "", other, http.StatusOK)
		if json.Unmarshal(data, &me) != nil || me.Account.ID != id || me.Membership != nil {
			t.Fatal("profile changes must preserve account identity and membership")
		}
		return me.Profile
	}
	expireCooldown := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE auth_rate_limits SET expires_at = clock_timestamp() - interval '1 second' WHERE scope = 'email_cooldown'`); err != nil {
			t.Fatal(err)
		}
	}
	const initial = `{"target":"current","version":1,"new_email":"new@example.invalid"}`
	request(http.MethodPost, accounthttp.ProfileCodePath, initial, origin, nil, http.StatusUnauthorized)
	request(http.MethodPost, accounthttp.ProfileCodePath, initial, "https://other.invalid", cookie, http.StatusForbidden)
	for _, body := range []string{`{"target":"current","version":1}`, `{"target":"new","version":1}`,
		`{"target":"new","version":1,"new_email":"bad"}`,
		`{"target":"new","version":1,"new_email":"LEARNER@EXAMPLE.invalid"}`, `{"target":"current","version":1,"email":"other@example.invalid"}`,
		`{"target":"current","target":"new","version":1}`, `{"target":"current","version":1,"new_email":null}`} {
		request(http.MethodPost, accounthttp.ProfileCodePath, body, origin, cookie, http.StatusBadRequest)
	}
	change := account.ProfileUpdate{LoginName: "learner", RealName: "Student", AvatarStyle: "forest", College: "信息学院", Major: "软件工程", ClassName: "2015级1班", Version: 1}
	invalid := change
	invalid.FlowID, invalid.Code = strings.Repeat("a", 32), "123456"
	put(invalid, cookie, http.StatusBadRequest)
	invalid = change
	invalid.Major = "金融数学"
	put(invalid, cookie, http.StatusBadRequest)
	invalid = change
	for _, value := range []string{"", "2014级1班", "2015级5班", "2015级", "1班", "一班", "9999级1班"} {
		invalid.ClassName = value
		put(invalid, cookie, http.StatusBadRequest)
	}
	put(change, cookie, http.StatusOK)
	if saved := read(); saved.College != change.College || saved.Major != change.Major || saved.ClassName != change.ClassName || saved.Email != current || saved.Version != 2 {
		t.Fatal("student profile was not persisted")
	}
	request(http.MethodPost, accounthttp.ProfileCodePath, initial, origin, cookie, http.StatusConflict)
	change.Version, change.ClassName, change.LoginName = 2, "2020级4班", "new-learner"
	change.Bio = "About me"
	put(change, cookie, http.StatusOK)
	before := read()
	if before.LoginName != change.LoginName || before.RealName != change.RealName || before.ClassName != change.ClassName || before.Email != current || before.Version != 3 {
		t.Fatal("username and class edits must not change the login email")
	}
	change.Version = before.Version
	ip := netip.MustParseAddr("192.0.2.123")
	pending, err := codes.Request(ctx, current, "", ip)
	if err != nil {
		t.Fatal(err)
	}
	pendingCode := messages.deliveredCode(t, pool, pending.FlowID, current)
	expireCooldown()
	address := strings.ToUpper(next)
	change.NewEmail = &address
	put(change, cookie, http.StatusBadRequest)
	const verifyCurrent = `{"target":"current","version":3,"new_email":"new@example.invalid"}`
	change.FlowID, change.Code = s.issue(t, cookie, verifyCurrent, current)
	request(http.MethodPost, accounthttp.ProfileCodePath, verifyCurrent, origin, cookie, http.StatusTooManyRequests)
	put(change, cookie, http.StatusBadRequest)
	change.NewFlowID, change.NewCode = s.issue(t, cookie, `{"target":"new","version":3,"new_email":"New@example.invalid"}`, next)
	put(change, other, http.StatusBadRequest)
	wrong := change
	wrong.FlowID, wrong.Code = "", ""
	put(wrong, cookie, http.StatusBadRequest)
	wrong = change
	wrong.ClassName = ""
	put(wrong, cookie, http.StatusBadRequest)
	wrong = change
	wrong.LoginName = "another-login"
	put(wrong, cookie, http.StatusBadRequest)
	wrong = change
	wrong.RealName = "another name"
	put(wrong, cookie, http.StatusBadRequest)
	wrong = change
	wrong.College, wrong.Major = "法学院", "法学"
	put(wrong, cookie, http.StatusBadRequest)
	wrong = change
	retarget := "retarget@example.invalid"
	wrong.NewEmail = &retarget
	put(wrong, cookie, http.StatusBadRequest)
	wrong = change
	wrong.NewCode = string('0'+(change.NewCode[0]-'0'+1)%10) + change.NewCode[1:]
	put(wrong, cookie, http.StatusBadRequest)
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT attempts FROM email_challenges WHERE flow_id=$1 AND used_at IS NULL`, change.NewFlowID).Scan(&attempts); err != nil || attempts != 1 || read() != before {
		t.Fatal("failed verification must count the wrong code without publishing any changes")
	}
	put(change, cookie, http.StatusOK)
	put(change, cookie, http.StatusConflict)
	if saved := read(); saved.Email != next || saved.LoginName != change.LoginName || saved.RealName != change.RealName ||
		saved.ClassName != change.ClassName || saved.Version != 4 || saved.Bio != change.Bio {
		t.Fatal("email change must preserve saved profile fields")
	}
	finish := func(_ context.Context, _ pgx.Tx, identity auth.Identity) error {
		if identity.UserID != id {
			t.Fatal("email login resolved to the wrong account")
		}
		return nil
	}
	if err := codes.WithVerifiedChallenge(ctx, pending.FlowID, pendingCode, finish); !errors.Is(err, emailcode.ErrInvalidCode) {
		t.Fatal("a pending sign-in for the previous email remained valid")
	}
	expireCooldown()
	login, err := codes.Request(ctx, next, "", ip)
	if err != nil {
		t.Fatal(err)
	}
	if err := codes.WithVerifiedChallenge(ctx, login.FlowID, messages.deliveredCode(t, pool, login.FlowID, next), finish); err != nil {
		t.Fatal("new address cannot sign in", err)
	}
	clear := account.ProfileUpdate{LoginName: change.LoginName, RealName: change.RealName, AvatarStyle: "forest", Version: 4}
	put(clear, cookie, http.StatusBadRequest)
	clear.ClassName = change.ClassName
	put(clear, cookie, http.StatusBadRequest)
	if saved := read(); saved.College != change.College || saved.Major != change.Major || saved.ClassName != change.ClassName || saved.Email != next || saved.Version != 4 {
		t.Fatal("an incomplete academic edit changed the saved profile")
	}
}
