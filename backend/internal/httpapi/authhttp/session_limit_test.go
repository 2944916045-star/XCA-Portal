package authhttp

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

func TestSessionLimitHTTPUsesOnlyTrustedSource(t *testing.T) {
	cfg := &config.Config{
		MaxBodyBytes:   1024,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	}
	h := New(nil, nil, false, cfg, transport.NewSessionCookie(false, time.Hour)).(*handler)
	check := func(peer, source string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, SessionPath, nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-For", source)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("session status=%d want=%d cache=%q", rec.Code, want, rec.Header().Get("Cache-Control"))
		}
		if want == http.StatusTooManyRequests {
			retry, err := strconv.Atoi(rec.Header().Get("Retry-After"))
			if err != nil || retry < 1 || !strings.Contains(rec.Body.String(), `"code":"rate_limited"`) {
				t.Fatalf("invalid rate-limit response: %q %q", rec.Header().Get("Retry-After"), rec.Body)
			}
		}
	}
	check("192.0.2.1:1234", "198.51.100.1", http.StatusOK)
	now := time.Now().Add(time.Minute)
	for range sessionSourceBurst {
		if wait := h.sessionLimit.admit(netip.MustParseAddr("192.0.2.1"), now); wait != 0 {
			t.Fatalf("test source could not consume its burst: %d", wait)
		}
	}
	check("192.0.2.1:1234", "198.51.100.2", http.StatusTooManyRequests)
	check("10.0.0.1:1234", "198.51.100.2", http.StatusOK)
}

func TestSessionLimitSourceBurstAndRefill(t *testing.T) {
	var limit sessionLimit
	now := time.Unix(60, 0)
	first := netip.MustParseAddr("2001:db8::1")
	other := netip.MustParseAddr("2001:db8::2")
	for range sessionSourceBurst {
		if wait := limit.admit(first, now); wait != 0 {
			t.Fatalf("source rejected inside burst: %d", wait)
		}
	}
	if wait := limit.admit(other, now); wait != 1 {
		t.Fatalf("same subnet Retry-After=%d", wait)
	}
	if wait := limit.admit(other, now.Add(time.Second)); wait != 0 {
		t.Fatalf("source budget did not refill: %d", wait)
	}
}

func TestSessionLimitAggregateAndSourceCapacity(t *testing.T) {
	var limit sessionLimit
	now := time.Unix(60, 0)
	for i := range sessionInstanceBurst + 1 {
		ip := netip.AddrFrom4([4]byte{192, 0, byte(i >> 8), byte(i)})
		want := 0
		if i == sessionInstanceBurst {
			want = 1
		}
		if wait := limit.admit(ip, now); wait != want {
			t.Fatalf("instance admission %d: wait=%d want=%d", i, wait, want)
		}
	}
	var bounded sessionLimit
	for i := range sessionSourceCap {
		ip := netip.AddrFrom4([4]byte{192, 0, byte(i >> 8), byte(i)})
		if wait := bounded.admit(ip, now.Add(time.Duration(i)*10*time.Millisecond)); wait != 0 {
			t.Fatalf("unexpected source admission refusal: %d", wait)
		}
	}
	unknown := netip.MustParseAddr("192.0.32.1")
	if wait := bounded.admit(unknown, now.Add(time.Minute)); wait != 30 || len(bounded.sources) != sessionSourceCap {
		t.Fatalf("source storage not bounded: wait=%d sources=%d", wait, len(bounded.sources))
	}
	if wait := bounded.admit(unknown, now.Add(3*time.Minute)); wait != 0 || len(bounded.sources) != 1 {
		t.Fatalf("idle source cleanup failed: wait=%d sources=%d", wait, len(bounded.sources))
	}
}
