//go:build integration

package emailcode

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/mail"
)

func TestSlowSMTPDoesNotUseTheDatabaseTimeout(t *testing.T) {
	env := setupIntegration(t)
	env.cfg.DependencyTimeout = 300 * time.Millisecond
	env.cfg.SMTPTimeout = 2 * time.Second
	sender := senderFunc(func(ctx context.Context, _ mail.Message) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(400 * time.Millisecond):
			return nil
		}
	})
	svc, err := New(context.Background(), env.pool, env.cfg, sender, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	email := testEmail(t)
	_, token := createInvitation(t, env, email, "slow-delivery-user")
	flow := request(t, svc, email, token, "192.0.2.20")
	waitDelivered(t, env.pool, flow.FlowID)
}

func TestSMTPFailureLogsOnlyClassificationAndDoesNotRetry(t *testing.T) {
	env := setupIntegration(t)
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	env.cfg.SMTPTimeout = 300 * time.Millisecond
	env.cfg.DependencyTimeout = 300 * time.Millisecond
	var attempts atomic.Int32
	sender := senderFunc(func(_ context.Context, message mail.Message) error {
		attempts.Add(1)
		return errors.New("private SMTP response: " + message.To + " " + message.Code)
	})
	svc, err := New(context.Background(), env.pool, env.cfg, sender, logger, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	email := testEmail(t)
	_, token := createInvitation(t, env, email, "failed-delivery-user")
	flow := request(t, svc, email, token, "192.0.2.21")
	poll(t, func() bool { return len(svc.slots) == 0 })
	svc.Close()
	if attempts.Load() != 1 {
		t.Fatal("SMTP delivery was not attempted exactly once")
	}
	log := output.String()
	if !strings.Contains(log, `"stage":"transport","reason":"failed"`) ||
		strings.Contains(log, "private SMTP response") || strings.Contains(log, email) || strings.Contains(log, flow.FlowID) {
		t.Fatal("SMTP failure log was not sanitized")
	}
	var delivered bool
	err = env.pool.QueryRow(context.Background(), `SELECT delivered_at IS NOT NULL FROM email_challenges WHERE flow_id = $1`, flow.FlowID).Scan(&delivered)
	if err != nil || delivered {
		t.Fatal("failed delivery was marked delivered")
	}
}
