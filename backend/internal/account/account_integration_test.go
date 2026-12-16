//go:build integration

package account

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fixture struct {
	pool *pgxpool.Pool
	svc  *Service
}

func setup(t *testing.T) fixture {
	t.Helper()
	dsn := testdb.New(t)
	checkErr(t, migrations.Up(dsn), nil)
	pool, err := pgxpool.New(t.Context(), dsn)
	checkErr(t, err, nil)
	t.Cleanup(pool.Close)
	return fixture{pool, New(pool)}
}

func checkErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("error=%v, want %v", got, want)
	}
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.pool.Exec(t.Context(), sql, args...)
	checkErr(t, err, nil)
}

func (f fixture) user(t *testing.T, login string) string {
	t.Helper()
	var id string
	err := f.pool.QueryRow(t.Context(), `INSERT INTO users (email, login_name, display_name) VALUES
		($1, $2, $2) RETURNING id::text`, login+"@example.invalid", login).Scan(&id)
	checkErr(t, err, nil)
	return id
}

func (f fixture) issueSession(t *testing.T, id, method string) string {
	t.Helper()
	token, digest, err := session.NewToken()
	checkErr(t, err, nil)
	if method == "unknown" {
		f.exec(t, `INSERT INTO sessions (session_digest, user_id, expires_at) VALUES ($1, $2, clock_timestamp() + interval '1 hour')`, digest[:], id)
		return token
	}
	checkErr(t, pgx.BeginFunc(t.Context(), f.pool, func(tx pgx.Tx) error {
		return session.Insert(t.Context(), tx, digest, id, time.Hour, method == "email_otp")
	}), nil)
	return token
}

func TestAccountPrivacyDefaultsAndSessionMethod(t *testing.T) {
	f := setup(t)
	id := f.user(t, "reader")
	for _, method := range []string{"unknown", "email_otp", "passkey"} {
		token := f.issueSession(t, id, method)
		data, err := f.svc.Me(t.Context(), token)
		checkErr(t, err, nil)
		if data.Account.ID != id || data.Account.AuthenticationMethod != method ||
			data.Profile.LoginName != "reader" || data.Profile.RealName != "" || data.Profile.Bio != "" || data.Profile.AvatarStyle != "default" ||
			data.Profile.Version != 1 || data.Profile.UpdatedAt.IsZero() || data.Membership != nil {
			t.Fatalf("unexpected account summary: %+v", data)
		}
		body, err := json.Marshal(data)
		checkErr(t, err, nil)
		if data.Profile.Email != "reader@example.invalid" || data.Profile.College != "" || data.Profile.Major != "" || data.Profile.ClassName != "" ||
			strings.Count(string(body), `"email":`) != 1 || strings.Contains(string(body), "student_id") || strings.Contains(string(body), "session_digest") {
			t.Fatalf("unexpected personal fields: %s", body)
		}
	}
	departments, err := f.svc.Departments(t.Context())
	checkErr(t, err, nil)
	if len(departments) != 4 || departments[0].Slug != "ai" || departments[1].Slug != "hardware" ||
		departments[2].Slug != "networks" || departments[3].Slug != "events" {
		t.Fatalf("unexpected department catalog: %+v", departments)
	}
}

