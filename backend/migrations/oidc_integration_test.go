//go:build integration

package migrations_test

import (
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
)

const oidcAccount = `INSERT INTO users(email,login_name,display_name) VALUES ('alice@example.invalid','alice','Alice');
	INSERT INTO sessions(user_id,session_digest,expires_at,authentication_method)
	SELECT id,decode(repeat('01',32),'hex'),now()+interval '1 day','passkey' FROM users;`

const oidcRegistration = `INSERT INTO oidc_clients(id,name,redirect_uris,backchannel_uri,scopes,secret_digest)
	VALUES ('demo','Test application',ARRAY['https://demo.example.invalid/callback'],'https://demo.example.invalid/logout',
		ARRAY['openid','profile'],decode(repeat('aa',32),'hex'));`

const oidcConsent = `INSERT INTO oidc_grants(user_id,client_id,scopes) SELECT id,'demo',ARRAY['openid','profile'] FROM users;
	INSERT INTO oidc_sessions(session_id,user_id,client_id) SELECT id,user_id,'demo' FROM sessions;`

const oidcRequests = `INSERT INTO oidc_requests(digest,browser_digest,client_id,redirect_uri,state,nonce,challenge,scopes,user_id,session_id,reauth)
	SELECT decode(repeat(d,32),'hex'),decode(repeat('cc',32),'hex'),'demo','https://demo.example.invalid/callback',
		'client-state','client-nonce',repeat('A',43),ARRAY['openid'],CASE WHEN bound THEN user_id END,CASE WHEN bound THEN id END,reauth
	FROM sessions CROSS JOIN (VALUES ('11',true,false),('12',true,true),('13',false,false)) AS r(d,bound,reauth);`

const oidcExchange = `INSERT INTO oidc_codes(digest,sid,redirect_uri,challenge,nonce,scopes,used_at)
	SELECT decode(repeat('21',32),'hex'),sid,'https://demo.example.invalid/callback',repeat('A',43),'client-nonce',ARRAY['openid'],now()
	FROM oidc_sessions;
	INSERT INTO oidc_tokens(digest,code_digest) SELECT decode(repeat('22',32),'hex'),digest FROM oidc_codes;
	INSERT INTO oidc_logouts(digest,browser_digest,client_id,session_id,sid,redirect_uri,state)
	SELECT decode(repeat('23',32),'hex'),decode(repeat('24',32),'hex'),client_id,session_id,sid,'','' FROM oidc_sessions;`

