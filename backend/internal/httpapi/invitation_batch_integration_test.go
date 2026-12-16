//go:build integration

package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

const (
	batchPath     = invitePath + "/batch"
	secondRequest = "952a9839-f7fc-4cbd-a5fb-29b6578eb988"
	recipientOne  = `{"email":" Ann@example.invalid ","login_name":"ANN","display_name":"Ann","request_id":"` + inviteRequestID + `"}`
	recipientTwo  = `{"email":"ben@example.invalid","login_name":"ben","display_name":"Ben","request_id":"` + secondRequest + `"}`
	batchDraft    = `{"recipients":[` + recipientOne + `,` + recipientTwo + `],"ttl_us":3600000000,"reason":"Project participants"}`
)

func TestInvitationBatchCommitProofAndRecovery(t *testing.T) {
	f := adminSetup(t)
	proof := f.inviteProof(t, batchDraft)
	post := func(target string, status int) string {
		t.Helper()
		body := `{"target":` + target + `,"step_up_id":"` + proof + `"}`
		return f.request(t, f.manager, f.managerID, "POST", batchPath, body, adminOrigin, status)
	}
	for _, changed := range []string{
		strings.Replace(batchDraft, recipientOne+","+recipientTwo, recipientTwo+","+recipientOne, 1),
		strings.Replace(batchDraft, "Ben", "Bruce", 1),
		strings.Replace(batchDraft, secondRequest, f.managerID, 1),
		strings.Replace(batchDraft, "3600000000", "3600000001", 1),
		strings.Replace(batchDraft, "Project", "Club", 1),
		strings.Replace(batchDraft, ","+recipientTwo, "", 1),
	} {
		post(changed, 400)
	}
	f.request(t, f.manager, f.managerID, "POST", invitePath, inviteWrite(inviteDraft, proof), adminOrigin, 400)
	if _, err := f.pool.Exec(t.Context(), `CREATE FUNCTION reject_second() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN IF EXISTS(SELECT FROM invitations WHERE id=NEW.invitation_id AND login_name='ben') THEN
        RAISE EXCEPTION 'audit fault'; END IF; RETURN NEW; END $$;
        CREATE TRIGGER fail_second BEFORE INSERT ON audit_events FOR EACH ROW EXECUTE FUNCTION reject_second()`); err != nil {
		t.Fatal(err)
	}
	post(batchDraft, 503)
	f.assertEmptyBatch(t)
	if _, err := f.pool.Exec(t.Context(), `DROP TRIGGER fail_second ON audit_events`); err != nil {
		t.Fatal(err)
	}
	var results []az.InvitationCreated
	body := post(batchDraft, 201)
	if json.Unmarshal([]byte(body), &results) != nil || len(results) != 2 || results[0].Token == results[1].Token {
		t.Fatal("expected two independent results")
	}
	post(batchDraft, 400)
	recovered := f.request(t, f.manager, f.managerID, "GET", invitePath+"?request_ids="+inviteRequestID+"%2C"+secondRequest, "", "", 200)
	var events, groups int
	err := f.pool.QueryRow(t.Context(), `SELECT count(*),count(DISTINCT correlation_id) FROM audit_events
        WHERE operation='invitation.created' AND actor_id=$1 AND reason='Project participants'`, f.managerID).Scan(&events, &groups)
	if err != nil || events != 2 || groups != 1 {
		t.Fatal("expected two attributed events in one transaction")
	}
	for i, login := range []string{"ann", "ben"} {
		item := results[i]
		if item.Invitation.LoginName != login || item.Invitation.Roles == nil || len(item.Invitation.Roles) != 0 ||
			len(item.Token) != 43 || strings.Count(body, item.Token) != 1 ||
			!strings.Contains(recovered, item.Invitation.ID) || strings.Contains(recovered, item.Token) || strings.Contains(recovered, login+"@") {
			t.Fatal("incorrect recipient order or unsafe recovery")
		}
	}
	other := f.request(t, f.access, f.accessID, "GET", invitePath+"?request_ids="+inviteRequestID+","+secondRequest, "", "", 200)
	if !strings.Contains(other, `"invitations":[]`) {
		t.Fatal("another operator could reconcile the batch")
	}
}