func TestProfileReplaceRespectsSessionAndOwnership(t *testing.T) {
	f := setup(t)
	id := f.user(t, "profile-owner")
	active := f.issueSession(t, id, "email_otp")
	revoked := f.issueSession(t, id, "passkey")
	otherID := f.user(t, "profile-other")
	other := f.issueSession(t, otherID, "passkey")
	f.exec(t, `UPDATE users SET display_name = 'Original label' WHERE id = $1`, id)
	first := ProfileUpdate{Version: 1, LoginName: " PROFILE-Owner ", RealName: "新名字", Bio: "第一行\n第二行", AvatarStyle: "forest",
		College: "信息学院", Major: "软件工程", ClassName: "2015级1班"}
	changed, err := f.svc.UpdateProfile(t.Context(), active, first)
	checkErr(t, err, nil)
	if changed.Version != 2 || changed.LoginName != "profile-owner" || changed.RealName != first.RealName || changed.Bio != first.Bio || changed.AvatarStyle != first.AvatarStyle {
		t.Fatalf("update did not round-trip: %+v", changed)
	}
	sessions := session.NewSessions(f.pool, time.Hour)
	identity, err := sessions.Get(t.Context(), active)
	checkErr(t, err, nil)
	if identity == nil || identity.DisplayName != "Original label" || identity.LoginName != "profile-owner" {
		t.Fatal("a private name edit replaced the public identity")
	}
	second, err := f.svc.UpdateProfile(t.Context(), active, ProfileUpdate{Version: changed.Version, LoginName: " Renamed_1 ", RealName: "再改名", AvatarStyle: "default",
		College: first.College, Major: first.Major, ClassName: first.ClassName})
	checkErr(t, err, nil)
	if second.Version != 3 || second.LoginName != "renamed_1" || second.RealName != "再改名" || second.Bio != "" || second.UpdatedAt.Before(changed.UpdatedAt) {
		t.Fatalf("replacement did not rename the account and clear bio: %+v", second)
	}
	identity, err = sessions.Get(t.Context(), revoked)
	checkErr(t, err, nil)
	if identity == nil || identity.UserID != id || identity.LoginName != "renamed_1" || identity.DisplayName != "renamed_1" {
		t.Fatal("an existing session did not pick up the new public username")
	}
	after, err := f.svc.Profile(t.Context(), other)
	checkErr(t, err, nil)
	if after.Version != 1 || after.LoginName != "profile-other" || after.RealName != "" || after.Bio != "" {
		t.Fatalf("another profile changed: %+v", after)
	}

	f.exec(t, `UPDATE sessions SET revoked_at = clock_timestamp() WHERE session_digest = $1`, mustDigest(t, revoked))
	for _, token := range []string{"", revoked} {
		_, err := f.svc.Me(t.Context(), token)
		checkErr(t, err, ErrUnauthenticated)
		_, err = f.svc.UpdateProfile(t.Context(), token, first)
		checkErr(t, err, ErrUnauthenticated)
	}
	f.exec(t, `UPDATE users SET status = 'disabled' WHERE id = $1`, id)
	_, err = f.svc.Profile(t.Context(), active)
	checkErr(t, err, ErrUnauthenticated)
	_, err = f.svc.UpdateProfile(t.Context(), active, first)
	checkErr(t, err, ErrUnauthenticated)
}

func mustDigest(t *testing.T, token string) []byte {
	t.Helper()
	digest, ok := session.Digest(token)
	if !ok {
		t.Fatal("fixture token did not decode")
	}
	return digest
}

