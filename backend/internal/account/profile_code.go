package account

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/netip"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

var ErrInvalidProfileCode = errors.New("invalid_or_expired_code")

type ProfileChallenge struct {
	FlowID            string    `json:"flow_id"`
	ExpiresAt         time.Time `json:"expires_at"`
	RetryAfterSeconds int       `json:"-"`
}

type ProfileProof struct {
	Email, FlowID, Code string
}

type ProfileCodes interface {
	RequestProfileCode(ctx context.Context, userID, email string, ip netip.Addr, binding []byte) (ProfileChallenge, error)
	VerifyProfileCodes(ctx context.Context, tx pgx.Tx, userID string, binding []byte, proofs []ProfileProof) (bool, error)
}

type ProfileCodeRequest struct {
	Version  int64
	Target   string
	NewEmail string
}

// Both proofs apply only to the same address change, session and profile version.
// 两个验证码仅对同一次邮箱更换、会话和资料版本有效。
func profileBinding(digest []byte, version int64, current, next string) []byte {
	h := sha256.New()
	h.Write(digest)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(version)))
	h.Write([]byte(current))
	h.Write([]byte{0})
	h.Write([]byte(next))
	return h.Sum(nil)
}

func newAddress(requested, current string) (string, error) {
	next, err := NormalizeEmail(requested)
	if err != nil || next == current {
		return "", ErrInvalidProfile
	}
	return next, nil
}

func (s *Service) RequestProfileCode(ctx context.Context, token string, input ProfileCodeRequest, ip netip.Addr) (ProfileChallenge, error) {
	digest, err := s.actorDigest(token)
	if err != nil {
		return ProfileChallenge{}, err
	}
	if input.Version < 1 || input.Version > MaxProfileVersion ||
		(input.Target != "current" && input.Target != "new") || input.NewEmail == "" {
		return ProfileChallenge{}, ErrInvalidProfile
	}
	var id, email string
	var version int64
	err = s.pool.QueryRow(ctx, `SELECT u.id::text, u.email, COALESCE(p.version, 1)`+session.PrincipalSourceSQL+
		`LEFT JOIN account_profiles p ON p.user_id = u.id`+session.ActivePrincipalWhereSQL, digest).Scan(&id, &email, &version)
	if err := accountReadError(err); err != nil {
		return ProfileChallenge{}, err
	}
	if version != input.Version {
		return ProfileChallenge{}, ErrProfileVersionConflict
	}
	next, err := newAddress(input.NewEmail, email)
	if err != nil {
		return ProfileChallenge{}, err
	}
	recipient := email
	if input.Target == "new" {
		recipient = next
	}
	if s.codes == nil {
		return ProfileChallenge{}, ErrUnavailable
	}
	return s.codes.RequestProfileCode(ctx, id, recipient, ip, profileBinding(digest, version, email, next))
}

// Only challenge attempt counters may change before verification succeeds.
// 验证通过前只允许变更验证码尝试次数。
func (s *Service) verifyEmailChange(ctx context.Context, tx pgx.Tx, id string, digest []byte, current *Profile, input *ProfileUpdate) (string, error) {
	if input.LoginName != current.LoginName || input.RealName != current.RealName || input.Bio != current.Bio || input.AvatarStyle != current.AvatarStyle ||
		input.College != current.College || input.Major != current.Major || input.ClassName != current.ClassName {
		return "", ErrInvalidProfile
	}
	next, err := newAddress(*input.NewEmail, current.Email)
	if err != nil {
		return "", err
	}
	if input.FlowID == "" || input.Code == "" || input.NewFlowID == "" || input.NewCode == "" {
		return "", ErrInvalidProfileCode
	}
	if s.codes == nil {
		return "", ErrUnavailable
	}
	if err := LockIdentities(ctx, tx, []string{next}, nil, nil); err != nil {
		return "", ErrUnavailable
	}
	proofs := []ProfileProof{
		{Email: current.Email, FlowID: input.FlowID, Code: input.Code},
		{Email: next, FlowID: input.NewFlowID, Code: input.NewCode},
	}
	valid, err := s.codes.VerifyProfileCodes(ctx, tx, id, profileBinding(digest, current.Version, current.Email, next), proofs)
	if err != nil {
		return "", err
	}
	if !valid {
		return "", ErrInvalidProfileCode
	}
	// A new account or invitation may have reserved the address since delivery.
	// 发信后到提交前，其他账户或新邀请可能已占用目标邮箱。
	var reserved bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM users WHERE email = $1) OR
		EXISTS (SELECT FROM invitations WHERE email = $1 AND active_slot AND expires_at > clock_timestamp())`, next).Scan(&reserved)
	if err != nil {
		return "", ErrUnavailable
	}
	if reserved {
		return "", ErrInvalidProfile
	}
	return next, nil
}