func execOIDC(t *testing.T, c *pgx.Conn, query string) {
	t.Helper()
	if _, err := c.Exec(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

func requireOIDC(t *testing.T, c *pgx.Conn, message, query string, args ...any) {
	t.Helper()
	var ok bool
	if err := c.QueryRow(t.Context(), query, args...).Scan(&ok); err != nil || !ok {
		t.Fatalf("%s: %v", message, err)
	}
}

func TestOIDCUpgradeAndDowngradePreserveD4(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 7); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execOIDC(t, c, oidcAccount+`INSERT INTO memberships(user_id,status) SELECT id,'pending' FROM users;
		INSERT INTO invitations(token_digest,email,login_name,display_name,expires_at,request_id)
		VALUES(decode(repeat('31',32),'hex'),'waiting@example.invalid','waiting','Fixture',now()+interval '1 day',gen_random_uuid());`)
	if _, err := c.Exec(t.Context(), insertStepUp, "32", "invitation_create", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var rows string
		err := c.QueryRow(t.Context(), `SELECT jsonb_build_array(
			(SELECT jsonb_agg(to_jsonb(s) ORDER BY id) FROM sessions s),
			(SELECT jsonb_agg(to_jsonb(i)-ARRAY['account_type','department_slugs','approval_assignment_id',
				'roles','approval_access_id','approval_activity_id'] ORDER BY id) FROM invitations i),
			(SELECT jsonb_agg(to_jsonb(p) ORDER BY flow_id) FROM passkey_step_up p),
			(SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM audit_events e))::text`).Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := snapshot()
	for i := range 2 {
		if err := migrations.Up(dsn); err != nil {
			t.Fatal(err)
		}
		assertMigrationVersion(t, c, latestMigration)
		if snapshot() != before {
			t.Fatal("upgrade changed existing sessions, invitations, proofs or D4 events")
		}
		requireOIDC(t, c, "upgrade inferred approval for a legacy invitation", `SELECT account_type='portal'
			AND department_slugs='{}' AND roles='{}' AND approval_assignment_id IS NULL
			AND approval_access_id IS NULL AND approval_activity_id IS NULL FROM invitations WHERE login_name='waiting'`)
		requireOIDC(t, c, "upgrade synthesized provider state", `SELECT NOT EXISTS (SELECT FROM oidc_audit)
			AND NOT EXISTS (SELECT FROM oidc_keys) AND NOT EXISTS (SELECT FROM oidc_clients)
			AND NOT EXISTS (SELECT FROM oidc_grants) AND NOT EXISTS (SELECT FROM oidc_sessions)`)
		if i == 0 {
			execOIDC(t, c, oidcRegistration+oidcConsent+oidcRequests+oidcExchange+`UPDATE oidc_grants SET revoked_at=clock_timestamp()`)
			for version := latestMigration - 1; version >= 7; version-- {
				if err := migrations.Down(dsn); err != nil {
					t.Fatal(err)
				}
				assertMigrationVersion(t, c, version)
				if snapshot() != before {
					t.Fatalf("downgrade to %d changed D4 state", version)
				}
			}
			requireOIDC(t, c, "downgrade left provider state", `SELECT to_regclass('oidc_audit') IS NULL
				AND to_regclass('oidc_outbox') IS NULL AND to_regclass('sessions_oidc_owner') IS NULL
				AND to_regprocedure('oidc_revoke()') IS NULL AND to_regprocedure('oidc_audit_change()') IS NULL`)
			assertPostgresCode(t, c, "23514", `DELETE FROM audit_events`)
		}
	}
}

func TestOIDCCorrelationMigration(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.MigrateTo(dsn, 8); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execOIDC(t, c, oidcAccount+oidcRegistration+oidcConsent+oidcRequests+oidcExchange)
	snapshot := func() string {
		t.Helper()
		var rows string
		err := c.QueryRow(t.Context(), `SELECT jsonb_build_array(
			(SELECT jsonb_agg(r ORDER BY digest) FROM oidc_requests r),
			(SELECT jsonb_agg(l ORDER BY digest) FROM oidc_logouts l),
			(SELECT jsonb_agg(c ORDER BY digest) FROM oidc_codes c),
			(SELECT jsonb_agg(t ORDER BY digest) FROM oidc_tokens t),
			(SELECT jsonb_agg(s ORDER BY sid) FROM oidc_sessions s),
			(SELECT jsonb_agg(a ORDER BY id) FROM oidc_audit a))::text`).Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	refuse := func(run func(string) error, version int) {
		t.Helper()
		before := snapshot()
		if err := run(dsn); err == nil || !strings.Contains(err.Error(), "incompatible OIDC") || strings.Contains(err.Error(), dsn) {
			t.Fatalf("expected a safe OIDC compatibility error, got %v", err)
		}
		assertMigrationVersion(t, c, version)
		if snapshot() != before {
			t.Fatal("refused migration changed OIDC data")
		}
	}
	execOIDC(t, c, `UPDATE oidc_logouts SET state='非 ASCII'`)
	refuse(migrations.Up, 8)
	execOIDC(t, c, `UPDATE oidc_logouts SET state=''`)
	before := snapshot()
	if err := migrations.MigrateTo(dsn, 9); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 9)
	if snapshot() != before {
		t.Fatal("upgrade changed OIDC data")
	}

	execOIDC(t, c, `UPDATE oidc_requests SET state='' WHERE reauth`)
	refuse(migrations.Down, 9)
	execOIDC(t, c, `DELETE FROM oidc_requests WHERE state='';
		UPDATE oidc_requests SET nonce='' WHERE user_id IS NULL`)
	refuse(migrations.Down, 9)
	execOIDC(t, c, `DELETE FROM oidc_requests WHERE nonce='';
		INSERT INTO oidc_codes(digest,sid,redirect_uri,challenge,nonce,scopes)
		SELECT decode(repeat('25',32),'hex'),sid,redirect_uri,challenge,'',scopes FROM oidc_codes`)
	refuse(migrations.Down, 9)
	execOIDC(t, c, `UPDATE oidc_codes SET used_at=now()-interval '2 minutes',expires_at=now()-interval '1 minute' WHERE nonce='';
		INSERT INTO oidc_tokens(digest,code_digest) SELECT decode(repeat('26',32),'hex'),digest FROM oidc_codes WHERE nonce=''`)
	refuse(migrations.Down, 9)
	execOIDC(t, c, `UPDATE oidc_tokens SET expires_at=now()-interval '1 second' WHERE digest=decode(repeat('26',32),'hex');
		DELETE FROM oidc_codes c USING oidc_tokens t WHERE c.digest=t.code_digest AND c.expires_at<=now() AND t.expires_at<=now()`)

	before = snapshot()
	if err := migrations.Down(dsn); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 8)
	if snapshot() != before {
		t.Fatal("downgrade changed compatible requests, tokens or audit history")
	}
	assertPostgresCode(t, c, "23514", `UPDATE oidc_requests SET state=''`)
	assertPostgresCode(t, c, "23514", `UPDATE oidc_requests SET nonce=''`)
	assertPostgresCode(t, c, "23514", `UPDATE oidc_codes SET nonce=''`)
	if err := migrations.MigrateTo(dsn, 9); err != nil {
		t.Fatal(err)
	}
	assertMigrationVersion(t, c, 9)
}

func TestOIDCCorrelationBounds(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execOIDC(t, c, oidcAccount+oidcRegistration+oidcConsent+oidcRequests+oidcExchange)
	for _, tc := range []struct {
		updates []string
		limit   string
		invalid []string
	}{
		{[]string{`UPDATE oidc_requests SET state=$1`, `UPDATE oidc_logouts SET state=$1`},
			" " + strings.Repeat("~", 511), []string{"非", "\u00a0"}},
		{[]string{`UPDATE oidc_requests SET nonce=$1`, `UPDATE oidc_codes SET nonce=$1`},
			strings.Repeat("é", 256), []string{"a\u0080", "\u0085", "\u009f"}},
	} {
		for _, query := range tc.updates {
			for _, value := range []string{"", " ", "a +~", tc.limit} {
				if _, err := c.Exec(t.Context(), query, value); err != nil {
					t.Fatalf("%s rejected valid %d-byte value: %v", query, len(value), err)
				}
			}
			assertPostgresCode(t, c, "23502", query, nil)
			for _, value := range append(tc.invalid, tc.limit+"a", "a\n", "\x01", "\x1f", "\x7f") {
				assertPostgresCode(t, c, "23514", query, value)
			}
		}
	}
}

func TestOIDCRevocationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, change     string
		grantActive      bool
		bound, unbound   int
		providerRows     int
		keepConfirmation bool
	}{
		{"Portal logout", `UPDATE sessions SET revoked_at=clock_timestamp()`, true, 0, 1, 1, true},
		{"Portal session cleanup", `DELETE FROM sessions`, true, 0, 1, 0, true},
		{"withdraw consent", `UPDATE oidc_grants SET revoked_at=clock_timestamp()`, false, 0, 1, 1, true},
		{"disable account", `UPDATE users SET status='disabled'`, false, 0, 1, 1, true},
		{"disable client", `UPDATE oidc_clients SET enabled=false`, false, 0, 0, 1, false},
		{"revoke secret", `UPDATE oidc_clients SET secret_digest=NULL`, false, 0, 0, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dsn := testdb.New(t)
			if err := migrations.Up(dsn); err != nil {
				t.Fatal(err)
			}
			c := connect(t, dsn)
			execOIDC(t, c, oidcAccount+oidcRegistration+oidcConsent+oidcRequests+oidcExchange)
			execOIDC(t, c, tc.change)
			requireOIDC(t, c, "revocation crossed a binding boundary or left an active link", `SELECT
				(SELECT revoked_at IS NULL FROM oidc_grants)=$1 AND NOT EXISTS (SELECT FROM oidc_sessions WHERE revoked_at IS NULL)
				AND NOT EXISTS (SELECT FROM oidc_requests WHERE user_id IS NOT NULL AND NOT reauth)
				AND (SELECT count(*) FROM oidc_requests WHERE user_id IS NOT NULL)=$2
				AND (SELECT count(*) FROM oidc_requests WHERE user_id IS NULL)=$3
				AND (SELECT count(*) FROM oidc_sessions)=$4 AND (SELECT count(*) FROM oidc_codes)=$4
				AND (SELECT count(*) FROM oidc_tokens)=$4 AND EXISTS (SELECT FROM oidc_logouts)=$5`,
				tc.grantActive, tc.bound, tc.unbound, tc.providerRows, tc.keepConfirmation)
			execOIDC(t, c, `UPDATE sessions SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL;
				DELETE FROM sessions; TRUNCATE sessions CASCADE`)
			requireOIDC(t, c, "revocation failed to queue exactly one durable, attributed delivery", `SELECT
				(SELECT count(*) FROM oidc_outbox)=1 AND (SELECT count(*) FROM oidc_audit WHERE operation='session.revoked')=1
				AND (SELECT count(*) FROM oidc_audit WHERE operation='logout.queued')=1
				AND EXISTS (SELECT FROM oidc_outbox o JOIN oidc_audit s USING(sid,client_id)
					JOIN oidc_audit l USING(sid,client_id,correlation_id) WHERE s.operation='session.revoked'
					AND l.operation='logout.queued' AND o.uri='https://demo.example.invalid/logout')`)
			if tc.name == "disable account" {
				requireOIDC(t, c, "account disable lost its D4 correlation", `SELECT EXISTS (SELECT FROM audit_events a
					JOIN oidc_audit g USING(correlation_id,target_user_id) WHERE a.operation='account.disabled' AND g.operation='grant.revoked')`)
			}
		})
	}
}