func TestProfileSetupRequiresCompleteActiveMemberProfile(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	id := f.user(t, "invited")
	token := f.issueSession(t, id, "email_otp")
	f.exec(t, `UPDATE users SET profile_setup_pending = true, display_name = 'Invitation label' WHERE id = $1`, id)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "pending"), nil)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "active"), nil)
	sessions := session.NewSessions(f.pool, time.Hour)
	checkIdentity := func(required bool, label string) {
		t.Helper()
		identity, err := sessions.Get(ctx, token)
		checkErr(t, err, nil)
		if identity == nil || identity.ProfileSetupRequired != required || identity.DisplayName != label || identity.LoginName != "invited" {
			t.Fatalf("unexpected setup status or public identity: %+v", identity)
		}
	}
	checkIdentity(true, "Invitation label")
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "suspended"), nil)
	checkIdentity(false, "Invitation label")
	update := ProfileUpdate{Version: 1, LoginName: "invited", AvatarStyle: "default", College: "法学院", Major: "法学", ClassName: "2015级2班"}
	saved, err := f.svc.UpdateProfile(ctx, token, update)
	checkErr(t, err, nil)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "active"), nil)
	checkIdentity(true, "Invitation label")

	complete := ProfileUpdate{Version: saved.Version, LoginName: " INVITED ", RealName: "  学员  ", AvatarStyle: "default",
		College: "信息学院", Major: "软件工程", ClassName: "2015级4班"}
	for _, edit := range []func(*ProfileUpdate){
		func(p *ProfileUpdate) { p.RealName = "   " },
		func(p *ProfileUpdate) { p.LoginName = "" },
		func(p *ProfileUpdate) { p.College, p.Major = "", "" },
		func(p *ProfileUpdate) { p.Major = "" },
		func(p *ProfileUpdate) { p.ClassName = "" },
		func(p *ProfileUpdate) { p.ClassName = "2014级1班" },
		func(p *ProfileUpdate) { p.ClassName = "2015级5班" },
		func(p *ProfileUpdate) { p.Code = "123456" },
	} {
		invalid := complete
		edit(&invalid)
		_, err := f.svc.UpdateProfile(ctx, token, invalid)
		checkErr(t, err, ErrInvalidProfile)
	}
	checkIdentity(true, "Invitation label")
	saved, err = f.svc.UpdateProfile(ctx, token, complete)
	checkErr(t, err, nil)
	if saved.RealName != "学员" || saved.LoginName != "invited" || saved.ClassName != complete.ClassName || saved.Version != complete.Version+1 {
		t.Fatalf("setup did not save the complete profile: %+v", saved)
	}
	checkIdentity(false, "invited")
	update.Version = saved.Version
	update.ClassName = ""
	_, err = f.svc.UpdateProfile(ctx, token, update)
	checkErr(t, err, ErrInvalidProfile)
	update.ClassName = "2016级1班"
	update.College, update.Major = "", ""
	_, err = f.svc.UpdateProfile(ctx, token, update)
	checkErr(t, err, ErrInvalidProfile)
	update.College, update.Major = "法学院", "法学"
	saved, err = f.svc.UpdateProfile(ctx, token, update)
	checkErr(t, err, nil)
	if saved.RealName != "" || saved.College != update.College || saved.Major != update.Major || saved.ClassName != update.ClassName {
		t.Fatal("a completed profile could not change academic details")
	}
	checkIdentity(false, "invited")
}

func TestProfileLegacyClassRequiresASelectionBeforeSaving(t *testing.T) {
	f := setup(t)
	id := f.user(t, "legacy-class")
	token := f.issueSession(t, id, "email_otp")
	f.exec(t, `INSERT INTO account_profiles (user_id, bio, avatar_style, class_name) VALUES ($1, '', 'default', '旧班级')`, id)
	update := ProfileUpdate{Version: 1, LoginName: "legacy-class", RealName: "Reader", Bio: "new bio", AvatarStyle: "default", College: "法学院", Major: "法学"}
	for _, value := range []string{"旧班级", "新班级", "", "2015级", "4班"} {
		update.ClassName = value
		_, err := f.svc.UpdateProfile(t.Context(), token, update)
		checkErr(t, err, ErrInvalidProfile)
	}
	previous, err := f.svc.Profile(t.Context(), token)
	checkErr(t, err, nil)
	if previous.ClassName != "旧班级" || previous.Bio != "" {
		t.Fatal("rejected profile edit changed the stored data")
	}
	update.ClassName = "2015级4班"
	saved, err := f.svc.UpdateProfile(t.Context(), token, update)
	checkErr(t, err, nil)
	if saved.ClassName != update.ClassName || saved.Bio != update.Bio || saved.Version != update.Version+1 {
		t.Fatal("the selected year and class were not saved with the biography")
	}
}

