//go:build integration

package oidchttp

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestLogoutSignerRecoveryAndLeaseFencing(t *testing.T) {
	ctx := t.Context()
	db := logoutDatabase(t)
	other, err := pgxpool.NewWithConfig(ctx, db.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var sent atomic.Int32
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { sent.Add(1); w.WriteHeader(204) }))
	defer rp.Close()
	registerLogoutClient(t, db, rp.URL+"/logout")
	cfg := &config.Config{Environment: "test", OIDCIssuer: "https://portal.example", OIDCKey: make([]byte, 32), DependencyTimeout: 5 * time.Second}
	first := logoutSession(t, db)
	second := logoutSession(t, db)
	if _, err = db.Exec(ctx, `UPDATE sessions SET revoked_at=now()`); err != nil {
		t.Fatal(err)
	}
	noSigning := func() {
		t.Helper()
		if worked, err := dispatchLogout(ctx, db, cfg); worked || err == nil {
			t.Fatal("unusable signer spent a lease")
		}
	}
	noSigning()
	logoutSigner(t, db, cfg)
	cfg.OIDCKey[0]++
	noSigning()
	cfg.OIDCKey[0]--
	var intact bool
	if err = db.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(attempts=0 AND failed_at IS NULL AND delivered_at IS NULL) FROM oidc_outbox`).Scan(&intact); err != nil || !intact {
		t.Fatal("key outage consumed attempts")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var stale logoutJob
	if err = tx.QueryRow(ctx, `UPDATE oidc_outbox SET attempts=1,next_attempt_at=now()+interval '30 seconds' WHERE sid=$1 RETURNING id,attempts`, first).Scan(&stale.id, &stale.attempt); err != nil {
		t.Fatal(err)
	}
	if worked, err := dispatchLogout(ctx, other, cfg); err != nil || !worked {
		t.Fatalf("concurrent worker blocked on unrelated job: %v", err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if worked, err := dispatchLogout(ctx, other, cfg); err != nil || worked {
		t.Fatal("live lease stolen")
	}
	if _, err = db.Exec(ctx, `UPDATE oidc_outbox SET next_attempt_at=now()-interval '1 minute' WHERE sid=$1`, first); err != nil {
		t.Fatal(err)
	}
	if worked, err := dispatchLogout(ctx, other, cfg); err != nil || !worked {
		t.Fatalf("restart did not reclaim lease: %v", err)
	}
	if stale.finish(ctx, db, logoutResult{status: 503, retry: true}) == nil {
		t.Fatal("old owner acknowledged newer lease")
	}
	if err = db.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(delivered_at IS NOT NULL AND failed_at IS NULL AND attempts=CASE WHEN sid=$1 THEN 2 ELSE 1 END) FROM oidc_outbox WHERE sid IN ($1,$2)`, first, second).Scan(&intact); err != nil || !intact || sent.Load() != 2 {
		t.Fatalf("backlog delivery or lease count invalid: %v", err)
	}
}