func (f adminFixture) assertEmptyBatch(t *testing.T) {
	t.Helper()
	var count int
	err := f.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM invitations)+(SELECT count(*) FROM audit_events WHERE operation='invitation.created')`).Scan(&count)
	if err != nil || count != 0 {
		t.Fatal("uncommitted batch left invitations or audit events")
	}
}

func TestInvitationBatchEmailOnlyAndExplicitNames(t *testing.T) {
	f := adminSetup(t)
	const first = `{"email":"first@example.invalid","request_id":"` + inviteRequestID + `"}`
	const second = `{"email":"second@example.invalid","request_id":"` + secondRequest + `"}`
	draft := `{"recipients":[` + first + `,` + second + `,{"email":"third@example.invalid","login_name":"THIRD","request_id":"` + f.accessID + `"}],"ttl_us":3600000000,"reason":"Project participants"}`
	proof := f.inviteProof(t, draft)
	post := func(target string, status int) string {
		t.Helper()
		return f.request(t, f.manager, f.managerID, "POST", batchPath, inviteWrite(`{"target":`+target+`}`, proof), adminOrigin, status)
	}
	for _, changed := range []string{`"login_name":"replacement"`, `"display_name":"Replacement"`} {
		target := strings.Replace(draft, second, withPreset(second, changed), 1)
		if !strings.Contains(post(target, 400), "invalid_or_expired_step_up") {
			t.Fatal("an unapproved recipient name did not invalidate the batch proof")
		}
	}
	target := strings.Replace(draft, second, withPreset(second, `"login_name":"  ","display_name":""`), 1)
	var rows []az.InvitationCreated
	if json.Unmarshal([]byte(post(target, 201)), &rows) != nil || len(rows) != 3 ||
		!strings.HasPrefix(rows[0].Invitation.LoginName, "user-") || !strings.HasPrefix(rows[1].Invitation.LoginName, "user-") ||
		rows[0].Invitation.LoginName == rows[1].Invitation.LoginName || rows[2].Invitation.LoginName != "third" {
		t.Fatal("batch did not generate distinct initial logins and preserve the explicit login")
	}
}

func TestInvitationBatchRejectsInvalidRowsAndRollsBackConflicts(t *testing.T) {
	f := adminSetup(t)
	options := func(target string) string { return `{"method":"email_otp","target":` + target + `}` }
	f.request(t, f.activityAdmin(t), "", "POST", inviteOptions, options(batchDraft), adminOrigin, 403)
	f.request(t, f.ordinary, "", "POST", batchPath, inviteWrite(`{"target":`+batchDraft+`}`, strings.Repeat("A", 43)), adminOrigin, 403)
	f.request(t, f.manager, "", "GET", batchPath, "", "", 405)
	for _, invalid := range []string{
		strings.Replace(batchDraft, recipientOne+","+recipientTwo, "", 1),
		strings.Replace(batchDraft, "ben@", "ANN@", 1),
		strings.Replace(batchDraft, `"ben"`, `"ann"`, 1),
		strings.Replace(batchDraft, secondRequest, strings.ToUpper(inviteRequestID), 1),
		strings.Replace(batchDraft, `"Ben"`, `null`, 1),
		strings.Replace(batchDraft, `"ben"`, `null`, 1),
		strings.Replace(batchDraft, "Ben", `line\nbreak`, 1),
		strings.Replace(batchDraft, `"email":`, `"real_name":"Private","email":`, 1),
		strings.Replace(batchDraft, `"email":`, `"actor_id":"extra","email":`, 1),
		strings.Replace(batchDraft, `"email":`, `"email":"duplicate","email":`, 1),
	} {
		f.request(t, f.manager, "", "POST", inviteOptions, options(invalid), adminOrigin, 400)
	}
	for _, query := range []string{"request_ids=bad", "request_ids=" + secondRequest + "&request_id=" + inviteRequestID, "request_ids=" + strings.Repeat(secondRequest+",", 20) + inviteRequestID} {
		f.request(t, f.manager, "", "GET", invitePath+"?"+query, "", "", 400)
	}
	target := strings.Replace(batchDraft, `"ben"`, `"applicant"`, 1)
	proof := f.inviteProof(t, target)
	body := f.request(t, f.manager, "", "POST", batchPath, inviteWrite(`{"target":`+target+`}`, proof), adminOrigin, 409)
	if !strings.Contains(body, `"position":2`) || strings.Contains(body, "@") || strings.Contains(body, "token") {
		t.Fatal("expected a conflict position without recipient details")
	}
	f.assertEmptyBatch(t)
}
