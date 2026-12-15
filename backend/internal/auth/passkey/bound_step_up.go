package passkey

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/jackc/pgx/v5"
)

// ValidStepUpID checks the wire encoding before looking up an intent or waiting for locks.
// ValidStepUpID 在查询操作目标或等待数据库锁之前检查证明标识的编码。
func ValidStepUpID(encoded string) bool {
	_, err := decodeStepUpID(encoded)
	return err == nil
}

var ErrPasskeyRequired = errors.New("passkey_required")

func passkeyOnly(purpose string) bool {
	return purpose == "invitation_full_admin" || purpose == "rbac_full_admin" || purpose == "activity_checkin"
}

func validBoundIntent(purpose, target string) bool {
	if len(target) != 64 {
		return false
	}
	switch purpose {
	case "rbac_grant", "rbac_revoke", "membership_status", "invitation_create", "invitation_revoke",
		"activity_cancel", "activity_archive", "activity_organizer", "activity_attendance_override",
		"activity_checkin", "invitation_full_admin", "rbac_full_admin":
		var digest [32]byte
		_, err := hex.Decode(digest[:], []byte(target))
		return err == nil
	default:
		return false
	}
}

func (p *Passkeys) BoundStepUpOptions(ctx context.Context, token, purpose, target string) (*PasskeyAuthenticationOptions, error) {
	if !validBoundIntent(purpose, target) {
		return nil, auth.ErrInvalidRequest
	}
	return p.stepUpOptions(ctx, token, purpose, &target)
}

func (p *Passkeys) VerifyBoundStepUp(ctx context.Context, token, purpose, target, flowID string, credential *protocol.CredentialAssertionResponse) error {
	if !validBoundIntent(purpose, target) {
		return auth.ErrInvalidRequest
	}
	return p.verifyStepUp(ctx, token, purpose, flowID, credential, &target, nil)
}

// BoundOTPProof issues an explicit, one-use proof from the existing recent OTP policy.
// BoundOTPProof 根据既有近期 OTP 策略按明确用途签发一次性证明。
func (p *Passkeys) BoundOTPProof(ctx context.Context, token, purpose, target string) (string, error) {
	if !validBoundIntent(purpose, target) || passkeyOnly(purpose) {
		return "", auth.ErrInvalidRequest
	}
	if err := p.reserveStepUp(ctx, token, purpose, "", nil); err != nil {
		return "", err
	}
	tx, digest, err := p.begin(ctx, token)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(context.Background())
	actor, err := p.lockActor(ctx, tx, digest, false)
	if err != nil {
		return "", err
	}
	if err := p.checkRecent(ctx, tx, actor); err != nil {
		return "", err
	}
	var flow [32]byte
	if _, err := rand.Read(flow[:]); err != nil {
		return "", auth.ErrUnavailable
	}
	_, err = tx.Exec(ctx, `INSERT INTO passkey_step_up
		(flow_id,user_id,session_id,purpose,rp_id,origin,session_data,expires_at,operation_target,verified_by_otp)
		SELECT $1,$2,s.id,$4,$5,$6,'{}',LEAST(s.expires_at,
			s.otp_verified_at+make_interval(secs => $8),clock_timestamp()+make_interval(secs => $9)),$7,true
		FROM sessions s WHERE s.id=$3
		ON CONFLICT (session_id,purpose) DO UPDATE SET flow_id=excluded.flow_id, rp_id=excluded.rp_id,
		origin=excluded.origin, session_data=excluded.session_data, expires_at=excluded.expires_at,
		operation_target=excluded.operation_target, credential_id=NULL, verified_by_otp=true`,
		flow[:], actor.userID, actor.sessionID, purpose, p.rpID, p.origin, target, p.recentOTP.Seconds(), passkeyChallengeTTL.Seconds())
	if err != nil {
		return "", auth.ErrUnavailable
	}
	if err := p.commitAuthorized(ctx, tx, actor, func() error { return p.checkRecent(ctx, tx, actor) }); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(flow[:]), nil
}

// ConsumeBoundStepUp consumes a verified intent inside the caller's business transaction.
// ConsumeBoundStepUp 在调用方的业务事务内使用已验证的操作证明。
func (p *Passkeys) ConsumeBoundStepUp(ctx context.Context, tx pgx.Tx, digest []byte, proof, purpose, target string) (time.Time, error) {
	var expires time.Time
	flow, err := decodeStepUpID(proof)
	if err != nil || !validBoundIntent(purpose, target) || !p.ManagementEnabled() {
		return expires, ErrPasskeyInvalidStepUp
	}
	actor, err := p.lockActor(ctx, tx, digest, false)
	if err != nil {
		return expires, err
	}
	err = tx.QueryRow(ctx, `WITH passkey_proof AS MATERIALIZED (
		SELECT g.flow_id FROM passkey_step_up g JOIN passkey_credentials c ON c.id=g.credential_id
		WHERE g.flow_id=$1 AND c.user_id=$3 AND c.rp_id=$6 AND c.revoked_at IS NULL FOR SHARE OF c
	)
	DELETE FROM passkey_step_up g USING sessions s
	WHERE g.flow_id=$1 AND g.session_id=$2 AND g.user_id=$3 AND g.purpose=$4 AND g.operation_target=$5
	  AND g.rp_id=$6 AND g.origin=$7 AND g.expires_at > clock_timestamp()
	  AND s.id=g.session_id AND s.revoked_at IS NULL AND s.expires_at > clock_timestamp()
	  AND (EXISTS (SELECT 1 FROM passkey_proof) OR (NOT $9 AND g.verified_by_otp AND s.otp_verified_at<=clock_timestamp()
	       AND s.otp_verified_at>clock_timestamp()-make_interval(secs => $8)))
	RETURNING g.expires_at`, flow, actor.sessionID, actor.userID, purpose, target,
		p.rpID, p.origin, p.recentOTP.Seconds(), passkeyOnly(purpose)).Scan(&expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return expires, ErrPasskeyInvalidStepUp
	}
	if err != nil {
		return expires, auth.ErrUnavailable
	}
	return expires, nil
}