func TestProfileSessionExpiryRollsBackBothWrites(t *testing.T) {
	f := setup(t)
	id := f.user(t, "profile-expiring")
	token := f.issueSession(t, id, "email_otp")
	f.exec(t, `UPDATE users SET profile_setup_pending = true WHERE id = $1`, id)
	checkErr(t, f.svc.SetMembershipStatus(t.Context(), id, "pending"), nil)
	checkErr(t, f.svc.SetMembershipStatus(t.Context(), id, "active"), nil)
	f.exec(t, `CREATE FUNCTION delay_account_profile() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN PERFORM pg_sleep(0.8); RETURN NEW; END; $$`)
	f.exec(t, `CREATE TRIGGER delay_account_profile AFTER INSERT ON account_profiles
		FOR EACH ROW EXECUTE FUNCTION delay_account_profile()`)
	f.exec(t, `UPDATE sessions SET expires_at = clock_timestamp() + interval '400 milliseconds'
		WHERE session_digest = $1`, mustDigest(t, token))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := f.svc.UpdateProfile(ctx, token, ProfileUpdate{Version: 1, LoginName: "new-login", RealName: "must roll back",
		Bio: "must roll back", AvatarStyle: "default", College: "信息学院", Major: "软件工程", ClassName: "2015级1班"})
	checkErr(t, err, ErrUnauthenticated)
	var intact bool
	err = f.pool.QueryRow(ctx, `SELECT u.display_name = 'profile-expiring' AND u.login_name = 'profile-expiring'
		AND u.profile_setup_pending AND NOT EXISTS (SELECT FROM account_profiles WHERE user_id = u.id)
		FROM users AS u WHERE id = $1`, id).Scan(&intact)
	checkErr(t, err, nil)
	if !intact {
		t.Fatal("expired update leaked profile, username or setup changes")
	}
}

func TestMembershipProvisioningAndAssignmentHistory(t *testing.T) {
	f := setup(t)
	id := f.user(t, "member")
	token := f.issueSession(t, id, "email_otp")
	ctx := t.Context()
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "active"), ErrInvalidTransition)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "pending"), nil)
	pending, err := f.svc.Membership(ctx, token)
	checkErr(t, err, nil)
	if pending == nil || pending.JoinedAt != nil || pending.Departments == nil || len(pending.Departments) != 0 {
		t.Fatalf("unexpected pending state: %+v", pending)
	}
	checkErr(t, f.svc.SetDepartmentAssignment(ctx, id, "ai", true), ErrInvalidTransition)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "active"), nil)
	_, err = f.svc.UpdateProfile(ctx, token, ProfileUpdate{Version: 1, LoginName: "member", AvatarStyle: "default",
		College: "法学院", Major: "法学", ClassName: "2015级2班"})
	checkErr(t, err, nil)
	for _, slug := range []string{"networks", "ai", "ai"} {
		checkErr(t, f.svc.SetDepartmentAssignment(ctx, id, slug, true), nil)
	}
	checkErr(t, f.svc.SetDepartmentAssignment(ctx, id, "invalid", true), ErrDepartmentNotFound)
	member, err := f.svc.Me(ctx, token)
	checkErr(t, err, nil)
	active := member.Membership
	if active == nil || active.JoinedAt == nil || len(active.Departments) != 2 ||
		active.Departments[0].Slug != "ai" || active.Departments[1].Slug != "networks" {
		t.Fatalf("unexpected active state: %+v", active)
	}
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "suspended"), nil)
	checkErr(t, f.svc.SetDepartmentAssignment(ctx, id, "events", true), ErrInvalidTransition)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "active"), nil)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "left"), nil)
	left, err := f.svc.Membership(ctx, token)
	checkErr(t, err, nil)
	if left == nil || left.Status != "left" || left.JoinedAt == nil || !left.JoinedAt.Equal(*active.JoinedAt) || len(left.Departments) != 0 {
		t.Fatalf("unexpected left state: %+v", left)
	}
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "pending"), nil)
	checkErr(t, f.svc.SetMembershipStatus(ctx, id, "active"), nil)
	checkErr(t, f.svc.SetDepartmentAssignment(ctx, id, "ai", true), nil)
	var statuses, associations, current int
	err = f.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM membership_status_history WHERE user_id = $1),
		count(*), count(*) FILTER (WHERE ended_at IS NULL) FROM membership_departments WHERE user_id = $1`, id).Scan(&statuses, &associations, &current)
	checkErr(t, err, nil)
	if statuses != 7 || associations != 3 || current != 1 {
		t.Fatalf("history changed: %d / %d / %d", statuses, associations, current)
	}
}
