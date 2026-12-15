package passkey

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

const (
	StepUpRegister   = "register"
	StepUpRevoke     = "revoke"
	reauthentication = "oidc_reauth"
)

var (
	ErrPasskeyInvalidStepUp = errors.New("invalid_or_expired_step_up")
	ErrPasskeyRecoveryOTP   = errors.New("recovery_otp_required")
)

func validStepUpPurpose(purpose string) bool {
	return purpose == StepUpRegister || purpose == StepUpRevoke
}

func decodeStepUpID(encoded string) ([]byte, error) {
	const length = 32
	if len(encoded) != base64.RawURLEncoding.EncodedLen(length) {
		return nil, auth.ErrInvalidRequest
	}
	flow, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(flow) != length {
		return nil, auth.ErrInvalidRequest
	}
	return flow, nil
}

func (p *Passkeys) StepUpOptions(ctx context.Context, token, purpose string) (*PasskeyAuthenticationOptions, error) {
	if !validStepUpPurpose(purpose) {
		return nil, auth.ErrInvalidRequest
	}
	return p.stepUpOptions(ctx, token, purpose, nil)
}

func (p *Passkeys) stepUpOptions(ctx context.Context, token, purpose string, target *string) (*PasskeyAuthenticationOptions, error) {
	if err := p.reserveStepUp(ctx, token, purpose, "", nil); err != nil {
		return nil, err
	}
	tx, digest, err := p.beginFor(ctx, token, purpose)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.Background())
	actor, err := p.lockActor(ctx, tx, digest, false)
	if err != nil {
		return nil, err
	}
	var eligible bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM passkey_credentials WHERE user_id = $1 AND rp_id = $2 AND revoked_at IS NULL)`,
		actor.userID, p.rpID).Scan(&eligible); err != nil {
		return nil, auth.ErrUnavailable
	}
	if !eligible {
		if purpose == "invitation_full_admin" || purpose == "rbac_full_admin" {
			return nil, ErrPasskeyRequired
		}
		return nil, ErrPasskeyRecentOTP
	}
	assertion, ceremony, err := p.webauthn.BeginDiscoverableLogin(webauthn.WithLoginOrigin(p.origin))
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	data, err := json.Marshal(ceremony)
	if err != nil {
		return nil, auth.ErrUnavailable
	}
	var flow [32]byte
	if _, err := rand.Read(flow[:]); err != nil {
		return nil, auth.ErrUnavailable
	}
	// Replace the previous proof of the same purpose to bound storage per session.
	// 替换同一用途的旧流程，限制单个会话占用的存储。
	if _, err := tx.Exec(ctx, `INSERT INTO passkey_step_up
		(flow_id, user_id, session_id, purpose, rp_id, origin, session_data, expires_at, operation_target)
		VALUES ($1, $2, $3, $4, $5, $6, $7, clock_timestamp() + make_interval(secs => $8), $9)
		ON CONFLICT (session_id, purpose) DO UPDATE SET flow_id = excluded.flow_id,
		rp_id = excluded.rp_id, origin = excluded.origin, session_data = excluded.session_data,
		expires_at = excluded.expires_at, credential_id = NULL, operation_target = excluded.operation_target,
		verified_by_otp = false`,
		flow[:], actor.userID, actor.sessionID, purpose, p.rpID, p.origin, data, passkeyChallengeTTL.Seconds(), target); err != nil {
		return nil, auth.ErrUnavailable
	}
	if err := p.commitAuthorized(ctx, tx, actor, nil); err != nil {
		return nil, err
	}
	return &PasskeyAuthenticationOptions{FlowID: base64.RawURLEncoding.EncodeToString(flow[:]), PublicKey: assertion.Response}, nil
}

func (p *Passkeys) VerifyStepUp(ctx context.Context, token, purpose, flowID string, response *protocol.CredentialAssertionResponse) error {
	if !validStepUpPurpose(purpose) {
		return auth.ErrInvalidRequest
	}
	return p.verifyStepUp(ctx, token, purpose, flowID, response, nil, nil)
}

func (p *Passkeys) ReauthenticationOptions(ctx context.Context, token string, request []byte) (*PasskeyAuthenticationOptions, error) {
	if len(request) != 32 {
		return nil, auth.ErrInvalidRequest
	}
	target := hex.EncodeToString(request)
	return p.stepUpOptions(ctx, token, reauthentication, &target)
}

func (p *Passkeys) VerifyReauthentication(ctx context.Context, token, flowID string, request []byte, response *protocol.CredentialAssertionResponse, finish func(pgx.Tx, string) error) error {
	if len(request) != 32 || finish == nil {
		return auth.ErrInvalidRequest
	}
	target := hex.EncodeToString(request)
	return p.verifyStepUp(ctx, token, reauthentication, flowID, response, &target, finish)
}

func (p *Passkeys) verifyStepUp(ctx context.Context, token, purpose, flowID string, response *protocol.CredentialAssertionResponse, target *string, finish func(pgx.Tx, string) error) error {
	flow, err := decodeStepUpID(flowID)
	if err != nil {
		return auth.ErrInvalidRequest
	}
	if err := p.reserveStepUp(ctx, token, purpose, flowID, flow); err != nil {
		return err
	}
	tx, digest, err := p.beginFor(ctx, token, purpose)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	actor, err := p.lockActor(ctx, tx, digest, false)
	if err != nil {
		return err
	}
	var data []byte
	err = tx.QueryRow(ctx, `SELECT session_data FROM passkey_step_up
		WHERE flow_id = $1 AND session_id = $2 AND user_id = $3 AND purpose = $4 AND rp_id = $5 AND origin = $6
		AND operation_target IS NOT DISTINCT FROM $7 AND NOT verified_by_otp
		AND credential_id IS NULL AND expires_at > clock_timestamp() FOR UPDATE`,
		flow, actor.sessionID, actor.userID, purpose, p.rpID, p.origin, target).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPasskeyInvalidStepUp
	}
	var ceremony webauthn.SessionData
	if err != nil || json.Unmarshal(data, &ceremony) != nil || ceremony.RelyingPartyID != p.rpID || ceremony.Origin != p.origin ||
		ceremony.UserVerification != protocol.VerificationRequired || ceremony.Mediation != protocol.MediationDefault ||
		len(ceremony.UserID) != 0 || len(ceremony.AllowedCredentialIDs) != 0 || ceremony.AuthorizeUVInitialization {
		return auth.ErrUnavailable
	}
	user, credential, err := p.verifyAssertion(ceremony, response, func(rawID, userHandle []byte) (webauthn.User, error) {
		if len(actor.user.handle) != 32 || string(actor.user.handle) != string(userHandle) {
			return nil, ErrPasskeyInvalidAuthentication
		}
		return p.lockLoginCredential(ctx, tx, rawID, userHandle)
	})
	if errors.Is(err, ErrPasskeyInvalidAuthentication) {
		return ErrPasskeyInvalidStepUp
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE passkey_credentials SET sign_count = $2, backup_state = $3,
		last_used_at = clock_timestamp() WHERE id = $1`, user.recordID, int64(credential.Authenticator.SignCount), credential.Flags.BackupState); err != nil {
		return auth.ErrUnavailable
	}
	if finish != nil {
		// A fresh authentication is consumed here, never converted to a management proof.
		// 重新认证在本事务中消费，不生成管理操作证明。
		tag, err := tx.Exec(ctx, `DELETE FROM passkey_step_up WHERE flow_id=$1 AND expires_at>clock_timestamp()`, flow)
		if err != nil {
			return auth.ErrUnavailable
		}
		if tag.RowsAffected() != 1 {
			return ErrPasskeyInvalidStepUp
		}
		if err := finish(tx, actor.userID); err != nil {
			return err
		}
		return p.commitAuthorized(ctx, tx, actor, nil)
	}
	result, err := tx.Exec(ctx, `UPDATE passkey_step_up SET credential_id = $2,
		expires_at = clock_timestamp() + make_interval(secs => $3)
		WHERE flow_id = $1 AND credential_id IS NULL AND expires_at > clock_timestamp()`, flow, user.recordID, passkeyChallengeTTL.Seconds())
	if err != nil {
		return auth.ErrUnavailable
	}
	if result.RowsAffected() != 1 {
		return ErrPasskeyInvalidStepUp
	}
	return p.commitAuthorized(ctx, tx, actor, nil)
}

