package activity

import (
	"math"
	"net/netip"
	"sync"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

const (
	pulseLimiterMaxBuckets = 8192
	pulseLimiterIdleTTL    = 10 * time.Minute
)

type pulseBucket struct {
	tokens float64
	last   time.Time
}

// pulseLimiter provides bounded-memory, unified Pulse challenge throttling across all verification endpoints.
// pulseLimiter 在所有挑战验证入口间执行统一限流，并保持确定内存上限与校园 NAT 并发吞吐。
type pulseLimiter struct {
	mu         sync.Mutex
	maxBuckets int
	buckets    map[string]*pulseBucket
}

func newPulseLimiter() *pulseLimiter {
	return &pulseLimiter{
		maxBuckets: pulseLimiterMaxBuckets,
		buckets:    make(map[string]*pulseBucket),
	}
}

func (l *pulseLimiter) evictIfFull(now time.Time) {
	if len(l.buckets) < l.maxBuckets {
		return
	}
	cutoff := now.Add(-pulseLimiterIdleTTL)
	for k, b := range l.buckets {
		if b.last.Before(cutoff) {
			delete(l.buckets, k)
		}
	}
	// If memory is still at the hard cap under churn, evict the oldest buckets deterministically.
	// 若高频打点下仍达容量硬上限，按最久未活跃顺序确定性驱逐，防止内存无界增长。
	for len(l.buckets) >= l.maxBuckets {
		var oldestKey string
		var oldestTime time.Time
		first := true
		for k, b := range l.buckets {
			if first || b.last.Before(oldestTime) {
				oldestKey = k
				oldestTime = b.last
				first = false
			}
		}
		if first {
			break
		}
		delete(l.buckets, oldestKey)
	}
}

func (l *pulseLimiter) allowKey(key string, ratePerSec, burst float64, now time.Time) int {
	b := l.buckets[key]
	if b == nil {
		l.evictIfFull(now)
		b = &pulseBucket{tokens: burst, last: now}
		l.buckets[key] = b
	} else {
		elapsed := now.Sub(b.last).Seconds()
		if elapsed > 0 {
			b.tokens = min(burst, b.tokens+elapsed*ratePerSec)
			b.last = now
		}
	}
	if b.tokens < 1 {
		return max(1, int(math.Ceil((1-b.tokens)/ratePerSec)))
	}
	b.tokens -= 1
	return 0
}

func normalizeSourceIP(ip netip.Addr) string {
	if !ip.IsValid() {
		return ""
	}
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

type pulseAttemptSpec struct {
	UserID       string
	ActivityRef  string // activity UUID or slug (normalized, never empty)
	CheckpointID string // checkpoint UUID or "*" when omitted
	IP           netip.Addr
	HasChallenge bool
	IsCode       bool
}

// AdmitAttempt enforces unified cross-endpoint limits so switching routes, omitting checkpoints,
// or probing unknown targets cannot bypass throttling while preserving shared campus-NAT check-in capacity.
// AdmitAttempt 在上下文查询、口令校验、Passkey 证明与签到提交间共享统一配额，同时保障校园网共享出口的正常签到吞吐。
func (l *pulseLimiter) AdmitAttempt(spec pulseAttemptSpec, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()

	target := spec.ActivityRef
	if target == "" {
		target = "*"
	}
	cp := spec.CheckpointID
	if cp == "" {
		cp = "*"
	}
	source := normalizeSourceIP(spec.IP)

	if spec.UserID != "" {
		if spec.IsCode {
			// Tight per-account manual-code budget shared across all routes and missing/fake checkpoints.
			// 单账户手动口令跨接口、跨节点共享严格配额，阻止通过切换接口或省略节点绕过限流。
			if retry := l.allowKey("acct_code_all|"+spec.UserID, 0.12, 6.0, now); retry > 0 {
				return retry
			}
			if retry := l.allowKey("acct_code|"+spec.UserID+"|"+target+"|"+cp, 0.08, 5.0, now); retry > 0 {
				return retry
			}
		} else if spec.HasChallenge {
			if retry := l.allowKey("acct_qr_all|"+spec.UserID, 0.35, 12.0, now); retry > 0 {
				return retry
			}
			if retry := l.allowKey("acct_qr|"+spec.UserID+"|"+target+"|"+cp, 0.25, 8.0, now); retry > 0 {
				return retry
			}
		} else {
			if retry := l.allowKey("acct_ctx|"+spec.UserID, 1.0, 20.0, now); retry > 0 {
				return retry
			}
		}
	} else if source != "" {
		// Anonymous callers have a strict source limit to block unauthenticated slug/challenge probing.
		// 匿名请求受严格来源配额约束，阻断未登录状态下的活动或挑战探测。
		rate, burst := 0.25, 12.0
		if spec.HasChallenge {
			rate, burst = 0.08, 5.0
		}
		if retry := l.allowKey("anon_ip|"+source, rate, burst, now); retry > 0 {
			return retry
		}
	}

	if source != "" {
		// Generous shared-exit allowance for valid campus Wi-Fi check-in traffic.
		// 为校园网共享出口保留宽松正常流量配额，避免误封同场活动合法参与者。
		if retry := l.allowKey("ip_traffic|"+source+"|"+target, 5.0, 150.0, now); retry > 0 {
			return retry
		}
	}
	return 0
}

// buildFailureRules constructs durable PostgreSQL rate-limit rules applied ONLY to failed/invalid attempts.
// buildFailureRules 构建仅针对无效挑战尝试的 PostgreSQL 持久限流规则，兼容进程重启与多实例。
func buildFailureRules(spec pulseAttemptSpec) []authorization.PulseRateRule {
	target := spec.ActivityRef
	if target == "" {
		target = "*"
	}
	source := normalizeSourceIP(spec.IP)
	var rules []authorization.PulseRateRule
	if spec.UserID != "" {
		acctMax := 12
		targetMax := 8
		if spec.IsCode {
			acctMax = 8
			targetMax = 5
		}
		rules = append(rules,
			authorization.PulseRateRule{
				Scope:   "pulse_fail_acct",
				Subject: spec.UserID,
				Window:  5 * time.Minute,
				Max:     acctMax,
			},
			authorization.PulseRateRule{
				Scope:   "pulse_fail_acct_target",
				Subject: spec.UserID + "|" + target,
				Window:  5 * time.Minute,
				Max:     targetMax,
			},
		)
	}
	if source != "" {
		ipMax := 40
		if spec.UserID == "" {
			ipMax = 10
		}
		rules = append(rules, authorization.PulseRateRule{
			Scope:   "pulse_fail_ip",
			Subject: source,
			Window:  5 * time.Minute,
			Max:     ipMax,
		})
	}
	return rules
}
