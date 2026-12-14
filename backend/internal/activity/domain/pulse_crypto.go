package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

// Unambiguous 31-character alphabet excluding 0, O, 1, I, and L for manual Pulse codes.
// 用于手动签到口令的 31 位易辨识字符集，排除容易混淆的 0、O、1、I、L。
const PulseCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

func DerivePulseKey(baseKey []byte) []byte {
	mac := hmac.New(sha256.New, baseKey)
	mac.Write([]byte("xca-pulse-challenge-v1"))
	return mac.Sum(nil)
}

type DerivedChallenge struct {
	QRToken       string
	QRTokenDigest []byte
	ManualCode    string
	FormattedCode string
	CodeHMAC      []byte
}

func DeriveChallenge(pulseKey []byte, activityID, checkpointID, sessionID string, resumeGen int, seqNo int64, epochSalt []byte) DerivedChallenge {
	qrMAC := hmac.New(sha256.New, pulseKey)
	fmt.Fprintf(qrMAC, "qr|%s|%s|%s|%d|%d|", activityID, checkpointID, sessionID, resumeGen, seqNo)
	qrMAC.Write(epochSalt)
	qrRaw := qrMAC.Sum(nil)
	qrToken := base64.RawURLEncoding.EncodeToString(qrRaw)
	qrDigest := sha256.Sum256([]byte(qrToken))

	codeMAC := hmac.New(sha256.New, pulseKey)
	fmt.Fprintf(codeMAC, "code|%s|%s|%s|%d|%d|", activityID, checkpointID, sessionID, resumeGen, seqNo)
	codeMAC.Write(epochSalt)
	codeRaw := codeMAC.Sum(nil)

	var chars [6]byte
	for i := range 6 {
		val := binary.BigEndian.Uint32(codeRaw[i*4 : (i+1)*4])
		chars[i] = PulseCodeAlphabet[int(val%uint32(len(PulseCodeAlphabet)))]
	}
	rawCode := string(chars[:])
	return DerivedChallenge{
		QRToken:       qrToken,
		QRTokenDigest: qrDigest[:],
		ManualCode:    rawCode,
		FormattedCode: rawCode[:3] + "-" + rawCode[3:],
		CodeHMAC:      ComputeCodeHMAC(pulseKey, activityID, checkpointID, sessionID, rawCode),
	}
}

func ComputeCodeHMAC(pulseKey []byte, activityID, checkpointID, sessionID, normalizedCode string) []byte {
	mac := hmac.New(sha256.New, pulseKey)
	fmt.Fprintf(mac, "verify|%s|%s|%s|%s", activityID, checkpointID, sessionID, normalizedCode)
	return mac.Sum(nil)
}

// NormalizeManualCode strips hyphens and spaces and enforces the unambiguous 6-character alphabet.
// NormalizeManualCode 去除连字符与空白并校验 6 位易辨识口令字符集。
func NormalizeManualCode(raw string) (string, bool) {
	var b strings.Builder
	b.Grow(6)
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		if r == '-' || r == ' ' {
			continue
		}
		if r > 127 || !strings.ContainsRune(PulseCodeAlphabet, r) {
			return "", false
		}
		b.WriteRune(r)
		if b.Len() > 6 {
			return "", false
		}
	}
	if b.Len() != 6 {
		return "", false
	}
	return b.String(), true
}

func HashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

type PulseSessionCrypto struct {
	ID              string
	ActivityID      string
	CheckpointID    string
	Status          string
	EpochSalt       []byte
	ResumeGen       int
	ResumedAt       time.Time
	RotationSeconds int
	GraceSeconds    int
}

func SlotForTime(resumedAt time.Time, rotationSeconds, graceSeconds int, now time.Time) (int64, time.Time, time.Time, time.Time) {
	rot := time.Duration(rotationSeconds) * time.Second
	grace := time.Duration(graceSeconds) * time.Second
	elapsed := now.Sub(resumedAt)
	seq := int64(1)
	if elapsed > 0 {
		seq = int64(elapsed/rot) + 1
	}
	issuedAt := resumedAt.Add(time.Duration(seq-1) * rot)
	expiresAt := issuedAt.Add(rot)
	graceUntil := expiresAt.Add(grace)
	return seq, issuedAt, expiresAt, graceUntil
}

// MatchDerivedChallenge verifies a QR token or manual code across every active slot within the configured grace window.
// MatchDerivedChallenge 在配置的轮换周期与容错窗口范围内使用常量时间比对校验二维码或口令。
func MatchDerivedChallenge(pulseKey []byte, row PulseSessionCrypto, qrToken, code string, now time.Time) (int64, time.Time, time.Time, time.Time, bool) {
	if row.Status != PulseOpen || row.RotationSeconds <= 0 || row.GraceSeconds < 0 {
		return 0, time.Time{}, time.Time{}, time.Time{}, false
	}
	normalizedCode := ""
	if code != "" {
		var ok bool
		normalizedCode, ok = NormalizeManualCode(code)
		if !ok {
			return 0, time.Time{}, time.Time{}, time.Time{}, false
		}
	}
	if qrToken == "" && normalizedCode == "" {
		return 0, time.Time{}, time.Time{}, time.Time{}, false
	}

	seq, _, _, _ := SlotForTime(row.ResumedAt, row.RotationSeconds, row.GraceSeconds, now)
	rot := time.Duration(row.RotationSeconds) * time.Second
	grace := time.Duration(row.GraceSeconds) * time.Second
	// Support all valid combinations including grace_seconds > rotation_seconds (e.g. 15s rotation + 30s grace = 2 slots back).
	// 覆盖所有合法轮换与容错组合（如 15 秒轮换配合 30 秒容错需回溯 2 个时间片）。
	maxLookback := int64((row.GraceSeconds + row.RotationSeconds - 1) / row.RotationSeconds)

	for back := int64(0); back <= maxLookback && seq-back >= 1; back++ {
		candSeq := seq - back
		issuedAt := row.ResumedAt.Add(time.Duration(candSeq-1) * rot)
		expiresAt := issuedAt.Add(rot)
		graceUntil := expiresAt.Add(grace)
		if now.Before(issuedAt) || now.After(graceUntil) {
			continue
		}
		derived := DeriveChallenge(pulseKey, row.ActivityID, row.CheckpointID, row.ID, row.ResumeGen, candSeq, row.EpochSalt)
		if qrToken != "" && subtle.ConstantTimeCompare([]byte(qrToken), []byte(derived.QRToken)) == 1 {
			return candSeq, issuedAt, expiresAt, graceUntil, true
		}
		if normalizedCode != "" && subtle.ConstantTimeCompare([]byte(normalizedCode), []byte(derived.ManualCode)) == 1 {
			return candSeq, issuedAt, expiresAt, graceUntil, true
		}
	}
	return 0, time.Time{}, time.Time{}, time.Time{}, false
}
