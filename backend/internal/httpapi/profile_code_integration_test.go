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

func TestAccountProfileVerifiedChanges(t *testing.T) {
	ctx := t.Context()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	const origin = "http://localhost:4100"
	const current, next = "learner@example.invalid", "new@example.invalid"
	cfg := config.Config{PublicOrigin: origin, MaxBodyBytes: 2048, SessionTTL: time.Hour, DependencyTimeout: time.Second,
		OTPKeyVersion: 1, OTPHMACKey: []byte("0123456789abcdef0123456789abcdef"), RateLimitHMACKey: []byte("fedcba9876543210fedcba9876543210")}
	messages := make(profileMail, 1)
	codes, err := emailcode.New(ctx, pool, cfg, messages, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer codes.Close()
	handler, err := NewAuthHandler(pool, codes, cfg)
	if err != nil {
		t.Fatal(err)
	}
	request := accountRequester(t, handler)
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
	issue := func(body, address string) (string, string) {
		t.Helper()
		data := request(http.MethodPost, accounthttp.ProfileCodePath, body, origin, cookie, http.StatusAccepted)
		var flow account.ProfileChallenge
		if json.Unmarshal(data, &flow) != nil || !flow.ExpiresAt.After(time.Now()) {
			t.Fatal("invalid challenge")
		}
		return flow.FlowID, messages.deliveredCode(t, pool, flow.FlowID, address)
	}
	expireCooldown := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE auth_rate_limits SET expires_at = clock_timestamp() - interval '1 second' WHERE scope = 'email_cooldown'`); err != nil {
			t.Fatal(err)
		}
	}
	const initial = `{"target":"current","version":1}`
	request(http.MethodPost, accounthttp.ProfileCodePath, initial, origin, nil, http.StatusUnauthorized)
	request(http.MethodPost, accounthttp.ProfileCodePath, initial, "https://other.invalid", cookie, http.StatusForbidden)
	for _, body := range []string{`{"target":"new","version":1}`, `{"target":"new","version":1,"new_email":"bad"}`,
		`{"target":"new","version":1,"new_email":"LEARNER@EXAMPLE.invalid"}`, `{"target":"current","version":1,"email":"other@example.invalid"}`,
		`{"target":"current","target":"new","version":1}`, `{"target":"current","version":1,"new_email":null}`} {
		request(http.MethodPost, accounthttp.ProfileCodePath, body, origin, cookie, http.StatusBadRequest)
	}
	change := account.ProfileUpdate{DisplayName: "Student", AvatarStyle: "forest", College: "信息学院", Major: "软件工程", ClassName: "2015级1班", Version: 1}
	put(change, cookie, http.StatusBadRequest)
	change.FlowID, change.Code = issue(initial, current)
	request(http.MethodPost, accounthttp.ProfileCodePath, initial, origin, cookie, http.StatusTooManyRequests)
	put(change, other, http.StatusBadRequest)
	invalid := change
	invalid.Major = "金融数学"
	put(invalid, cookie, http.StatusBadRequest)
	invalid = change
	for _, value := range []string{"2014级1班", "2015级5班", "2015级", "一班", "9999级1班"} {
		invalid.ClassName = value
		put(invalid, cookie, http.StatusBadRequest)
	}
	put(change, cookie, http.StatusOK)
	if saved := read(); saved.College != change.College || saved.Major != change.Major || saved.ClassName != change.ClassName || saved.Email != current || saved.Version != 2 {
		t.Fatal("student profile was not persisted")
	}
	request(http.MethodPost, accounthttp.ProfileCodePath, initial, origin, cookie, http.StatusConflict)
	change.Version, change.FlowID, change.Code = 2, "", ""
	change.Bio = "About me"
	put(change, cookie, http.StatusOK)
	before := read()
	change.Version, change.ClassName = 3, "2020级4班"
	put(change, cookie, http.StatusBadRequest)
	expireCooldown()
	ip := netip.MustParseAddr("192.0.2.123")
	pending, err := codes.Request(ctx, current, "", ip)
	if err != nil {
		t.Fatal(err)
	}
	pendingCode := messages.deliveredCode(t, pool, pending.FlowID, current)
	expireCooldown()
	address := strings.ToUpper(next)
	change.NewEmail = &address
	change.FlowID, change.Code = issue(`{"target":"current","version":3,"new_email":"new@example.invalid"}`, current)
	put(change, cookie, http.StatusBadRequest)
	change.NewFlowID, change.NewCode = issue(`{"target":"new","version":3,"new_email":"New@example.invalid"}`, next)
	wrong := change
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
	if saved := read(); saved.Email != next || saved.ClassName != change.ClassName || saved.Version != 4 || saved.Bio != change.Bio {
		t.Fatal("email and class were not changed together")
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
	clear := account.ProfileUpdate{DisplayName: "Student", AvatarStyle: "forest", Version: 4}
	put(clear, cookie, http.StatusBadRequest)
	expireCooldown()
	clear.FlowID, clear.Code = issue(`{"target":"current","version":4}`, next)
	put(clear, cookie, http.StatusOK)
	if saved := read(); saved.College != "" || saved.Major != "" || saved.ClassName != "" || saved.Email != next {
		t.Fatal("clearing academic information changed login details or left stale data")
	}
}
