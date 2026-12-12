//go:build integration

package authorization_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/jackc/pgx/v5"
)

func setupMemberWrites(t *testing.T) fixture {
	t.Helper()
	f := setup(t)
	f.service = az.NewWithProof(f.db, func(_ context.Context, _ pgx.Tx, _ []byte, proof, purpose, binding string) (time.Time, error) {
		if purpose != az.MembershipStatusPurpose || proof != binding {
			return time.Time{}, az.ErrStepUp
		}
		return time.Now().Add(time.Hour), nil
	})
	return f
}

func changeStatus(tx az.WriteTx, target string, version int64, next string) error {
	change := az.MembershipChange{Version: version, Status: next, Reason: "reviewed membership change"}
	proof, err := change.Binding(target)
	if err != nil {
		return err
	}
	return tx.ChangeStatus(target, change, proof)
}

func (f fixture) memberWrite(token string, permission az.Permission, targets []string, work func(az.WriteTx) error) error {
	_, err := az.WithAuthorizedWrite(f.ctx, f.service, token, permission, az.Global(), targets, func(tx az.WriteTx) (bool, error) {
		return true, work(tx)
	})
	return err
}

func TestMemberWritesRejectUnsafeInputs(t *testing.T) {
	f := setupMemberWrites(t)
	actor, token, _ := f.memberAdmin(t, "manager")
	target, _ := f.user(t, "target", true)
	unaffiliated, _ := f.user(t, "no-member", false)
	for _, row := range []struct {
		id          string
		version     int64
		departments []string
		reason      string
		want        error
	}{
		{actor, 2, []string{"ai"}, "self", az.ErrForbidden},
		{target, -1, []string{"ai"}, "negative version", az.ErrInvalid},
		{target, 1 << 53, []string{"ai"}, "unsafe version", az.ErrInvalid},
		{target, 2, nil, "missing desired set", az.ErrInvalid},
		{target, 2, []string{"ai", "hardware", "networks", "events", "other"}, "too many", az.ErrInvalid},
		{target, 2, []string{"ai", "ai"}, "duplicate", az.ErrInvalid},
		{target, 2, []string{""}, "empty slug", az.ErrInvalid},
		{target, 2, []string{"ai", "unknown"}, "unknown department", account.ErrDepartmentNotFound},
		{target, 2, []string{"ai"}, "   ", az.ErrInvalid},
		{target, 2, []string{"ai"}, strings.Repeat("界", 241), az.ErrInvalid},
		{unaffiliated, 0, []string{"ai"}, "not a member", account.ErrInvalidTransition},
	} {
		err := f.memberWrite(token, az.DepartmentManage, []string{row.id}, func(tx az.WriteTx) error {
			return tx.ChangeDepartments(row.id, az.DepartmentChange{Version: row.version, Departments: row.departments, Reason: row.reason})
		})
		check(t, err, row.want)
	}
	for _, row := range []struct {
		id, next, reason, proof string
		version                 int64
		want                    error
	}{
		{actor, "left", "self", "proof", 2, az.ErrForbidden},
		{target, "active", "no transition", "proof", 2, account.ErrInvalidTransition},
		{target, "suspended", "  ", "proof", 2, az.ErrInvalid},
		{target, "inactive", "unknown state", "proof", 2, az.ErrInvalid},
		{target, "suspended", "missing proof", "", 2, az.ErrStepUp},
		{target, "suspended", "invalid proof", "unbound", 2, az.ErrStepUp},
		{unaffiliated, "active", "skip pending", "proof", 0, account.ErrInvalidTransition},
	} {
		err := f.memberWrite(token, az.MembershipManage, []string{row.id}, func(tx az.WriteTx) error {
			return tx.ChangeStatus(row.id, az.MembershipChange{Version: row.version, Status: row.next, Reason: row.reason}, row.proof)
		})
		check(t, err, row.want)
	}
	change := az.DepartmentChange{Version: 2, Departments: []string{"ai"}, Reason: "undeclared target"}
	check(t, f.memberWrite(token, az.DepartmentManage, []string{actor}, func(tx az.WriteTx) error {
		return tx.ChangeDepartments(target, change)
	}), az.ErrForbidden)
	f.service = az.New(f.db)
	check(t, f.memberWrite(token, az.MembershipManage, []string{target}, func(tx az.WriteTx) error {
		return changeStatus(tx, target, 2, "suspended")
	}), az.ErrStepUp)
	var written bool
	check(t, f.db.QueryRow(f.ctx, `SELECT EXISTS(SELECT FROM audit_events WHERE actor_id=$1 AND domain='membership')`, actor).Scan(&written), nil)
	if written || f.status(t, token, target) != "active" || f.status(t, token, unaffiliated) != "" {
		t.Fatal("rejected requests changed membership state or emitted audit history")
	}
}

