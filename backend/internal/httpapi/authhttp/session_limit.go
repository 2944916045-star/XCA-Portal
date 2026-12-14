package authhttp

import (
	"math"
	"net/netip"
	"sync"
	"time"
)

const (
	sessionSourceRate    = 6
	sessionSourceBurst   = 24
	sessionInstanceRate  = 150
	sessionInstanceBurst = 300
	sessionSourceCap     = 4096
	sessionSourceIdle    = 2 * time.Minute
	sessionSweepInterval = 30 * time.Second
)

type requestBucket struct {
	at      time.Time
	credits float64
}

func (b requestBucket) consume(now time.Time, rate, burst float64) (requestBucket, int) {
	credits := burst
	if !b.at.IsZero() {
		credits = min(burst, b.credits+max(0, now.Sub(b.at).Seconds())*rate)
	}
	if credits < 1 {
		return b, max(1, int(math.Ceil((1-credits)/rate)))
	}
	return requestBucket{at: now, credits: credits - 1}, 0
}

// SessionBudget shares the bounded HTTP budget policy without sharing counters.
// SessionBudget 复用有上限的 HTTP 限流策略而不共用计数。
type SessionBudget struct{ limit sessionLimit }

func (b *SessionBudget) Admit(ip netip.Addr, now time.Time) int { return b.limit.admit(ip, now) }

type sessionLimit struct {
	mu        sync.Mutex
	sources   map[netip.Prefix]requestBucket
	instance  requestBucket
	nextSweep time.Time
}

func sessionSource(ip netip.Addr) netip.Prefix {
	ip = ip.Unmap()
	if ip.Is4() {
		return netip.PrefixFrom(ip, 32)
	}
	return netip.PrefixFrom(ip, 64).Masked()
}

func (l *sessionLimit) admit(ip netip.Addr, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sources == nil {
		l.sources = make(map[netip.Prefix]requestBucket)
	}
	if !now.Before(l.nextSweep) {
		for source, bucket := range l.sources {
			if now.Sub(bucket.at) >= sessionSourceIdle {
				delete(l.sources, source)
			}
		}
		l.nextSweep = now.Add(sessionSweepInterval)
	}

	key := sessionSource(ip)
	source, known := l.sources[key]
	if !known && len(l.sources) >= sessionSourceCap {
		return int(sessionSweepInterval / time.Second)
	}
	source, sourceRetry := source.consume(now, sessionSourceRate, sessionSourceBurst)
	instance, instanceRetry := l.instance.consume(now, sessionInstanceRate, sessionInstanceBurst)
	if wait := max(sourceRetry, instanceRetry); wait != 0 {
		return wait
	}
	l.sources[key] = source
	l.instance = instance
	return 0
}
