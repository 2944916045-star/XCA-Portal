package config

import (
	"encoding/base64"
	"testing"
)

func TestOIDCIssuerIsolation(t *testing.T) {
	env := testEnv()
	env["PUBLIC_ORIGIN"] = "http://localhost:4112"
	env["OIDC_ISSUER"] = env["PUBLIC_ORIGIN"]
	key := base64.StdEncoding.EncodeToString([]byte("abcdefgh01234567abcdefgh01234567"))
	for _, bad := range []string{"", env["OTP_HMAC_KEY"], env["RATE_LIMIT_HMAC_KEY"], "short"} {
		env["OIDC_KEY_ENCRYPTION_KEY"] = bad
		if _, err := loadMap(env); err == nil {
			t.Fatal("accepted invalid wrapping key")
		}
	}
	env["OIDC_KEY_ENCRYPTION_KEY"] = key
	if c, err := loadMap(env); err != nil || c.OIDCIssuer != env["PUBLIC_ORIGIN"] {
		t.Fatal("valid local issuer rejected", err)
	}
	for _, issuer := range []string{"", "http://localhost:4100", "http://portal.example.org", "https://portal.example.org/path"} {
		env["OIDC_ISSUER"] = issuer
		if _, err := loadMap(env); err == nil {
			t.Fatalf("accepted mismatched issuer %s", issuer)
		}
	}
	env["OIDC_ISSUER"] = "http://portal.example.org"
	env["PUBLIC_ORIGIN"] = env["OIDC_ISSUER"]
	if _, err := loadMap(env); err == nil {
		t.Fatal("accepted insecure network issuer")
	}
}
