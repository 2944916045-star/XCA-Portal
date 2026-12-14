package config

import "strconv"

type OTPLimits struct {
	PerIP, PerEmail                                        int
	DailyRequestBudget, DailyMailBudget, MonthlyMailBudget int
}

func (c Config) EmailLimits() OTPLimits {
	limits := c.OTPLimits
	if limits.PerIP == 0 {
		limits.PerIP = 30
	}
	if limits.PerEmail == 0 {
		limits.PerEmail = 3
	}
	if limits.DailyRequestBudget == 0 {
		limits.DailyRequestBudget = 3000
	}
	if limits.DailyMailBudget == 0 {
		limits.DailyMailBudget = 100
	}
	if limits.MonthlyMailBudget == 0 {
		limits.MonthlyMailBudget = 3000
	}
	return limits
}

// loadOTPLimits bounds each counter and retains conservative defaults.
// loadOTPLimits 限制计数器配置范围，并保留保守的默认值。
func loadOTPLimits(c *Config, lookup func(string) (string, bool)) error {
	c.OTPLimits = c.EmailLimits()
	for _, item := range []struct {
		name string
		dest *int
		max  int
	}{
		{"OTP_LIMIT_PER_IP", &c.OTPLimits.PerIP, 1000},
		{"OTP_LIMIT_PER_EMAIL", &c.OTPLimits.PerEmail, 20},
		{"OTP_DAILY_REQUEST_BUDGET", &c.OTPLimits.DailyRequestBudget, 100000},
		{"OTP_DAILY_MAIL_BUDGET", &c.OTPLimits.DailyMailBudget, 10000},
		{"OTP_MONTHLY_MAIL_BUDGET", &c.OTPLimits.MonthlyMailBudget, 310000},
	} {
		raw, ok := lookup(item.name)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > item.max || strconv.Itoa(n) != raw {
			return invalid(item.name)
		}
		*item.dest = n
	}
	return nil
}
