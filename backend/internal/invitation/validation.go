package invitation

import (
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
)

var ErrInvalidInput = errors.New("invalid invitation input")

type AccountType string

const (
	Portal AccountType = "portal"
	Member AccountType = "member"
)

// An omitted account type defaults to portal, but an explicit empty value is not a valid choice.
// 缺省账户类型按普通门户账户处理，显式空值不是有效选项。
func (kind *AccountType) UnmarshalText(text []byte) error {
	value := AccountType(text)
	if value != Portal && value != Member {
		return ErrInvalidInput
	}
	*kind = value
	return nil
}

type Preset struct {
	AccountType     AccountType `json:"account_type"`
	DepartmentSlugs []string    `json:"department_slugs"`
	Roles           []string    `json:"roles"`
}

// Validate the original role snapshot, never the current definition of a bundle.
// 校验签发时的角色快照，不按角色组的现行定义解释旧邀请。
func validRoles(roles []string) bool {
	switch len(roles) {
	case 0:
		return true
	case 1:
		return roles[0] == "membership_admin" || roles[0] == "activity_admin"
	case 2:
		return roles[0] == "activity_admin" && roles[1] == "membership_admin"
	case 3:
		return roles[0] == "access_admin" && validRoles(roles[1:])
	default:
		return false
	}
}

func (p Preset) Valid() bool {
	if p.AccountType == Portal {
		return len(p.DepartmentSlugs) == 0 && len(p.Roles) == 0
	}
	if p.AccountType != Member || len(p.DepartmentSlugs) > 4 || !validRoles(p.Roles) {
		return false
	}
	for i, slug := range p.DepartmentSlugs {
		if !account.ValidDepartmentSlug(slug) || i > 0 && slug <= p.DepartmentSlugs[i-1] {
			return false
		}
	}
	return true
}

// NormalizeCreate binds invitation confirmation and storage to the same identity and lifetime.
// NormalizeCreate 让邀请确认和写入使用相同的身份和有效期。
func NormalizeCreate(input CreateInput) (CreateInput, error) {
	if input.TTL < MinTTL || input.TTL > MaxTTL || input.TTL%time.Microsecond != 0 {
		return CreateInput{}, ErrInvalidInput
	}
	var err error
	if input.Email, err = NormalizeEmail(input.Email); err != nil {
		return CreateInput{}, err
	}
	if input.LoginName, err = NormalizeLogin(input.LoginName); err != nil {
		return CreateInput{}, err
	}
	if input.DisplayName, err = normalizeDisplayName(input.DisplayName); err != nil {
		return CreateInput{}, err
	}
	if input.AccountType == "" {
		input.AccountType = Portal
	}
	if len(input.DepartmentSlugs) > 4 {
		return CreateInput{}, ErrInvalidInput
	}
	if input.DepartmentSlugs == nil {
		input.DepartmentSlugs = []string{}
	} else if !slices.IsSorted(input.DepartmentSlugs) {
		input.DepartmentSlugs = slices.Clone(input.DepartmentSlugs)
		slices.Sort(input.DepartmentSlugs)
	}
	if input.Roles == nil {
		input.Roles = []string{}
	}
	if !input.Preset.Valid() {
		return CreateInput{}, ErrInvalidInput
	}
	return input, nil
}

// NormalizeEmail validates and normalizes an email address used as an account identifier.
// NormalizeEmail 校验并规范化用作账户标识的邮箱地址。
func NormalizeEmail(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) < 3 || len(value) > 254 {
		return "", ErrInvalidInput
	}
	for _, c := range value {
		if c < 33 || c > 126 {
			return "", ErrInvalidInput
		}
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Address != value || address.Name != "" || strings.Count(value, "@") != 1 {
		return "", ErrInvalidInput
	}
	return value, nil
}

// NormalizeLogin validates and normalizes a stable terminal login name.
// NormalizeLogin 校验并规范化稳定的终端登录名。
func NormalizeLogin(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if len(value) == 0 || len(value) > 128 {
		return "", ErrInvalidInput
	}
	for i, c := range value {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || (i > 0 && (c == '-' || c == '_')) {
			continue
		}
		return "", ErrInvalidInput
	}
	switch value {
	case "guest", "anonymous", "admin", "administrator", "root", "system", "support", "null":
		return "", ErrInvalidInput
	}
	return value, nil
}

func normalizeDisplayName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) == 0 || utf8.RuneCountInString(value) > 128 {
		return "", ErrInvalidInput
	}
	for _, c := range value {
		if unicode.IsControl(c) || unicode.In(c, unicode.Cf) {
			return "", ErrInvalidInput
		}
	}
	return value, nil
}
