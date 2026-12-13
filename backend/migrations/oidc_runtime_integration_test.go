//go:build integration

package migrations_test

import (
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5"
)

func TestOIDCOperatorAndRuntimeBoundaries(t *testing.T) {
	dsn := testdb.New(t)
	owner := connect(t, dsn)
	runtime := migrateWithRuntimeLogin(t, owner, dsn)
	operator, role := isolatedLogin(t, owner, "_operator")
	execOIDC(t, owner, `GRANT SELECT,INSERT,UPDATE ON oidc_clients,oidc_keys TO `+role)
	execOIDC(t, owner, `GRANT SELECT,UPDATE(state) ON oidc_provider TO `+role)
	requireOIDC(t, runtime, "runtime cannot take the issuance fence", `SELECT state='active' FROM oidc_provider FOR SHARE`)
	assertPostgresCode(t, runtime, "42501", `UPDATE oidc_provider SET state='paused'`)
	assertPostgresCode(t, runtime, "42501", `DELETE FROM oidc_provider`)
	assertPostgresCode(t, operator, "42501", `DELETE FROM oidc_provider`)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*pgx.Conn{runtime, operator} {
		requireOIDC(t, c, "non-owner login can reach the provider recorder or private audit", `SELECT
			NOT has_table_privilege('oidc_audit','SELECT,INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER,REFERENCES')
			AND NOT has_function_privilege('oidc_audit_change()', 'EXECUTE') AND NOT has_function_privilege('oidc_revoke()', 'EXECUTE')`)
		for _, query := range []string{`SELECT * FROM oidc_audit`, `INSERT INTO oidc_audit DEFAULT VALUES`,
			`UPDATE oidc_audit SET reason='rewrite'`, `DELETE FROM oidc_audit`, `TRUNCATE oidc_audit`,
			`ALTER TABLE oidc_audit DISABLE TRIGGER oidc_audit_immutable`, `ALTER TABLE oidc_clients DISABLE TRIGGER oidc_revoke_client`} {
			assertPostgresCode(t, c, "42501", query)
		}
	}
	assertPostgresCode(t, operator, "42501", `SELECT * FROM users`)
	assertPostgresCode(t, operator, "42501", `UPDATE oidc_grants SET revoked_at=now()`)
	assertPostgresCode(t, runtime, "42501", oidcRegistration)
	assertPostgresCode(t, runtime, "42501", `UPDATE oidc_clients SET enabled=false`)
	assertPostgresCode(t, runtime, "42501", `UPDATE oidc_keys SET private_key=NULL`)
	assertPostgresCode(t, runtime, "42501", `INSERT INTO oidc_outbox DEFAULT VALUES`)

	const attribution = `SELECT set_config('xca.operator','issuer operator',true), set_config('xca.reason','approved registration',true);`
	execOIDC(t, operator, attribution+oidcRegistration+`INSERT INTO oidc_keys(kid,issuer,public_key,private_key)
		VALUES ('_key','https://portal.example.invalid',decode('30','hex'),decode(repeat('ab',32),'hex'))`)
	assertPostgresCode(t, operator, "23505", `INSERT INTO oidc_keys(kid,issuer,public_key,private_key)
		SELECT 'other',issuer,public_key,private_key FROM oidc_keys`)
	assertPostgresCode(t, operator, "23514", `UPDATE oidc_keys SET retired_at=now()`)
	assertPostgresCode(t, runtime, "23514", `UPDATE oidc_clients SET id='replacement'`)
	assertPostgresCode(t, runtime, "23514", `UPDATE oidc_keys SET kid='replacement'`)
	requireOIDC(t, runtime, "runtime cannot lock active registration and signer", `SELECT c.enabled AND k.private_key IS NOT NULL
		FROM oidc_clients c CROSS JOIN oidc_keys k FOR SHARE OF c,k`)
	execOIDC(t, runtime, oidcAccount+`CREATE TEMP TABLE oidc_audit(id integer);
		SELECT set_config('xca.actor_id',id::text,true),set_config('xca.reason','application consent',true) FROM users;`+
		oidcConsent+`DROP TABLE pg_temp.oidc_audit`)
	execOIDC(t, operator, attribution+`UPDATE oidc_clients SET secret_digest=decode(repeat('bb',32),'hex'),
		secret_version=secret_version+1,rotated_at=clock_timestamp();
		UPDATE oidc_keys SET retired_at=clock_timestamp(),private_key=NULL;
		UPDATE oidc_keys SET revoked_at=clock_timestamp()`)
	requireOIDC(t, runtime, "ordinary secret rotation invalidated consent", `SELECT
		(SELECT revoked_at IS NULL FROM oidc_grants) AND (SELECT revoked_at IS NULL FROM oidc_sessions)
		AND NOT EXISTS (SELECT FROM oidc_outbox)`)
	execOIDC(t, operator, attribution+`CREATE TEMP TABLE oidc_grants(id integer);
		UPDATE oidc_clients SET enabled=false; DROP TABLE pg_temp.oidc_grants`)
	requireOIDC(t, owner, "wrong audit actor, target, correlation, key version or private data", `SELECT
		count(*) FILTER (WHERE operation='client.created' AND client_id='demo' AND secret_version=1)=1
		AND count(*) FILTER (WHERE operation='client.secret_rotated' AND secret_version=2)=1
		AND count(*) FILTER (WHERE operation IN ('key.activated','key.retired','key.revoked') AND kid='_key' AND actor_source='cli')=3
		AND count(*) FILTER (WHERE operation IN ('grant.granted','session.created') AND actor_source='web' AND actor_id=u.id
			AND target_user_id=u.id AND operator IS NULL AND reason='application consent')=2
		AND count(*) FILTER (WHERE operation='grant.granted' AND scopes=ARRAY['openid','profile'])=1
		AND count(*) FILTER (WHERE operation IN ('client.disabled','grant.revoked','session.revoked','logout.queued') AND actor_source='cli'
			AND operator='issuer operator' AND actor_id IS NULL AND correlation_id=(SELECT correlation_id FROM oidc_audit WHERE operation='client.disabled'))=4
		AND bool_and(to_jsonb(a)::text NOT LIKE '%example.invalid%' AND to_jsonb(a)::text NOT LIKE '%'||repeat('ab',32)||'%'
			AND to_jsonb(a)::text NOT LIKE '%'||repeat('aa',32)||'%' AND to_jsonb(a)::text NOT LIKE '%'||repeat('bb',32)||'%')
		AND NOT EXISTS (SELECT FROM audit_events) FROM oidc_audit a CROSS JOIN users u`)
	for _, query := range []string{`UPDATE oidc_audit SET reason='rewrite'`, `DELETE FROM oidc_audit`, `TRUNCATE oidc_audit`} {
		assertPostgresCode(t, owner, "23514", query)
	}
	assertPostgresCode(t, runtime, "23514", `DELETE FROM oidc_outbox`)
	assertPostgresCode(t, runtime, "23514", `UPDATE oidc_outbox SET uri='https://elsewhere.example.invalid/logout'`)
	execOIDC(t, runtime, `UPDATE oidc_outbox SET next_attempt_at=clock_timestamp()+interval '30 seconds';
		UPDATE oidc_outbox SET attempts=attempts+1,next_attempt_at=clock_timestamp()+interval '1 minute';
		UPDATE oidc_outbox SET attempts=attempts+1,delivered_at=clock_timestamp()`)
	assertPostgresCode(t, runtime, "23514", `UPDATE oidc_outbox SET delivered_at=NULL`)
	execOIDC(t, runtime, `DELETE FROM oidc_outbox WHERE delivered_at IS NOT NULL`)
	requireOIDC(t, owner, "a lease became an attempt or cleanup removed delivery history", `SELECT
		count(*) FILTER (WHERE operation='logout.retried')=1 AND count(*) FILTER (WHERE operation='logout.delivered'
		AND actor_source='system' AND operator IS NULL AND actor_id IS NULL AND attempts=2)=1
		AND NOT EXISTS (SELECT FROM oidc_outbox) FROM oidc_audit`)
}
