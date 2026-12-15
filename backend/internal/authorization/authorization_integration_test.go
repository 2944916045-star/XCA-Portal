//go:build integration

package authorization_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fixture struct {
	ctx     context.Context
	db      *pgxpool.Pool
	service *authorization.Service
}

func setup(t *testing.T) fixture {
	t.Helper()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return fixture{ctx, pool, authorization.New(pool)}
}

func (f fixture) user(t *testing.T, name string, member bool) (string, string) {
	t.Helper()
	var id string
	if err := f.db.QueryRow(f.ctx, `INSERT INTO users(email,login_name,display_name) VALUES($1,$2,'Fixture') RETURNING id::text`,
		name+"@example.invalid", name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if member {
		s := account.New(f.db)
		for _, status := range []string{"pending", "active"} {
			check(t, s.SetMembershipStatus(f.ctx, id, status), nil)
		}
	}
	token, digest, err := session.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	check(t, session.Insert(f.ctx, tx, digest, id, time.Hour, true), nil)
	check(t, tx.Commit(f.ctx), nil)
	return id, token
}

func check(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got %v; expected %v", got, want)
	}
}

func (f fixture) op(action, user, id string, role authorization.Role) (authorization.Assignment, error) {
	return f.service.Operate(f.ctx, authorization.Operation{Action: action, UserID: user, AssignmentID: id,
		Role: role, Reason: "isolated integration test", Operator: "local test operator"})
}

func (f fixture) bundle(user, name string) ([]authorization.Assignment, error) {
	return f.service.GrantBundle(f.ctx, authorization.Operation{Action: "grant-bundle", UserID: user, Bundle: name,
		Reason: "isolated integration test", Operator: "local test operator"})
}

