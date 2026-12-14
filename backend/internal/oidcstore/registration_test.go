package oidcstore

import (
	"strings"
	"testing"
)

func TestRegistrationBounds(t *testing.T) {
	base := Registration{ID: "campus.web-1", Name: "测试应用", Description: "Read profile",
		RedirectURIs: []string{"https://rp.example/callback"}, Scopes: []string{"openid", "profile"}}
	if !base.Valid(true) {
		t.Fatal("confidential HTTPS client rejected")
	}
	for _, change := range []func(*Registration){
		func(r *Registration) { r.ID = "" },
		func(r *Registration) { r.ID = "rp:secret" },
		func(r *Registration) { r.ID = "rp/../web" },
		func(r *Registration) { r.ID = strings.Repeat("a", 43) },
		func(r *Registration) { r.Name = "\t " },
		func(r *Registration) { r.Name = strings.Repeat("名", 121) },
		func(r *Registration) { r.Description = strings.Repeat("文", 501) },
		func(r *Registration) { r.Description = "token=accidental" },
		func(r *Registration) { r.RedirectURIs = nil },
		func(r *Registration) { r.RedirectURIs = []string{r.RedirectURIs[0], r.RedirectURIs[0]} },
		func(r *Registration) { r.PostLogoutURIs = []string{"https://*.example/"} },
		func(r *Registration) { r.BackchannelURI = "http://rp.example/logout" },
		func(r *Registration) { r.Scopes = nil },
		func(r *Registration) { r.Scopes = []string{"profile"} },
		func(r *Registration) { r.Scopes = []string{"openid", "profile", "profile"} },
		func(r *Registration) { r.Scopes = []string{"openid", "offline_access"} },
		func(r *Registration) { r.Scopes = []string{"openid", "admin"} },
	} {
		candidate := base
		change(&candidate)
		if candidate.Valid(false) {
			t.Errorf("invalid registration accepted: %+v", candidate)
		}
	}
	base.Preauthorized = true
	if !base.Valid(true) {
		t.Fatal("explicit first-party openid profile rejected")
	}
	base.Scopes = append(base.Scopes, "email")
	if base.Valid(true) {
		t.Fatal("preauthorization accepted email access")
	}
	base.Preauthorized = false
	if !base.Valid(true) {
		t.Fatal("consent-based email scope rejected")
	}
}

func TestCallbackPolicy(t *testing.T) {
	for _, raw := range []string{
		"https://rp.example", "https://login.rp.example:8443/return/", "https://rp.example/a-b_c~.d",
	} {
		if !ValidURI(raw, true) {
			t.Errorf("rejected %q", raw)
		}
	}
	for _, raw := range []string{
		"http://localhost:8000/callback", "http://127.0.0.1:4321/callback", "http://[::1]/", "https://localhost/",
	} {
		if !ValidURI(raw, false) || ValidURI(raw, true) {
			t.Errorf("loopback isolation failed: %q", raw)
		}
	}
	for _, raw := range []string{
		"", "//rp.example", "/callback", "https:rp.example", "javascript:alert(1)",
		"http://rp.example/callback", "http://localhost.rp.example/callback", "https://*.example/callback",
		"https://rp.example/oauth/*", "https://rp.example/oauth/%2a", "https://rp.example/#", "https://rp.example/?",
		"https://rp.example/callback?next=https://other.example", "https://rp.example/logout#token",
		"https://rp.example@other.example/", "https://rp.example\\@other.example/", "https://rp.example:0/",
		"https://rp.example:65536/", "https://rp.example:080/", "https://rp.example:/", "https://rp.example./",
		"https://rp.example/%2e%2e/go", "https://rp.example/../go", "https://rp.example//other.example",
		"https://rp.example/a\nb", "https://127.1/callback", "https://0x7f.0.0.1/", "https://[localhost]/",
		"https://169.254.169.254/", "https://[::ffff:127.0.0.1]/", "https://10.0.0.1/",
	} {
		if ValidURI(raw, false) || ValidURI(raw, true) {
			t.Errorf("accepted ambiguous or unsafe callback %q", raw)
		}
	}
}
