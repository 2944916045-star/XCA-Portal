package authorization

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
)

// The database stores microseconds; keep both input bounds inclusive at their original precision.
// 数据库存储微秒，查询的两个端点均按输入精度包含边界。
const auditMaxInterval = 90 * 24 * time.Hour

var auditTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func parseAuditTime(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	if !auditTimestamp.MatchString(raw) {
		return nil, ErrInvalid
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil, ErrInvalid
	}
	return &t, nil
}

func timeCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + "|" + id))
}

type auditWindow struct {
	from, to, cursorAt *time.Time
	cursorID           string
}

func (f AuditFilter) window() (auditWindow, error) {
	var w auditWindow
	if f.Limit < 1 || f.Limit > 50 || (f.Domain != "" && f.Domain != string(audit.RBAC) && f.Domain != string(audit.Membership)) {
		return w, ErrInvalid
	}
	switch f.Operation {
	case "", "membership.created", "membership.status_changed", "department.assigned", "department.ended",
		"role.granted", "role.revoked", "role.bootstrap", "role.recover", "account.disabled",
		"invitation.created", "invitation.used", "invitation.revoked":
	default:
		return w, ErrInvalid
	}
	switch f.TargetType {
	case "", "account", "membership", "department_assignment", "role_assignment", "invitation":
	default:
		return w, ErrInvalid
	}
	switch f.ActorSource {
	case "", "web", "cli", "system":
	default:
		return w, ErrInvalid
	}
	if v := f.Operator; v != "" && (!audit.SafeText(v) || utf8.RuneCountInString(v) > 120 || strings.TrimSpace(v) == "") {
		return w, ErrInvalid
	}
	if id := f.DepartmentAssignmentID; id != "" {
		if _, err := strconv.ParseUint(id, 10, 63); err != nil || id[0] == '0' {
			return w, ErrInvalid
		}
	}
	for _, id := range []string{f.ActorID, f.TargetUserID, f.RoleAssignmentID, f.CorrelationID, f.EventID, f.InvitationID} {
		if id != "" {
			if _, ok := canonicalID(id); !ok {
				return w, ErrInvalid
			}
		}
	}
	return timeWindow(f.From, f.To, f.Cursor)
}

func timeWindow(from, to, cursor string) (auditWindow, error) {
	var w auditWindow
	var err error
	if w.from, err = parseAuditTime(from); err != nil {
		return w, err
	}
	if w.to, err = parseAuditTime(to); err != nil {
		return w, err
	}
	if w.from != nil && w.to != nil && (w.from.After(*w.to) || w.to.Sub(*w.from) > auditMaxInterval) {
		return w, ErrInvalid
	}
	if w.from != nil && w.from.Nanosecond()%1000 != 0 {
		t := w.from.Truncate(time.Microsecond).Add(time.Microsecond)
		w.from = &t
	}
	if w.to != nil {
		t := w.to.Truncate(time.Microsecond)
		w.to = &t
	}
	if cursor != "" {
		if len(cursor) > 100 || strings.ContainsAny(cursor, "\r\n") {
			return w, ErrInvalid
		}
		data, err := base64.RawURLEncoding.Strict().DecodeString(cursor)
		if err != nil {
			return w, ErrInvalid
		}
		stamp, id, ok := strings.Cut(string(data), "|")
		if !ok {
			return w, ErrInvalid
		}
		w.cursorAt, err = parseAuditTime(stamp)
		w.cursorID, ok = canonicalID(id)
		if err != nil || w.cursorAt == nil || w.cursorAt.Nanosecond()%1000 != 0 || !ok {
			return w, ErrInvalid
		}
	}
	return w, nil
}