// checkStepUp checks the proof against current credentials and consumes it only inside the mutation transaction.
// checkStepUp 核对凭据仍然有效，并且只在业务变更事务中使用该授权。
func (p *Passkeys) checkStepUp(ctx context.Context, tx pgx.Tx, actor passkeyActor, proof []byte, purpose string, consume bool) (time.Time, error) {
	query := `SELECT g.flow_id, g.expires_at FROM passkey_step_up AS g JOIN passkey_credentials AS c ON c.id = g.credential_id
		WHERE g.flow_id = $1 AND g.session_id = $2 AND g.user_id = $3 AND g.purpose = $4
		AND g.rp_id = $5 AND g.origin = $6 AND g.expires_at > clock_timestamp()
		AND c.user_id = g.user_id AND c.rp_id = g.rp_id AND c.revoked_at IS NULL`
	if consume {
		query = `WITH valid AS MATERIALIZED (` + query + ` FOR SHARE OF c)
			DELETE FROM passkey_step_up AS proof USING valid WHERE proof.flow_id = valid.flow_id
			AND proof.expires_at > clock_timestamp() RETURNING proof.flow_id, proof.expires_at`
	}
	var matched []byte
	var expiry time.Time
	err := tx.QueryRow(ctx, query, proof, actor.sessionID, actor.userID, purpose, p.rpID, p.origin).Scan(&matched, &expiry)
	if errors.Is(err, pgx.ErrNoRows) {
		return expiry, ErrPasskeyRecentOTP
	}
	if err != nil {
		return expiry, auth.ErrUnavailable
	}
	return expiry, nil
}
