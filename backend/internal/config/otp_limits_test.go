package config

import "testing"

func TestOTPLimitConfig(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"OTP_LIMIT_PER_IP", "1", true},
		{"OTP_LIMIT_PER_IP", "1001", false},
		{"OTP_LIMIT_PER_EMAIL", "20", true},
		{"OTP_LIMIT_PER_EMAIL", "0", false},
		{"OTP_DAILY_REQUEST_BUDGET", "100001", false},
		{"OTP_MONTHLY_MAIL_BUDGET", "310001", false},
		{"OTP_MONTHLY_MAIL_BUDGET", "1", true},
		{"OTP_DAILY_MAIL_BUDGET", "999", true},
		{"OTP_DAILY_MAIL_BUDGET", "+10", false},
	} {
		var c Config
		err := loadOTPLimits(&c, func(key string) (string, bool) { return tc.value, key == tc.name })
		if (err == nil) != tc.valid {
			t.Errorf("%s %q: %v", tc.name, tc.value, err)
		}
	}
	if got := (Config{}).EmailLimits(); got != (OTPLimits{PerIP: 30, PerEmail: 3, DailyRequestBudget: 3000, DailyMailBudget: 100, MonthlyMailBudget: 3000}) {
		t.Fatalf("unsafe default limits: %+v", got)
	}
}
