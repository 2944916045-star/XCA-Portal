//go:build integration

package emailcode

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/mail"
)

func TestMailQuotaIsSeparateFromRequestAdmission(t *testing.T) {
	for _, tc := range []struct {
		label      string
		day, month int
	}{
		{"daily", 1, 4},
		{"monthly", 4, 1},
	} {
		t.Run(tc.label, func(t *testing.T) {
			env := setupIntegration(t)
			env.cfg.OTPLimits.DailyMailBudget = tc.day
			env.cfg.OTPLimits.MonthlyMailBudget = tc.month
			env.cfg.DependencyTimeout = time.Second
			env.cfg.SMTPTimeout = time.Second
			var deliveries atomic.Int32
			sender := senderFunc(func(context.Context, mail.Message) error {
				deliveries.Add(1)
				return nil
			})
			svc, err := New(context.Background(), env.pool, env.cfg, sender, nil, 16)
			if err != nil {
				t.Fatal(err)
			}
			defer svc.Close()

			for i := range 4 {
				request(t, svc, fmt.Sprintf("guest-%d@example.invalid", i), "", "192.0.2.42")
			}
			for i := range 3 {
				email := testEmail(t)
				_, token := createInvitation(t, env, email, fmt.Sprintf("budget-%d", i))
				ch := request(t, svc, email, token, "192.0.2.42")
				if ch.RetryAfterSeconds != 60 {
					t.Fatalf("unexpected public cooldown: %+v", ch)
				}
			}
			poll(t, func() bool { return len(svc.slots) == 0 })
			if got := deliveries.Load(); got != 1 {
				t.Fatalf("SMTP calls=%d, want 1", got)
			}
			for scope, want := range map[string]int{RequestDailyScope: 7, MailDailyScope: 1, MailMonthlyScope: 1} {
				var count int
				err := env.pool.QueryRow(context.Background(), `SELECT count FROM auth_rate_limits WHERE scope = $1`, scope).Scan(&count)
				if err != nil || count != want {
					t.Fatalf("%s count=%d, want %d: %v", scope, count, want, err)
				}
			}
		})
	}
}

func TestSMTPFailureDoesNotRefundDeliveryReservation(t *testing.T) {
	env := setupIntegration(t)
	env.cfg.OTPLimits.DailyMailBudget = 1
	env.cfg.OTPLimits.MonthlyMailBudget = 1
	env.cfg.DependencyTimeout = 700 * time.Millisecond
	env.cfg.SMTPTimeout = 700 * time.Millisecond
	var calls atomic.Int32
	svc, err := New(context.Background(), env.pool, env.cfg, senderFunc(func(context.Context, mail.Message) error {
		calls.Add(1)
		return errors.New("sender did not confirm submission")
	}), nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	for i := range 2 {
		email := testEmail(t)
		_, token := createInvitation(t, env, email, fmt.Sprintf("mail-uncertain-%d", i))
		request(t, svc, email, token, "192.0.2.50")
	}
	poll(t, func() bool { return len(svc.slots) == 0 })
	if got := calls.Load(); got != 1 {
		t.Fatalf("SMTP calls=%d after a failure, want 1", got)
	}
}
