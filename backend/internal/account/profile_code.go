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
	NewEmail *string
}

// Binding both proofs to the intended address prevents an academic edit from authorizing an email change.
// 两个验证码都绑定目标邮箱，避免用修改学院等资料的验证码换绑邮箱。
func profileBinding(digest []byte, version int64, current, next string) []byte {
	h := sha256.New()
	h.Write(digest)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(version)))
	h.Write([]byte(current))
	h.Write([]byte{0})
	h.Write([]byte(next))
	return h.Sum(nil)
}

func newAddress(requested *string, current string) (string, error) {
	if requested == nil {
		return "", nil
	}
	next, err := NormalizeEmail(*requested)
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
		(input.Target != "current" && input.Target != "new") || (input.Target == "new" && input.NewEmail == nil) {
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
func (s *Service) verifyProfileChange(ctx context.Context, tx pgx.Tx, id string, digest []byte, input ProfileUpdate) (string, error) {
	var email string
	var version int64
	var programChanged, classChanged bool
	err := tx.QueryRow(ctx, `SELECT u.email, COALESCE(p.version, 1),
		(COALESCE(p.college, ''), COALESCE(p.major, '')) <> ($2, $3), COALESCE(p.class_name, '') <> $4
		FROM users u LEFT JOIN account_profiles p ON p.user_id = u.id WHERE u.id = $1`,
		id, input.College, input.Major, input.ClassName).Scan(&email, &version, &programChanged, &classChanged)
	if err != nil {
		return "", ErrUnavailable
	}
	if version != input.Version {
		return "", ErrProfileVersionConflict
	}
	if version == MaxProfileVersion {
		return "", ErrUnavailable
	}
	// Keep an existing free-text class intact when editing other profile fields.
	// 仅校验变更后的班级，避免旧版手填内容阻止用户修改其他资料。
	if classChanged && !validClassName(input.ClassName, time.Now()) {
		return "", ErrInvalidProfile
	}
	next, err := newAddress(input.NewEmail, email)
	if err != nil {
		return "", err
	}
	if next == "" && (input.NewFlowID != "" || input.NewCode != "") {
		return "", ErrInvalidProfile
	}
	if !programChanged && !classChanged && next == "" {
		if input.FlowID != "" || input.Code != "" {
			return "", ErrInvalidProfile
		}
		return email, nil
	}
	if input.FlowID == "" || input.Code == "" || (next != "" && (input.NewFlowID == "" || input.NewCode == "")) {
		return "", ErrInvalidProfileCode
	}
	if s.codes == nil {
		return "", ErrUnavailable
	}
	var proofs [2]ProfileProof
	proofs[0] = ProfileProof{Email: email, FlowID: input.FlowID, Code: input.Code}
	count := 1
	if next != "" {
		if err := LockIdentities(ctx, tx, []string{next}, nil, nil); err != nil {
			return "", ErrUnavailable
		}
		proofs[1] = ProfileProof{Email: next, FlowID: input.NewFlowID, Code: input.NewCode}
		count++
	}
	valid, err := s.codes.VerifyProfileCodes(ctx, tx, id, profileBinding(digest, version, email, next), proofs[:count])
	if err != nil {
		return "", err
	}
	if !valid {
		return "", ErrInvalidProfileCode
	}
	if next == "" {
		return email, nil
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
