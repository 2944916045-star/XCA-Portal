package emailcode

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/netip"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// RequestProfileCode shares the delivery budget but never issues a sign-in credential.
// RequestProfileCode 共用投递额度，但不签发登录凭据。
func (s *Service) RequestProfileCode(ctx context.Context, userID, email string, ip netip.Addr, binding []byte) (account.ProfileChallenge, error) {
	if s == nil {
		return account.ProfileChallenge{}, auth.ErrUnavailable
	}
	if len(binding) != sha256.Size {
		return account.ProfileChallenge{}, auth.ErrInvalidRequest
	}
	challenge, err := s.request(ctx, email, ip, challengeRequest{userID: userID, profile: binding})
	return account.ProfileChallenge(challenge), err
}

func profileRecipient(ctx context.Context, tx pgx.Tx, userID, email string) (*string, bool, error) {
	var id pgtype.UUID
	if id.Scan(userID) != nil {
		return nil, false, nil
	}
	// Lock the account before invalidating a challenge, in the same order as a profile write.
	// 先锁账户再使旧验证码失效，与资料写入保持相同的加锁顺序。
	var eligible bool
	err := tx.QueryRow(ctx, `SELECT id::text, email = $2 OR (
			NOT EXISTS (SELECT FROM users WHERE email = $2)
			AND NOT EXISTS (SELECT FROM invitations WHERE email = $2 AND active_slot
				AND revoked_at IS NULL AND used_at IS NULL AND expires_at > statement_timestamp()))
		FROM users WHERE id = $1 AND status = 'active' FOR SHARE`, id, email).Scan(&userID, &eligible)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, auth.ErrUnavailable
	}
	return &userID, eligible, nil
}

// VerifyProfileCodes leaves the transaction to the caller, including failed attempt accounting.
// VerifyProfileCodes 由调用方控制事务，校验失败时也由调用方提交错误次数。
func (s *Service) VerifyProfileCodes(ctx context.Context, tx pgx.Tx, userID string, binding []byte, proofs []account.ProfileProof) (bool, error) {
	if s == nil || tx == nil {
		return false, auth.ErrUnavailable
	}
	if len(binding) != sha256.Size || len(proofs) < 1 || len(proofs) > 2 {
		return false, nil
	}
	for _, proof := range proofs {
		if !validFlow(proof.FlowID) || !validCode(proof.Code) {
			return false, nil
		}
	}
	first := proofs[0]
	var second account.ProfileProof
	if len(proofs) == 2 {
		second = proofs[1]
		if first.FlowID == second.FlowID || first.Email == second.Email {
			return false, nil
		}
	}
	rows, err := tx.Query(ctx, `SELECT flow_id, otp_digest, key_version, expires_at FROM email_challenges
		WHERE ((flow_id = $1 AND email = $2) OR (flow_id = $3 AND email = $4))
			AND user_id::text = $5 AND profile_request = $6 AND reauth_request IS NULL AND invitation_id IS NULL
			AND delivered_at IS NOT NULL AND used_at IS NULL AND attempts < $7 AND expires_at > statement_timestamp()
		ORDER BY flow_id FOR UPDATE`, first.FlowID, first.Email, second.FlowID, second.Email, userID, binding, maxAttempts)
	if err != nil {
		return false, auth.ErrUnavailable
	}
	defer rows.Close()
	var earliest time.Time
	var matched int
	var wrong []string
	for rows.Next() {
		var flow string
		var digest []byte
		var version int
		var expires time.Time
		if err := rows.Scan(&flow, &digest, &version, &expires); err != nil || s.keys[version] == nil {
			return false, auth.ErrUnavailable
		}
		proof := first
		if flow == second.FlowID {
			proof = second
		}
		if !equalDigest(digest, profileDigest(s.keys[version], binding, userID, proof.Email, flow, proof.Code)) {
			wrong = append(wrong, flow)
			continue
		}
		matched++
		if earliest.IsZero() || expires.Before(earliest) {
			earliest = expires
		}
	}
	if rows.Err() != nil {
		return false, auth.ErrUnavailable
	}
	if len(wrong) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE email_challenges SET attempts = attempts + 1
			WHERE flow_id = ANY($1::text[]) AND expires_at > statement_timestamp()`, wrong); err != nil {
			return false, auth.ErrUnavailable
		}
	}
	if matched != len(proofs) {
		return false, nil
	}
	// Recheck the earliest deadline after all lock waits so the pair expires as a unit.
	// 等待全部行锁后复核最早的截止时间，避免只消费其中一个验证码。
	tag, err := tx.Exec(ctx, `UPDATE email_challenges SET used_at = statement_timestamp()
		WHERE flow_id IN ($1, $2) AND $3::timestamptz > statement_timestamp()`, first.FlowID, second.FlowID, earliest)
	if err != nil || tag.RowsAffected() != 0 && tag.RowsAffected() != int64(len(proofs)) {
		return false, auth.ErrUnavailable
	}
	return tag.RowsAffected() != 0, nil
}
