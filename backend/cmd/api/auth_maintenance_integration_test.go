//go:build integration

package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/testdb"
	"github.com/XAUFE-CA/XCA-Portal/backend/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAuthMaintenanceRetainsLiveState(t *testing.T) {
	ctx := context.Background()
	dsn := testdb.New(t)
	if err := migrations.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	_, err = pool.Exec(ctx, `
  INSERT INTO auth_rate_limits(scope, subject_digest, window_start, count, expires_at)
  VALUES ('expired', decode(repeat('ab', 32), 'hex'), now() - interval '1 hour', 1, now() - interval '1 minute'),
  ('live', decode(repeat('cd', 32), 'hex'), now(), 1, now() + interval '1 minute');
  INSERT INTO email_challenges(flow_id, email, otp_digest, key_version, expires_at, created_at)
  VALUES ('expired', 'test@example.invalid', decode(repeat('ab', 32), 'hex'), 1, now() - interval '1 minute', now() - interval '10 minutes'),
  ('live', 'test@example.invalid', decode(repeat('cd', 32), 'hex'), 1, now() + interval '1 minute', now());
 `)
	if err != nil {
		t.Fatal(err)
	}
	authMaintenanceOnce(ctx, pool, 5*time.Second, (config.Config{}).EmailLimits(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	var limits, challenges string
	err = pool.QueryRow(ctx, `SELECT COALESCE((SELECT string_agg(scope, ',') FROM auth_rate_limits), ''),
  COALESCE((SELECT string_agg(flow_id, ',') FROM email_challenges), '')`).Scan(&limits, &challenges)
	if err != nil || limits != "live" || challenges != "live" {
		t.Fatalf("unexpected maintenance result: limits=%q challenges=%q: %v", limits, challenges, err)
	}
}
