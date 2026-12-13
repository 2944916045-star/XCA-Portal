//go:build integration

package main

import (
	"encoding/json"
	"testing"
)

func TestOIDCProviderLifecycle(t *testing.T) {
	c := newOIDCCLI(t)
	ctx := t.Context()
	c.invoke(t, true, oidcMutation("rotate-key"))
	c.credential(t, oidcMutation("create", "--id", "app", "--name", "Campus", "--redirect-uri", "https://rp.example/callback", "--backchannel-uri", "https://rp.example/logout"))
	if _, err := c.db.Exec(ctx, `INSERT INTO users(email,login_name,display_name) VALUES ('pausetest@example.invalid','alice','Alice');
 INSERT INTO sessions(user_id,session_digest,expires_at) SELECT id,sha256(uuid_send(id)),now()+interval '1 hour' FROM users;
 INSERT INTO oidc_grants(user_id,client_id,scopes) SELECT id,'app','{openid}' FROM users;
 INSERT INTO oidc_sessions(session_id,user_id,client_id) SELECT id,user_id,'app' FROM sessions`); err != nil {
		t.Fatal(err)
	}
	status := func(state string, pending, failed int) {
		t.Helper()
		var v struct {
			State           string
			Pending, Failed int
		}
		if json.Unmarshal(c.invoke(t, true, []string{"provider-status"}), &v) != nil || v.State != state || v.Pending != pending || v.Failed != failed {
			t.Fatalf("provider status %+v", v)
		}
	}
	status("active", 0, 0)
	c.invoke(t, false, oidcMutation("decommission"))
	c.invoke(t, true, oidcMutation("pause"))
	status("paused", 1, 0)
	c.invoke(t, true, oidcMutation("resume"))
	status("active", 1, 0)
	var valid bool
	if err := c.db.QueryRow(ctx, `SELECT (SELECT revoked_at IS NULL FROM sessions) AND (SELECT revoked_at IS NULL FROM oidc_grants) AND NOT EXISTS (SELECT FROM oidc_sessions WHERE revoked_at IS NULL)`).Scan(&valid); err != nil || !valid {
		t.Fatal("pause lost consent or Portal session, or resurrected a sid")
	}
	c.invoke(t, true, oidcMutation("pause"))
	c.invoke(t, true, oidcMutation("decommission"))
	c.invoke(t, false, oidcMutation("resume"))
	c.invoke(t, false, oidcMutation("finalize"))
	status("draining", 1, 0)
	if _, err := c.db.Exec(ctx, `UPDATE oidc_outbox SET failed_at=now(),attempts=5`); err != nil {
		t.Fatal(err)
	}
	status("draining", 0, 1)
	c.invoke(t, false, oidcMutation("finalize"))
	c.invoke(t, true, oidcMutation("finalize-with-failures"))
	status("retired", 0, 1)
	c.invoke(t, false, oidcMutation("resume"))
	if err := c.db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM oidc_grants WHERE revoked_at IS NULL) AND NOT EXISTS(SELECT FROM oidc_clients WHERE enabled)
 AND NOT EXISTS (SELECT FROM oidc_outbox WHERE delivered_at IS NOT NULL) AND (SELECT count(*)=5 AND bool_and(actor_source='cli' AND operator='shift-one') FROM oidc_audit WHERE operation LIKE 'provider.%')`).Scan(&valid); err != nil || !valid {
		t.Fatal("decommission left trust, forged delivery or lost attribution")
	}
}
