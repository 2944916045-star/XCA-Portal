package emailcode

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	MailDailyScope   = "otp_mail_daily"
	MailMonthlyScope = "otp_mail_monthly"
)

func (s *Service) admitDelivery(parent context.Context, flow string) bool {
	ctx, cancel := context.WithTimeout(parent, s.confirmationTimeout)
	defer cancel()
	allowed, err := s.reserveDelivery(ctx, flow)
	if err != nil && s.logger != nil && parent.Err() == nil {
		s.logger.Warn("mail quota reservation failed")
	}
	return err == nil && allowed
}

// reserveDelivery charges both windows atomically before calling the provider.
// reserveDelivery 调用邮件服务商前原子预占两个窗口的额度。
func (s *Service) reserveDelivery(ctx context.Context, flow string) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(context.Background())
	var now time.Time
	var active bool
	if err := tx.QueryRow(ctx, `SELECT statement_timestamp(), EXISTS (
    SELECT 1 FROM email_challenges WHERE flow_id = $1 AND used_at IS NULL AND expires_at > statement_timestamp()
    AND (user_id IS NOT NULL OR invitation_id IS NOT NULL)
 )`, flow).Scan(&now, &active); err != nil || !active {
		return false, err
	}
	now = now.UTC()
	day := now.Truncate(24 * time.Hour)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	zero := make([]byte, 32)

	// Carry the legacy daily count as a conservative bound only until the UTC day ends.
	// 仅在升级当天沿用旧计数作为保守上界。
	var legacy int
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT count FROM auth_rate_limits
   WHERE scope = 'otp_daily' AND subject_digest = $1 AND window_start = $2), 0)`, zero, day).Scan(&legacy); err != nil {
		return false, err
	}
	for _, limit := range []struct {
		scope        string
		start, until time.Time
		cap          int
	}{
		{MailDailyScope, day, day.Add(24 * time.Hour), s.limits.DailyMailBudget - legacy},
		{MailMonthlyScope, month, month.AddDate(0, 1, 0), s.limits.MonthlyMailBudget},
	} {
		if limit.cap <= 0 {
			return false, nil
		}
		var value int
		err := tx.QueryRow(ctx, `INSERT INTO auth_rate_limits(scope, subject_digest, window_start, expires_at, count)
   VALUES ($1, $2, $3, $4, 1)
   ON CONFLICT (scope, subject_digest, window_start) DO UPDATE SET count = auth_rate_limits.count + 1
   WHERE auth_rate_limits.count < $5 RETURNING count`, limit.scope, zero, limit.start, limit.until, limit.cap).Scan(&value)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}
