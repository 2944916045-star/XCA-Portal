//go:build integration

package oidchttp

import (
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
)

func TestOIDCMaintenanceRetainsReplayEvidence(t *testing.T) {
	ctx := t.Context()
	db := logoutDatabase(t)
	registerLogoutClient(t, db, "https://rp.example/logout")
	expired := logoutSession(t, db)
	if _, err := db.Exec(ctx, `UPDATE sessions SET expires_at=now()-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	active := logoutSession(t, db)
	if _, err := db.Exec(ctx, `
		INSERT INTO oidc_requests(digest,browser_digest,client_id,redirect_uri,state,nonce,challenge,scopes,expires_at)
		SELECT sha256(uuid_send(gen_random_uuid())),sha256(uuid_send(gen_random_uuid())),'campus','https://rp.example/callback',
			'state','nonce',repeat('a',43),'{openid}',now()+delta FROM (VALUES (interval '-1 hour'),(interval '1 hour')) v(delta);
		INSERT INTO oidc_logouts(digest,browser_digest,client_id,redirect_uri,state,expires_at)
		SELECT digest,browser_digest,client_id,redirect_uri,state,expires_at FROM oidc_requests;
		INSERT INTO oidc_codes(digest,sid,redirect_uri,challenge,nonce,scopes,expires_at,used_at)
		SELECT sha256(uuid_send(gen_random_uuid())),sid,'https://rp.example/callback',repeat('a',43),n,'{openid}',
			now()-interval '1 minute', CASE WHEN n<>'unused' THEN now()-interval '2 minutes' END
		FROM oidc_sessions CROSS JOIN (VALUES ('expired'),('unused'),('redeemed')) v(n)
		WHERE session_id IN (SELECT id FROM sessions WHERE expires_at>now());
		INSERT INTO oidc_tokens(digest,code_digest,expires_at)
		SELECT sha256(uuid_send(gen_random_uuid())),digest,
			CASE WHEN nonce='expired' THEN now()-interval '1 minute' ELSE now()+interval '1 hour' END
		FROM oidc_codes WHERE used_at IS NOT NULL;
		INSERT INTO oidc_outbox(sid,client_id,uri,delivered_at,failed_at)
		SELECT gen_random_uuid(),'campus','https://rp.example/logout',d,f FROM (VALUES
			(now()-interval '2 days',NULL), (now(),NULL), (NULL,now()-interval '31 days'), (NULL,now())) v(d,f)`); err != nil {
		t.Fatal(err)
	}
	if err := cleanupOIDC(ctx, db, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	var retained bool
	err := db.QueryRow(ctx, `SELECT
		(SELECT count(*)=1 AND bool_and(expires_at>now()) FROM oidc_requests) AND
		(SELECT count(*)=1 AND bool_and(expires_at>now()) FROM oidc_logouts) AND
		(SELECT count(*)=1 AND bool_and(sid=$1 AND nonce='redeemed') FROM oidc_codes) AND
		(SELECT count(*)=1 AND bool_and(expires_at>now()) FROM oidc_tokens) AND
		(SELECT count(*)=1 AND bool_and(sid=$1) FROM oidc_sessions WHERE revoked_at IS NULL) AND
		(SELECT count(*)=1 AND bool_and(sid=$2) FROM oidc_sessions WHERE revoked_at IS NOT NULL) AND
		(SELECT count(*)=3 AND count(*) FILTER (WHERE sid=$2 AND delivered_at IS NULL AND failed_at IS NULL)=1
			AND count(delivered_at)=1 AND count(failed_at)=1 FROM oidc_outbox)`, active, expired).Scan(&retained)
	if err != nil || !retained {
		t.Fatalf("expiry missed a logout, lost a live flow or removed the code needed to revoke a replayed token: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE oidc_tokens SET expires_at=now()-interval '1 minute';
		UPDATE oidc_sessions SET revoked_at=now()-interval '2 days' WHERE revoked_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if err := cleanupOIDC(ctx, db, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	err = db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM oidc_codes) AND NOT EXISTS (SELECT FROM oidc_tokens)
		AND EXISTS (SELECT FROM oidc_sessions WHERE sid=$1)`, active).Scan(&retained)
	if err != nil || !retained {
		t.Fatalf("expired pair was retained or a session with pending notification was removed: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE oidc_outbox SET delivered_at=now() WHERE sid=$1`, active); err != nil {
		t.Fatal(err)
	}
	if err := cleanupOIDC(ctx, db, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	err = db.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM oidc_sessions WHERE sid=$1)
		AND EXISTS (SELECT FROM oidc_audit WHERE sid=$1 AND operation='logout.delivered')`, active).Scan(&retained)
	if err != nil || !retained {
		t.Fatalf("session cleanup failed or removed its audit trail: %v", err)
	}
}

func TestBackchannelAbandonedLease(t *testing.T) {
	ctx := t.Context()
	db := logoutDatabase(t)
	registerLogoutClient(t, db, "https://rp.example/logout")
	sid := logoutSession(t, db)
	if _, err := db.Exec(ctx, `UPDATE sessions SET revoked_at=now();
		UPDATE oidc_outbox SET attempts=5, next_attempt_at=now()+interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Environment: "test", OIDCIssuer: "https://portal.example", DependencyTimeout: 5 * time.Second}
	if worked, err := dispatchLogout(ctx, db, cfg); err != nil || worked {
		t.Fatalf("concurrent worker stole a live lease: %v", err)
	}
	if _, err := db.Exec(ctx, `UPDATE oidc_outbox SET next_attempt_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if worked, err := dispatchLogout(ctx, db, cfg); err != nil || !worked {
		t.Fatalf("expired lease was not reclaimed: %v", err)
	}
	var failed bool
	err := db.QueryRow(ctx, `SELECT failed_at IS NOT NULL AND delivered_at IS NULL AND attempts=5
		FROM oidc_outbox WHERE sid=$1`, sid).Scan(&failed)
	if err != nil || !failed {
		t.Fatalf("last abandoned lease did not become terminal without another send: %v", err)
	}
}
