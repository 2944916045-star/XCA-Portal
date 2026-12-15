package emailcode

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"math/big"
)

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func newFlowID() (string, error) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random[:]), nil
}

// Separate the MAC input as well so an older login verifier cannot accept a scoped challenge.
// 同时区分摘要输入，避免旧版登录验证器接受限定用途的挑战。
func challengeDigest(key []byte, flow, code string, request []byte) []byte {
	if request != nil {
		flow = "oidc_reauth." + base64.RawURLEncoding.EncodeToString(request) + "." + flow
	}
	return signOTP(key, flow, code)
}

func profileDigest(key, binding []byte, userID, email, flow, code string) []byte {
	return signOTP(key, "profile."+base64.RawURLEncoding.EncodeToString(binding)+"."+userID+"."+email+"."+flow, code)
}

func signOTP(key []byte, flow, code string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("xca/email-otp/v1\x00"))
	_, _ = mac.Write([]byte(flow))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(code))
	return mac.Sum(nil)
}

func equalDigest(a, b []byte) bool {
	return len(a) == sha256.Size && len(b) == sha256.Size && subtle.ConstantTimeCompare(a, b) == 1
}
