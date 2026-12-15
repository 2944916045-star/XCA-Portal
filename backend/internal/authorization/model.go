package authorization

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
	"github.com/jackc/pgx/v5/pgtype"
)

type Role string
type Permission string
type Scope struct {
	Type string `json:"type"`
}

func Global() Scope { return Scope{Type: "global"} }

const (
	AccessAdmin                Role       = "access_admin"
	MembershipAdmin            Role       = "membership_admin"
	ActivityAdmin              Role       = "activity_admin"
	MembershipRead             Permission = "membership.read"
	MembershipManage           Permission = "membership.status.manage"
	DepartmentManage           Permission = "department.assignment.manage"
	InvitationRead             Permission = "invitation.read"
	InvitationCreate           Permission = "invitation.create"
	InvitationRevoke           Permission = "invitation.revoke"
	CatalogRead                Permission = "rbac.catalog.read"
	AssignmentRead             Permission = "rbac.assignment.read"
	AssignmentGrant            Permission = "rbac.assignment.grant"
	AssignmentRevoke           Permission = "rbac.assignment.revoke"
	AuditMembershipRead        Permission = "audit.membership.read"
	AuditRBACRead              Permission = "audit.rbac.read"
	ActivityManage             Permission = "activity.manage"
	ActivityPublish            Permission = "activity.publish"
	ActivityRegistrationManage Permission = "activity.registration.manage"
	ActivityAttendanceManage   Permission = "activity.attendance.manage"
	ActivityAuditRead          Permission = "activity.audit.read"
)

// IsWebDelegable reports whether a global administrator can delegate this role individually.
// IsWebDelegable 判断全局管理员能否单独委派该角色。
func IsWebDelegable(role Role) bool {
	return role == MembershipAdmin || role == ActivityAdmin
}

var (
	ErrUnauthenticated = errors.New("authentication_required")
	ErrForbidden       = errors.New("permission_denied")
	ErrInvalid         = errors.New("invalid_request")
	ErrUnavailable     = errors.New("service_unavailable")
	ErrConflict        = errors.New("assignment_conflict")
	ErrNotFound        = errors.New("assignment_not_found")
	ErrLastAdmin       = errors.New("last_full_admin")
	ErrStepUp          = errors.New("invalid_or_expired_step_up")
)

type EffectiveRole struct {
	Role  Role  `json:"role"`
	Scope Scope `json:"scope"`
}

type Effective struct {
	UserID      string          `json:"user_id"`
	Roles       []EffectiveRole `json:"roles"`
	Permissions []Permission    `json:"permissions"`
}

type CatalogRole struct {
	Role                 Role         `json:"role"`
	Scope                Scope        `json:"scope"`
	WebDelegable         bool         `json:"web_delegable"`
	RequiresActiveMember bool         `json:"requires_active_member"`
	Permissions          []Permission `json:"permissions"`
}

type Assignment struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	Role           Role       `json:"role"`
	Scope          Scope      `json:"scope"`
	Effective      bool       `json:"effective"`
	GrantedBy      *string    `json:"granted_by"`
	GrantOperator  *string    `json:"grant_operator"`
	GrantSource    string     `json:"grant_source"`
	GrantReason    string     `json:"grant_reason"`
	GrantedAt      time.Time  `json:"granted_at"`
	RevokedBy      *string    `json:"revoked_by"`
	RevokeOperator *string    `json:"revoke_operator"`
	RevokeSource   *string    `json:"revoke_source"`
	RevokeReason   *string    `json:"revoke_reason"`
	RevokedAt      *time.Time `json:"revoked_at"`
}

type Intent struct {
	Purpose      string
	UserID       string
	Role         Role
	Bundle       string
	Scope        Scope
	AssignmentID string
}

func (i Intent) Binding() (string, error) {
	var target string
	switch i.Purpose {
	case "rbac_grant":
		id, ok := canonicalID(i.UserID)
		if !ok || !IsWebDelegable(i.Role) || i.Bundle != "" || i.Scope != Global() || i.AssignmentID != "" {
			return "", ErrInvalid
		}
		target = id + ":" + string(i.Role) + ":global"
	case "rbac_bundle":
		id, ok := canonicalID(i.UserID)
		roles := bundleRoles(i.Bundle)
		if !ok || len(roles) == 0 || i.Role != "" || i.Scope != Global() || i.AssignmentID != "" {
			return "", ErrInvalid
		}
		target = id + ":" + i.Bundle + ":global"
		for _, role := range roles {
			target += ":" + string(role)
		}
	case "rbac_revoke":
		id, ok := canonicalID(i.AssignmentID)
		if !ok || i.UserID != "" || i.Role != "" || i.Bundle != "" || i.Scope.Type != "" {
			return "", ErrInvalid
		}
		target = id
	default:
		return "", ErrInvalid
	}
	digest := sha256.Sum256([]byte(i.Purpose + ":" + target))
	return hex.EncodeToString(digest[:]), nil
}

func canonicalID(id string) (string, bool) {
	var uuid pgtype.UUID
	if len(id) != 36 || uuid.Scan(id) != nil || !uuid.Valid {
		return "", false
	}
	value, err := uuid.Value()
	out, ok := value.(string)
	return out, ok && err == nil && strings.EqualFold(out, id)
}

func reasonText(reason string) (string, bool) {
	reason = strings.TrimSpace(reason)
	return reason, reason != "" && utf8.RuneCountInString(reason) <= 240 && audit.SafeText(reason)
}

func supported(permission Permission) bool {
	switch permission {
	case MembershipRead, MembershipManage, DepartmentManage, AuditMembershipRead,
		InvitationRead, InvitationCreate, InvitationRevoke,
		CatalogRead, AssignmentRead, AssignmentGrant, AssignmentRevoke, AuditRBACRead,
		ActivityManage, ActivityPublish, ActivityRegistrationManage, ActivityAttendanceManage, ActivityAuditRead:
		return true
	default:
		return false
	}
}