func TestDepartmentChangesReplaceOnlyDifferences(t *testing.T) {
	f := setupMemberWrites(t)
	actor, token, _ := f.memberAdmin(t, "manager")
	target, session := f.user(t, "target", true)
	set := func(version int64, reason string, departments ...string) error {
		return f.memberWrite(token, az.DepartmentManage, []string{target}, func(tx az.WriteTx) error {
			return tx.ChangeDepartments(target, az.DepartmentChange{Version: version, Departments: departments, Reason: reason})
		})
	}
	check(t, set(2, "  initial selection  ", "ai", "networks", "hardware", "events"), nil)
	check(t, set(6, "unchanged", "events", "hardware", "ai", "networks"), nil)
	check(t, set(6, "end two affiliations", "ai", "hardware"), nil)
	check(t, set(6, "stale, even if identical", "ai", "hardware"), az.ErrMemberConflict)
	check(t, f.memberWrite(token, az.MembershipManage, []string{target}, func(tx az.WriteTx) error {
		return changeStatus(tx, target, 8, "suspended")
	}), nil)
	check(t, set(9, "cannot add while suspended", "events"), account.ErrInvalidTransition)
	check(t, set(9, "end hardware", "ai"), nil)
	m, err := account.New(f.db).Membership(f.ctx, session)
	check(t, err, nil)
	if m == nil || m.Status != "suspended" || len(m.Departments) != 1 || m.Departments[0].Slug != "ai" {
		t.Fatalf("replacement did not preserve just the retained affiliation: %+v", m)
	}
	check(t, set(10, "clear", []string{}...), nil)
	var added, ended, total int
	check(t, f.db.QueryRow(f.ctx, `SELECT count(*) FILTER (WHERE operation='department.assigned' AND reason='initial selection'),
		count(*) FILTER (WHERE operation='department.ended' AND reason IN ('end two affiliations','end hardware','clear')),
		count(*) FROM audit_events WHERE target_user_id=$1 AND actor_id=$2 AND actor_source='web' AND target_type='department_assignment'`, target, actor).Scan(&added, &ended, &total), nil)
	if added != 4 || ended != 4 || total != 8 {
		t.Fatalf("department audit recorded %d adds and %d ends in %d events", added, ended, total)
	}
}

func TestDepartmentBatchRollsBackWhenLaterAuditFails(t *testing.T) {
	f := setup(t)
	actor, token, _ := f.memberAdmin(t, "manager")
	target, session := f.user(t, "target", true)
	_, err := f.db.Exec(f.ctx, `CREATE FUNCTION reject_hardware_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'isolated department audit failure'; END $$;
		CREATE TRIGGER reject_hardware_audit BEFORE INSERT ON audit_events FOR EACH ROW
		WHEN (NEW.department_slug='hardware') EXECUTE FUNCTION reject_hardware_audit()`)
	check(t, err, nil)
	change := az.DepartmentChange{Version: 2, Departments: []string{"ai", "hardware"}, Reason: "assign both"}
	apply := func() error {
		return f.memberWrite(token, az.DepartmentManage, []string{target}, func(tx az.WriteTx) error {
			return tx.ChangeDepartments(target, change)
		})
	}
	check(t, apply(), az.ErrUnavailable)
	m, err := account.New(f.db).Membership(f.ctx, session)
	check(t, err, nil)
	var recorded bool
	check(t, f.db.QueryRow(f.ctx, `SELECT EXISTS(SELECT FROM audit_events WHERE target_user_id=$1 AND actor_id=$2)`, target, actor).Scan(&recorded), nil)
	if m == nil || len(m.Departments) != 0 || recorded {
		t.Fatal("part of the failed batch or its audit history committed")
	}
	_, err = f.db.Exec(f.ctx, `DROP TRIGGER reject_hardware_audit ON audit_events`)
	check(t, err, nil)
	check(t, apply(), nil)
}
