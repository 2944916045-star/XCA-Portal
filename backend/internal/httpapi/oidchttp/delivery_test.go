package oidchttp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestLogoutAddressPolicy(t *testing.T) {
	for _, raw := range []string{
		"0.0.0.1", "10.1.2.3", "100.100.100.200", "168.63.129.16", "169.254.169.254", "172.31.1.1", "192.168.0.1",
		"192.0.2.2", "198.18.0.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::ffff:10.0.0.1", "::ffff:169.254.169.254", "::7f00:1", "64:ff9b::7f00:1", "2001::1", "2001:db8::1",
		"2002:7f00:1::", "fd00::1", "fec0::1", "fe80::1%eth0", "ff02::1",
	} {
		ip := netip.MustParseAddr(raw)
		if logoutAddressAllowed(ip, false) || logoutAddressAllowed(ip, true) {
			t.Errorf("accepted non-public address %s", ip)
		}
	}
	for _, raw := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1"} {
		ip := netip.MustParseAddr(raw)
		if logoutAddressAllowed(ip, false) || !logoutAddressAllowed(ip, true) {
			t.Errorf("loopback policy failed for %s", ip)
		}
	}
	for _, raw := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		ip := netip.MustParseAddr(raw)
		if !logoutAddressAllowed(ip, false) || logoutAddressAllowed(ip, true) {
			t.Errorf("public destination policy failed for %s", ip)
		}
	}
}

func TestLogoutTransportRejectsRebindingAndRedirects(t *testing.T) {
	rp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/logout" {
			t.Error("logout sent to a disallowed destination")
		}
		w.Header().Set("Location", "/other")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}))
	defer rp.Close()
	// Exercise the same numeric dial target a public name could return after a DNS change.
	// 使用公网域名更改解析后可能返回的回环地址，检查实际拨号时的拦截。
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, rp.URL+"/private", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := publicLogoutTransport.RoundTrip(req)
	if response != nil {
		response.Body.Close()
	}
	if !errors.Is(err, errLogoutAddress) {
		t.Fatalf("expected a blocked numeric destination, got %v", err)
	}
	result := postLogout(t.Context(), rp.URL+"/logout", "redirect-test")
	if result.status != http.StatusTemporaryRedirect || result.retry {
		t.Fatal("redirect followed or retried")
	}
}