func TestRolesMatrixAndMembershipLifecycle(t *testing.T) {
	f := setup(t)
	admin, adminSession := f.user(t, "access", false)
	member, memberSession := f.user(t, "member", true)
	activity, activitySession := f.user(t, "activity", true)
	both, bothSession := f.user(t, "operations", true)
	_, ordinarySession := f.user(t, "ordinary", true)
	noMember, _ := f.user(t, "non-member", false)
	_, err := f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	_, err = f.op("grant", member, "", authorization.MembershipAdmin)
	check(t, err, nil)
	_, err = f.op("grant", activity, "", authorization.ActivityAdmin)
	check(t, err, nil)
	_, err = f.bundle(both, "operations_admin")
	check(t, err, nil)
	_, err = f.op("grant", both, "", authorization.AccessAdmin)
	check(t, err, authorization.ErrInvalid)
	_, err = f.op("grant", noMember, "", authorization.MembershipAdmin)
	check(t, err, authorization.ErrConflict)

	matrix := []struct {
		token                    string
		access, member, activity bool
	}{
		{adminSession, true, true, true}, {memberSession, false, true, false}, {activitySession, false, false, true},
		{bothSession, false, true, true}, {ordinarySession, false, false, false},
	}
	for _, row := range matrix {
		for p, want := range map[authorization.Permission]bool{
			authorization.MembershipRead: row.member, authorization.MembershipManage: row.member,
			authorization.DepartmentManage: row.member, authorization.AuditMembershipRead: row.member,
			authorization.InvitationRead: row.member, authorization.InvitationCreate: row.member,
			authorization.InvitationRevoke: row.member,
			authorization.CatalogRead:      row.access, authorization.AssignmentRead: row.access,
			authorization.AssignmentGrant: row.access, authorization.AssignmentRevoke: row.access,
			authorization.AuditRBACRead: row.access, "unknown": false,
			authorization.ActivityManage: row.activity, authorization.ActivityPublish: row.activity,
			authorization.ActivityRegistrationManage: row.activity, authorization.ActivityAttendanceManage: row.activity,
			authorization.ActivityAuditRead: row.activity,
		} {
			allowed, err := authorization.WithAuthorizedRead(f.ctx, f.service, row.token, p, authorization.Global(), func(authorization.ReadTx) (bool, error) {
				return true, nil
			})
			if allowed != want || want && err != nil || !want && !errors.Is(err, authorization.ErrForbidden) {
				t.Fatalf("permission %s allowed=%v want=%v err=%v", p, allowed, want, err)
			}
		}
	}
	_, err = authorization.WithAuthorizedRead(f.ctx, f.service, bothSession, authorization.MembershipRead, authorization.Scope{Type: "department"}, func(authorization.ReadTx) (bool, error) {
		t.Fatal("unsupported scope entered protected work")
		return false, nil
	})
	check(t, err, authorization.ErrForbidden)
	members := account.New(f.db)
	check(t, members.SetDepartmentAssignment(f.ctx, member, "ai", true), nil)
	state, err := f.service.MyPermissions(f.ctx, memberSession)
	check(t, err, nil)
	if len(state.Roles) != 1 {
		t.Fatal("department altered roles")
	}
	for _, status := range []string{"suspended", "active", "left", "pending", "active"} {
		check(t, members.SetMembershipStatus(f.ctx, member, status), nil)
		state, err := f.service.MyPermissions(f.ctx, memberSession)
		check(t, err, nil)
		if len(state.Roles) != 0 {
			t.Fatal("role survived or was restored automatically")
		}
	}
	var revoked int
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FROM role_assignments WHERE user_id=$1 AND revoke_source='membership_lifecycle'`, member).Scan(&revoked), nil)
	if revoked != 1 {
		t.Fatal("membership revocation history missing")
	}
	check(t, session.NewSessions(f.db, time.Hour).Revoke(f.ctx, memberSession), nil)
	_, err = f.service.MyPermissions(f.ctx, memberSession)
	check(t, err, authorization.ErrUnauthenticated)
}

func TestConcurrentAdministratorChangesKeepOne(t *testing.T) {
	f := setup(t)
	a, _ := f.user(t, "first", false)
	b, _ := f.user(t, "second", false)
	_, err := f.op("recover", a, "", "")
	check(t, err, authorization.ErrConflict)
	ch := make(chan error, 2)
	for _, u := range []string{a, b} {
		go func() { _, err := f.op("bootstrap", u, "", ""); ch <- err }()
	}
	first, second := <-ch, <-ch
	if !(first == nil && errors.Is(second, authorization.ErrConflict) || second == nil && errors.Is(first, authorization.ErrConflict)) {
		t.Fatalf("expected one successful bootstrap: %v %v", first, second)
	}
	var id, owner string
	check(t, f.db.QueryRow(f.ctx, `SELECT id::text,user_id::text FROM role_assignments WHERE role_id='access_admin'`).Scan(&id, &owner), nil)
	other := a
	if owner == a {
		other = b
	}
	members := account.New(f.db)
	check(t, members.SetMembershipStatus(f.ctx, other, "pending"), nil)
	check(t, members.SetMembershipStatus(f.ctx, other, "active"), nil)
	_, err = f.bundle(other, "full_admin")
	check(t, err, nil)
	go func() { _, err := f.op("disable-account", other, "", ""); ch <- err }()
	go func() { _, err := f.op("revoke", "", id, ""); ch <- err }()
	first, second = <-ch, <-ch
	if !(first == nil && errors.Is(second, authorization.ErrLastAdmin) || second == nil && errors.Is(first, authorization.ErrLastAdmin)) {
		t.Fatalf("expected exactly one protected operation to succeed: %v %v", first, second)
	}
	_, err = f.op("recover", owner, "", "")
	check(t, err, authorization.ErrConflict)
	var effective int
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FROM (
		SELECT a.user_id FROM role_assignments a JOIN users u ON u.id=a.user_id JOIN memberships m ON m.user_id=a.user_id
		WHERE u.status='active' AND m.status='active' AND a.revoked_at IS NULL GROUP BY a.user_id HAVING count(*)=3
	) full_admins`).Scan(&effective), nil)
	if effective != 1 {
		t.Fatalf("expected one effective global administrator, got %d", effective)
	}
}

func TestGrantAndSuspensionSerializeWithoutRestoringOldRoles(t *testing.T) {
	f := setup(t)
	member, token := f.user(t, "contested", true)
	accounts := account.New(f.db)
	grant := make(chan error, 1)
	suspend := make(chan error, 1)
	start := make(chan struct{})
	go func() {
		<-start
		_, err := f.op("grant", member, "", authorization.MembershipAdmin)
		grant <- err
	}()
	go func() {
		<-start
		suspend <- accounts.SetMembershipStatus(f.ctx, member, "suspended")
	}()
	close(start)
	check(t, <-suspend, nil)
	if err := <-grant; err != nil && !errors.Is(err, authorization.ErrConflict) {
		t.Fatalf("unexpected grant result: %v", err)
	}
	check(t, accounts.SetMembershipStatus(f.ctx, member, "active"), nil)
	state, err := f.service.MyPermissions(f.ctx, token)
	check(t, err, nil)
	if len(state.Roles) != 0 {
		t.Fatal("the old role remained active after membership restoration")
	}
}