func TestOIDCBindingConstraintsAndTransientCleanup(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execOIDC(t, c, oidcAccount+oidcRegistration+oidcConsent+oidcRequests+oidcExchange)
	assertPostgresCode(t, c, "23505", `INSERT INTO oidc_sessions(session_id,user_id,client_id) SELECT id,user_id,'demo' FROM sessions`)
	assertPostgresCode(t, c, "23505", `INSERT INTO oidc_tokens(digest,code_digest) SELECT decode(repeat('25',32),'hex'),digest FROM oidc_codes`)
	assertPostgresCode(t, c, "23514", `UPDATE oidc_grants SET scopes=ARRAY['openid','email']`)
	assertPostgresCode(t, c, "23514", `UPDATE oidc_requests SET scopes=ARRAY['openid','openid']`)
	assertPostgresCode(t, c, "23514", `UPDATE oidc_requests SET browser_digest=decode('ab','hex')`)
	assertPostgresCode(t, c, "23514", `UPDATE oidc_clients SET redirect_uris=ARRAY['https://elsewhere.example.invalid']`)
	assertPostgresCode(t, c, "23514", `INSERT INTO oidc_clients(id,name,redirect_uris,scopes,preauthorized,secret_digest)
		SELECT 'invalid',name,redirect_uris,ARRAY['openid','email'],true,secret_digest FROM oidc_clients`)
	execOIDC(t, c, `WITH u AS (INSERT INTO users(email,login_name,display_name) VALUES ('bob@example.invalid','bob','Bob') RETURNING id)
		INSERT INTO sessions(user_id,session_digest,expires_at) SELECT id,decode(repeat('02',32),'hex'),now()+interval '1 day' FROM u`)
	assertPostgresCode(t, c, "23503", `UPDATE oidc_requests r SET session_id=s.id FROM sessions s WHERE r.user_id<>s.user_id`)
	assertPostgresCode(t, c, "23503", `INSERT INTO oidc_sessions(session_id,user_id,client_id)
		SELECT s.id,g.user_id,g.client_id FROM sessions s JOIN oidc_grants g ON s.user_id<>g.user_id`)
	execOIDC(t, c, `UPDATE oidc_requests SET expires_at=clock_timestamp()-interval '1 second' WHERE reauth;
		DELETE FROM oidc_requests WHERE expires_at<=clock_timestamp(); DELETE FROM oidc_codes`)
	requireOIDC(t, c, "expiry cleanup deleted a live request or retained a derived token", `SELECT
		(SELECT count(*)=2 AND bool_and(NOT reauth) FROM oidc_requests) AND NOT EXISTS (SELECT FROM oidc_tokens)
		AND EXISTS (SELECT FROM oidc_sessions WHERE revoked_at IS NULL) AND NOT EXISTS (SELECT FROM oidc_outbox)`)
}

