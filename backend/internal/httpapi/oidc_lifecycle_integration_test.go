//go:build integration

package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/oidcstore"
	"github.com/jackc/pgx/v5"
)

func (f *opFixture) fence(query string) pgx.Tx {
	f.Helper()
	ctx := f.Context()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err = tx.Exec(ctx, query); err != nil {
		f.Fatal(err)
	}
	return tx
}

func (f *opFixture) releaseWaiters(tx pgx.Tx, want int) {
	f.Helper()
	ctx, cancel := context.WithTimeout(f.Context(), 3*time.Second)
	defer cancel()
	for {
		var n int
		err := tx.QueryRow(ctx, `WITH RECURSIVE blocked(pid) AS (SELECT pg_backend_pid() UNION
  SELECT l.pid FROM pg_locks l JOIN blocked b ON b.pid=ANY(pg_blocking_pids(l.pid)) WHERE NOT l.granted)
  SELECT count(*)-1 FROM blocked`).Scan(&n)
		if err != nil {
			f.Fatalf("waiting for %d blocked requests: %v", want, err)
		}
		if n >= want {
			break
		}
	}
	if err := tx.Commit(ctx); err != nil {
		f.Fatal(err)
	}
}

func TestOIDCPauseFencesExchangeAndResume(t *testing.T) {
	f := newOP(t)
	f.rotate()
	ctx := t.Context()
	if err := oidcstore.CheckConfiguration(ctx, f.pool, f.server.URL); err != nil {
		t.Fatal(err)
	}
	if oidcstore.CheckConfiguration(ctx, f.pool, "") == nil || oidcstore.CheckConfiguration(ctx, f.pool, "https://other.invalid") == nil {
		t.Fatal("configuration removal or issuer change accepted while live")
	}
	access, _ := f.tokens(f.code("openid"))
	pending := f.code("openid")
	q := authParams()
	q.Set("prompt", "login")
	flow := f.flow(f.authorize(q, f.cookie), "consent")
	tx := f.fence(`SELECT * FROM oidc_provider FOR UPDATE`)
	if err := audit.AttributeCLI(ctx, tx, "qa", "provider maintenance"); err != nil {
		t.Fatal(err)
	}
	if _, err := oidcstore.Transition(ctx, tx, "pause", f.server.URL, f.key); err != nil {
		t.Fatal(err)
	}
	replies := make(chan *httptest.ResponseRecorder, 2)
	go func() { replies <- f.redeem(pending, proof, callbackURL, f.secret) }()
	go func() { replies <- f.authorize(authParams(), f.cookie) }()
	f.releaseWaiters(tx, 2)
	for range 2 {
		w := <-replies
		if w.Code == 302 {
			if redirectParams(t, w.Header().Get("Location"), callbackURL).Get("error") != "temporarily_unavailable" {
				t.Fatal("authorization bypassed pause")
			}
		} else {
			expectStatus(t, w, 503)
		}
	}
	f.info(access, 401)
	f.mutate(func(ctx context.Context, tx pgx.Tx) error {
		_, err := oidcstore.Transition(ctx, tx, "resume", f.server.URL, f.key)
		return err
	})
	f.info(access, 401)
	expectStatus(t, f.redeem(pending, proof, callbackURL, f.secret), 400)
	expectStatus(t, f.call(f.decision(flow, true)), 409)
	fresh, _ := f.tokens(f.code("openid"))
	f.info(fresh, 200)
}
