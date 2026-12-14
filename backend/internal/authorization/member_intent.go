package authorization

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/jackc/pgx/v5"
)

const maxMemberVersion int64 = 9007199254740991
const MembershipStatusPurpose = "membership_status"

var ErrMemberConflict = errors.New("member_version_conflict")

type MembershipChange struct {
	Version int64  `json:"version"`
	Status  string `json:"status"`
	Reason  string `json:"reason"`
}

func (c MembershipChange) Binding(target string) (string, error) {
	id, valid := canonicalID(target)
	reason, ok := reasonText(c.Reason)
	if !valid || !ok || c.Version < 0 || c.Version > maxMemberVersion {
		return "", ErrInvalid
	}
	switch c.Status {
	case "pending", "active", "suspended", "left":
	default:
		return "", ErrInvalid
	}
	hash := sha256.Sum256([]byte(MembershipStatusPurpose + ":" + id + ":" + strconv.FormatInt(c.Version, 10) + ":" + c.Status + ":" + reason))
	return hex.EncodeToString(hash[:]), nil
}

// MembershipBinding checks eligibility for issuing a proof, not permission for a subsequent write.
// MembershipBinding 只核验申请二次认证的条件，不为后续写入授权。
func (s *Service) MembershipBinding(ctx context.Context, token, target string, change MembershipChange) (string, error) {
	binding, err := change.Binding(target)
	if err != nil {
		return "", err
	}
	id, _ := canonicalID(target)
	err = s.withRead(ctx, token, func(tx pgx.Tx, actor *session.Principal) error {
		if err := require(ctx, tx, actor, MembershipManage, Global()); err != nil {
			return err
		}
		if actor.UserID == id {
			return ErrForbidden
		}
		status, version, err := memberState(ctx, tx, id)
		if err != nil {
			return err
		}
		if version != change.Version {
			return ErrMemberConflict
		}
		if !account.AllowsTransition(status, change.Status) {
			return account.ErrInvalidTransition
		}
		return nil
	})
	return committed(binding, err)
}

func memberState(ctx context.Context, tx pgx.Tx, target string) (string, int64, error) {
	var status string
	var version int64
	err := tx.QueryRow(ctx, `SELECT coalesce(m.status,''),coalesce(m.version,0) FROM users u LEFT JOIN memberships m ON m.user_id=u.id WHERE u.id=$1`, target).Scan(&status, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, account.ErrAccountNotFound
	}
	if err != nil {
		return "", 0, ErrUnavailable
	}
	return status, version, nil
}