func TestOIDCAuditFailureRollsBackRevocation(t *testing.T) {
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	c := connect(t, dsn)
	execOIDC(t, c, oidcAccount+oidcRegistration+oidcConsent+oidcRequests)
	for _, text := range []string{"alice@example.invalid", "OTP=private", "client_secret=private", "code_verifier=private", "123456", "line\nbreak"} {
		assertPostgresCode(t, c, "23514", `WITH a AS (SELECT set_config('xca.reason',$1,true))
			UPDATE sessions SET revoked_at=clock_timestamp() FROM a`, text)
	}
	execOIDC(t, c, `CREATE FUNCTION reject_notification() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		RAISE EXCEPTION 'injected audit failure' USING ERRCODE='check_violation'; END $$;
		CREATE TRIGGER reject_notification BEFORE INSERT ON oidc_audit FOR EACH ROW
		WHEN (NEW.operation='logout.queued') EXECUTE FUNCTION reject_notification()`)
	assertPostgresCode(t, c, "23514", `UPDATE users SET status='disabled'`)
	requireOIDC(t, c, "audit failure left partially revoked state", `SELECT (SELECT status='active' FROM users)
		AND (SELECT revoked_at IS NULL FROM sessions) AND (SELECT revoked_at IS NULL FROM oidc_sessions)
		AND (SELECT revoked_at IS NULL FROM oidc_grants) AND (SELECT count(*) FROM oidc_requests)=3
		AND NOT EXISTS (SELECT FROM oidc_outbox) AND NOT EXISTS (SELECT FROM audit_events)
		AND NOT EXISTS (SELECT FROM oidc_audit WHERE operation LIKE '%.revoked')`)
}
