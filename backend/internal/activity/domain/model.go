package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/audit"
)

const (
	CategoryTechTalk    = "tech_talk"
	CategoryWorkshop    = "workshop"
	CategoryCompetition = "competition"
	CategoryClubMeeting = "club_meeting"
	CategoryJointEvent  = "joint_event"
	CategoryOther       = "other"

	FormatOffline = "offline"
	FormatOnline  = "online"
	FormatHybrid  = "hybrid"

	VisibilityPublic        = "public"
	VisibilityAuthenticated = "authenticated"
	VisibilityMember        = "member"

	EligibilityAuthenticated = "authenticated"
	EligibilityActiveMember  = "active_member"

	OnlineAccessPublic        = "public"
	OnlineAccessAuthenticated = "authenticated"
	OnlineAccessRegistered    = "registered"

	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusCompleted = "completed"
	StatusCancelled = "cancelled"
	StatusArchived  = "archived"

	RegRegistered = "registered"
	RegWaitlisted = "waitlisted"
	RegCancelled  = "cancelled"
	RegRejected   = "rejected"

	CheckpointCheckIn    = "check_in"
	CheckpointCheckpoint = "checkpoint"
	CheckpointCheckOut   = "check_out"

	PulseOpen   = "open"
	PulsePaused = "paused"
	PulseClosed = "closed"

	MethodQR          = "qr"
	MethodCode        = "code"
	MethodQRPasskey   = "qr_passkey"
	MethodCodePasskey = "code_passkey"
	MethodManual      = "manual"

	DefaultProjectionTokenTTL = 8 * time.Hour
)

var (
	ErrUnauthenticated    = errors.New("authentication_required")
	ErrForbidden          = errors.New("permission_denied")
	ErrInvalid            = errors.New("invalid_request")
	ErrNotFound           = errors.New("activity_not_found")
	ErrConflict           = errors.New("activity_conflict")
	ErrVersionConflict    = errors.New("version_conflict")
	ErrUnavailable        = errors.New("service_unavailable")
	ErrStepUp             = errors.New("invalid_or_expired_step_up")
	ErrNotEligible        = errors.New("not_eligible")
	ErrRegistrationClosed = errors.New("registration_closed")
	ErrCapacityFull       = errors.New("activity_full")
	ErrChallengeInvalid   = errors.New("invalid_or_expired_challenge")
	ErrPasskeyRequired    = errors.New("passkey_required")
	ErrAlreadyCheckedIn   = errors.New("already_checked_in")
	ErrCheckpointHistory  = errors.New("checkpoint_has_history")
	ErrCheckpointActive   = errors.New("checkpoint_session_active")
	ErrLastCheckpoint     = errors.New("last_checkpoint")
	ErrRateLimited        = errors.New("rate_limited")
	ErrProjectionExpired  = errors.New("projection_expired")
	ErrProjectionRevoked  = errors.New("projection_revoked")
)

var (
	slugPattern       = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	categoryPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	staticCoverRegexp = regexp.MustCompile(`^/(activities|brand)/[A-Za-z0-9._/-]+$`)
)

type ActivityCategoryInput struct {
	NameZH string `json:"name_zh"`
	NameEN string `json:"name_en"`
}

type ActivityCategoryPreset struct {
	Code string `json:"code"`
	ActivityCategoryInput
}

type Speaker struct {
	Name string `json:"name"`
	Role string `json:"role"`
	Bio  string `json:"bio"`
}

type AgendaItem struct {
	Time        string `json:"time"`
	Title       string `json:"title"`
	Speaker     string `json:"speaker"`
	Description string `json:"description"`
}

type ResourceLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Kind  string `json:"kind"`
}

type ActivitySummary struct {
	ID                   string     `json:"id"`
	Slug                 string     `json:"slug"`
	Title                string     `json:"title"`
	Summary              string     `json:"summary"`
	CoverURL             *string    `json:"cover_url"`
	Categories           []string   `json:"categories"`
	DepartmentSlug       *string    `json:"department_slug"`
	OrganizerLabel       string     `json:"organizer_label"`
	Format               string     `json:"format"`
	Location             string     `json:"location"`
	StartsAt             time.Time  `json:"starts_at"`
	EndsAt               time.Time  `json:"ends_at"`
	RegistrationOpensAt  *time.Time `json:"registration_opens_at"`
	RegistrationClosesAt *time.Time `json:"registration_closes_at"`
	Visibility           string     `json:"visibility"`
	Eligibility          string     `json:"eligibility"`
	Featured             bool       `json:"featured"`
	Capacity             *int       `json:"capacity"`
	WaitlistEnabled      bool       `json:"waitlist_enabled"`
	Status               string     `json:"status"`
	Version              int64      `json:"version"`
	RegisteredCount      int        `json:"registered_count"`
	WaitlistedCount      int        `json:"waitlisted_count"`
	RegistrationOpen     bool       `json:"registration_open"`
	Ongoing              bool       `json:"ongoing"`
	PulseOpen            bool       `json:"pulse_open"`
	MyRegistrationStatus *string    `json:"my_registration_status"`
	CanManage            bool       `json:"can_manage"`
}

type ActivityDetail struct {
	ActivitySummary
	DescriptionMD       string           `json:"description_md"`
	Speakers            []Speaker        `json:"speakers"`
	OnlineURL           *string          `json:"online_url"`
	OnlineAccessPolicy  string           `json:"online_access_policy"`
	Agenda              []AgendaItem     `json:"agenda"`
	Resources           []ResourceLink   `json:"resources"`
	RecapMD             string           `json:"recap_md"`
	Checkpoints         []Checkpoint     `json:"checkpoints"`
	Organizers          []Organizer      `json:"organizers,omitempty"`
	MyAttendanceCount   int              `json:"my_attendance_count"`
	MyCompleted         bool             `json:"my_completed"`
	HasProjectionToken  bool             `json:"has_projection_token,omitempty"`
	ProjectionExpiresAt *time.Time       `json:"projection_expires_at,omitempty"`
	PublishedAt         *time.Time       `json:"published_at"`
	CompletedAt         *time.Time       `json:"completed_at"`
	CancelledAt         *time.Time       `json:"cancelled_at"`
	ArchivedAt          *time.Time       `json:"archived_at"`
	CreatedAt           time.Time        `json:"created_at"`
	UpdatedAt           time.Time        `json:"updated_at"`
	AttendanceCount     int              `json:"attendance_count"`
	EligibleForRegister bool             `json:"eligible_for_register"`
	Registration        *Registration    `json:"my_registration"`
	MyCheckpoints       []CheckpointMark `json:"my_checkpoints"`
}

type CheckpointMark struct {
	CheckpointID       string     `json:"checkpoint_id"`
	Kind               string     `json:"kind"`
	Title              string     `json:"title"`
	Required           bool       `json:"required"`
	Status             string     `json:"status"`
	VerificationMethod *string    `json:"verification_method"`
	CheckedInAt        *time.Time `json:"checked_in_at"`
	IsLate             bool       `json:"is_late"`
}

type Organizer struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	LoginName   string    `json:"login_name"`
	DisplayName string    `json:"display_name"`
	AssignedAt  time.Time `json:"assigned_at"`
}

type Checkpoint struct {
	ID                    string     `json:"id"`
	ActivityID            string     `json:"activity_id"`
	Kind                  string     `json:"kind"`
	Title                 string     `json:"title"`
	SortOrder             int        `json:"sort_order"`
	RequiredForCompletion bool       `json:"required_for_completion"`
	AllowQR               bool       `json:"allow_qr"`
	AllowCode             bool       `json:"allow_code"`
	RequirePasskey        bool       `json:"require_passkey"`
	RequireRegistration   bool       `json:"require_registration"`
	RotationSeconds       int        `json:"rotation_seconds"`
	GraceSeconds          int        `json:"grace_seconds"`
	OpensAt               *time.Time `json:"opens_at"`
	ClosesAt              *time.Time `json:"closes_at"`
	LateAfter             *time.Time `json:"late_after"`
	SessionStatus         *string    `json:"session_status"`
	HasHistory            bool       `json:"has_history,omitempty"`
}

type CheckpointInput struct {
	Kind                  string     `json:"kind"`
	Title                 string     `json:"title"`
	SortOrder             int        `json:"sort_order"`
	RequiredForCompletion bool       `json:"required_for_completion"`
	AllowQR               bool       `json:"allow_qr"`
	AllowCode             bool       `json:"allow_code"`
	RequirePasskey        bool       `json:"require_passkey"`
	RequireRegistration   bool       `json:"require_registration"`
	RotationSeconds       int        `json:"rotation_seconds"`
	GraceSeconds          int        `json:"grace_seconds"`
	OpensAt               *time.Time `json:"opens_at"`
	ClosesAt              *time.Time `json:"closes_at"`
	LateAfter             *time.Time `json:"late_after"`
}

type ActivityInput struct {
	Slug                 string         `json:"slug"`
	Title                string         `json:"title"`
	Summary              string         `json:"summary"`
	DescriptionMD        string         `json:"description_md"`
	CoverURL             *string        `json:"cover_url"`
	Categories           []string       `json:"categories"`
	DepartmentSlug       *string        `json:"department_slug"`
	OrganizerLabel       string         `json:"organizer_label"`
	Speakers             []Speaker      `json:"speakers"`
	Format               string         `json:"format"`
	Location             string         `json:"location"`
	OnlineURL            *string        `json:"online_url"`
	OnlineAccessPolicy   string         `json:"online_access_policy"`
	StartsAt             time.Time      `json:"starts_at"`
	EndsAt               time.Time      `json:"ends_at"`
	RegistrationOpensAt  *time.Time     `json:"registration_opens_at"`
	RegistrationClosesAt *time.Time     `json:"registration_closes_at"`
	Visibility           string         `json:"visibility"`
	Eligibility          string         `json:"eligibility"`
	Featured             bool           `json:"featured"`
	Capacity             *int           `json:"capacity"`
	WaitlistEnabled      bool           `json:"waitlist_enabled"`
	Agenda               []AgendaItem   `json:"agenda"`
	Resources            []ResourceLink `json:"resources"`
	RecapMD              string         `json:"recap_md"`
}

type Registration struct {
	ID               string     `json:"id"`
	ActivityID       string     `json:"activity_id"`
	UserID           string     `json:"user_id"`
	Status           string     `json:"status"`
	WaitlistPosition *int       `json:"waitlist_position"`
	RegisteredAt     time.Time  `json:"registered_at"`
	PromotedAt       *time.Time `json:"promoted_at"`
	CancelledAt      *time.Time `json:"cancelled_at"`
	Note             *string    `json:"note"`
}

type AdminRegistration struct {
	Registration
	LoginName       string `json:"login_name"`
	DisplayName     string `json:"display_name"`
	AttendanceCount int    `json:"attendance_count"`
}

type AttendanceRecord struct {
	ID                 string     `json:"id"`
	ActivityID         string     `json:"activity_id"`
	CheckpointID       string     `json:"checkpoint_id"`
	CheckpointTitle    string     `json:"checkpoint_title"`
	CheckpointKind     string     `json:"checkpoint_kind"`
	UserID             string     `json:"user_id"`
	LoginName          string     `json:"login_name"`
	DisplayName        string     `json:"display_name"`
	Status             string     `json:"status"`
	VerificationMethod string     `json:"verification_method"`
	IsLate             bool       `json:"is_late"`
	CheckedInAt        time.Time  `json:"checked_in_at"`
	OverrideReason     *string    `json:"override_reason"`
	RevokedAt          *time.Time `json:"revoked_at"`
	RevokeReason       *string    `json:"revoke_reason"`
	SupersedesID       *string    `json:"supersedes_id"`
}

type AuditEvent struct {
	ID            string    `json:"id"`
	OccurredAt    time.Time `json:"occurred_at"`
	CorrelationID string    `json:"correlation_id"`
	Operation     string    `json:"operation"`
	ActorSource   string    `json:"actor_source"`
	ActorID       *string   `json:"actor_id"`
	ActivityID    *string   `json:"activity_id"`
	TargetType    string    `json:"target_type"`
	TargetID      *string   `json:"target_id"`
	TargetUserID  *string   `json:"target_user_id"`
	BeforeState   *string   `json:"before_state"`
	AfterState    string    `json:"after_state"`
	Reason        *string   `json:"reason"`
}

type PulseSession struct {
	ID              string     `json:"id"`
	ActivityID      string     `json:"activity_id"`
	CheckpointID    string     `json:"checkpoint_id"`
	Status          string     `json:"status"`
	RotationSeconds int        `json:"rotation_seconds"`
	GraceSeconds    int        `json:"grace_seconds"`
	OpenedAt        time.Time  `json:"opened_at"`
	PausedAt        *time.Time `json:"paused_at"`
	ClosedAt        *time.Time `json:"closed_at"`
}

type PulseLiveChallenge struct {
	SequenceNo   int64     `json:"sequence_no"`
	QRURL        string    `json:"qr_url"`
	ManualCode   string    `json:"manual_code"`
	IssuedAt     time.Time `json:"issued_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	GraceUntil   time.Time `json:"grace_until"`
	RotationSecs int       `json:"rotation_seconds"`
}

// PulseStats distinguishes bounded eligible cohorts from open-access checkpoints and pending from final absence.
// PulseStats 明确区分有界资格名单与开放签到节点，并在签到未结束前将未到者计为待签到而非缺席。
type PulseStats struct {
	RegisteredCount int      `json:"registered_count"`
	EligibleCount   *int     `json:"eligible_count"`
	CheckedInCount  int      `json:"checked_in_count"`
	PendingCount    *int     `json:"pending_count"`
	LateCount       int      `json:"late_count"`
	AbsentCount     *int     `json:"absent_count"`
	RevokedCount    int      `json:"revoked_count"`
	AttendanceRate  *float64 `json:"attendance_rate"`
}

type PulseConsoleState struct {
	ActivityID          string              `json:"activity_id"`
	ActivitySlug        string              `json:"activity_slug"`
	ActivityTitle       string              `json:"activity_title"`
	ActivityStatus      string              `json:"activity_status"`
	ServerNow           time.Time           `json:"server_now"`
	Checkpoints         []Checkpoint        `json:"checkpoints"`
	ActiveCheckpointID  string              `json:"active_checkpoint_id"`
	Session             *PulseSession       `json:"session"`
	Challenge           *PulseLiveChallenge `json:"challenge"`
	Stats               PulseStats          `json:"stats"`
	HasProjectionToken  bool                `json:"has_projection_token"`
	ProjectionExpiresAt *time.Time          `json:"projection_expires_at"`
	Attendance          []AttendanceRecord  `json:"attendance"`
}

// PulseDisplayState contains strictly public/aggregate fields safe for a shared projector screen.
// PulseDisplayState 仅包含适合公开投影展示的活动信息与聚合统计，不含参与者隐私数据。
type PulseDisplayState struct {
	ActivityID      string              `json:"activity_id"`
	ActivitySlug    string              `json:"activity_slug"`
	ActivityTitle   string              `json:"activity_title"`
	ActivityStatus  string              `json:"activity_status"`
	Categories      []string            `json:"categories"`
	Location        string              `json:"location"`
	StartsAt        time.Time           `json:"starts_at"`
	EndsAt          time.Time           `json:"ends_at"`
	CheckpointID    string              `json:"checkpoint_id"`
	CheckpointTitle string              `json:"checkpoint_title"`
	CheckpointKind  string              `json:"checkpoint_kind"`
	SessionStatus   string              `json:"session_status"`
	ServerNow       time.Time           `json:"server_now"`
	TokenExpiresAt  *time.Time          `json:"token_expires_at,omitempty"`
	Challenge       *PulseLiveChallenge `json:"challenge"`
	Stats           PulseStats          `json:"stats"`
}

type PulseScanContext struct {
	ActivityID           string     `json:"activity_id"`
	ActivitySlug         string     `json:"activity_slug"`
	ActivityTitle        string     `json:"activity_title"`
	ActivityStatus       string     `json:"activity_status"`
	Categories           []string   `json:"categories"`
	Location             string     `json:"location"`
	StartsAt             time.Time  `json:"starts_at"`
	EndsAt               time.Time  `json:"ends_at"`
	CheckpointID         string     `json:"checkpoint_id"`
	CheckpointTitle      string     `json:"checkpoint_title"`
	CheckpointKind       string     `json:"checkpoint_kind"`
	SessionStatus        string     `json:"session_status"`
	AllowQR              bool       `json:"allow_qr"`
	AllowCode            bool       `json:"allow_code"`
	RequirePasskey       bool       `json:"require_passkey"`
	RequireRegistration  bool       `json:"require_registration"`
	Authenticated        bool       `json:"authenticated"`
	UserDisplayName      *string    `json:"user_display_name"`
	UserLoginName        *string    `json:"user_login_name"`
	MyRegistrationStatus *string    `json:"my_registration_status"`
	Eligible             bool       `json:"eligible"`
	AlreadyCheckedIn     bool       `json:"already_checked_in"`
	ChallengeValid       bool       `json:"challenge_valid"`
	ExpiresAt            *time.Time `json:"expires_at"`
	ServerNow            time.Time  `json:"server_now"`
}

type CheckInRequest struct {
	ActivityID   string `json:"activity_id"`
	CheckpointID string `json:"checkpoint_id"`
	QRToken      string `json:"qr_token"`
	Code         string `json:"code"`
	StepUpID     string `json:"step_up_id"`
}

type ActivityPass struct {
	ActivityID         string           `json:"activity_id"`
	ActivitySlug       string           `json:"activity_slug"`
	ActivityTitle      string           `json:"activity_title"`
	Categories         []string         `json:"categories"`
	Location           string           `json:"location"`
	StartsAt           time.Time        `json:"starts_at"`
	EndsAt             time.Time        `json:"ends_at"`
	ActivityStatus     string           `json:"activity_status"`
	UserID             string           `json:"user_id"`
	DisplayName        string           `json:"display_name"`
	LoginName          string           `json:"login_name"`
	RegistrationStatus *string          `json:"registration_status"`
	Completed          bool             `json:"completed"`
	RequiredCount      int              `json:"required_count"`
	CompletedCount     int              `json:"completed_count"`
	FirstCheckedInAt   *time.Time       `json:"first_checked_in_at"`
	Checkpoints        []CheckpointMark `json:"checkpoints"`
}

type PassportItem struct {
	ActivityID         string           `json:"activity_id"`
	ActivitySlug       string           `json:"activity_slug"`
	ActivityTitle      string           `json:"activity_title"`
	Categories         []string         `json:"categories"`
	Location           string           `json:"location"`
	Format             string           `json:"format"`
	StartsAt           time.Time        `json:"starts_at"`
	EndsAt             time.Time        `json:"ends_at"`
	ActivityStatus     string           `json:"activity_status"`
	RegistrationStatus *string          `json:"registration_status"`
	WaitlistPosition   *int             `json:"waitlist_position"`
	RegisteredAt       *time.Time       `json:"registered_at"`
	Completed          bool             `json:"completed"`
	RequiredCount      int              `json:"required_count"`
	CompletedCount     int              `json:"completed_count"`
	Checkpoints        []CheckpointMark `json:"checkpoints"`
	Upcoming           bool             `json:"upcoming"`
}

type PassportSummary struct {
	TotalRegistered int            `json:"total_registered"`
	TotalWaitlisted int            `json:"total_waitlisted"`
	TotalAttended   int            `json:"total_attended"`
	TotalCompleted  int            `json:"total_completed"`
	UpcomingCount   int            `json:"upcoming_count"`
	Items           []PassportItem `json:"items"`
}

type PublicFilter struct {
	Scope    string
	Category string
	Q        string
	Featured bool
	Sort     string
	Limit    int
}

type AdminFilter struct {
	Status   string
	Category string
	Q        string
	Limit    int
}

type AuditFilter struct {
	ActivityID string
	Operation  string
	Limit      int
}

type AuditPage struct {
	Events []AuditEvent `json:"events"`
}

type StepUpIntent struct {
	Purpose      string `json:"purpose"`
	ActivityID   string `json:"activity_id"`
	Version      int64  `json:"version,omitempty"`
	Action       string `json:"action,omitempty"`
	UserID       string `json:"user_id,omitempty"`
	CheckpointID string `json:"checkpoint_id,omitempty"`
	AttendanceID string `json:"attendance_id,omitempty"`
	IsLate       *bool  `json:"is_late,omitempty"`
	Reason       string `json:"reason,omitempty"`
	QRToken      string `json:"qr_token,omitempty"`
	Code         string `json:"code,omitempty"`
}

type ProjectionTokenIssued struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CanonicalUUID validates and normalizes a standard 36-character UUID without database driver dependencies.
// CanonicalUUID 校验并规范化标准 36 位 UUID 字符串，不依赖数据库驱动。
func CanonicalUUID(id string) (string, bool) {
	if len(id) != 36 {
		return "", false
	}
	var out [36]byte
	for i := range 36 {
		c := id[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return "", false
			}
			out[i] = '-'
			continue
		}
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
			out[i] = c
		case c >= 'A' && c <= 'F':
			out[i] = c + ('a' - 'A')
		default:
			return "", false
		}
	}
	return string(out[:]), true
}

func validSingleLine(s string, minLen, maxLen int) bool {
	if !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	n := utf8.RuneCountInString(strings.TrimSpace(s))
	return n >= minLen && utf8.RuneCountInString(s) <= maxLen
}

func validMultiline(s string, maxLen int) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxLen {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

func ValidSlug(slug string) bool {
	return len(slug) >= 3 && len(slug) <= 80 && slugPattern.MatchString(slug)
}

func ValidHTTPSURL(raw string) bool {
	if len(raw) == 0 || len(raw) > 500 || strings.IndexFunc(raw, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

func ValidCoverURL(raw *string) bool {
	if raw == nil || *raw == "" {
		return true
	}
	s := *raw
	if len(s) > 500 || strings.Contains(s, "..") || strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return false
	}
	if staticCoverRegexp.MatchString(s) {
		return true
	}
	return ValidHTTPSURL(s)
}

func ValidCategory(c string) bool {
	return categoryPattern.MatchString(c)
}

func validCategories(codes []string) bool {
	if len(codes) < 1 || len(codes) > 12 {
		return false
	}
	for i, code := range codes {
		if !ValidCategory(code) || slices.Contains(codes[:i], code) {
			return false
		}
	}
	return true
}

func (in *ActivityCategoryInput) Validate() error {
	in.NameZH = strings.TrimSpace(in.NameZH)
	in.NameEN = strings.TrimSpace(in.NameEN)
	if !validSingleLine(in.NameZH, 1, 48) || !validSingleLine(in.NameEN, 1, 48) {
		return ErrInvalid
	}
	return nil
}

func ValidFormat(f string) bool {
	return f == FormatOffline || f == FormatOnline || f == FormatHybrid
}

func ValidVisibility(v string) bool {
	return v == VisibilityPublic || v == VisibilityAuthenticated || v == VisibilityMember
}

func ValidEligibility(e string) bool {
	return e == EligibilityAuthenticated || e == EligibilityActiveMember
}

func ValidOnlineAccessPolicy(p string) bool {
	return p == OnlineAccessPublic || p == OnlineAccessAuthenticated || p == OnlineAccessRegistered
}

func ValidCheckpointKind(k string) bool {
	return k == CheckpointCheckIn || k == CheckpointCheckpoint || k == CheckpointCheckOut
}

func ValidReason(r string) (string, bool) {
	trimmed := strings.TrimSpace(r)
	return trimmed, trimmed != "" && utf8.RuneCountInString(trimmed) <= 240 && audit.SafeText(trimmed)
}

func ValidateInput(in *ActivityInput, requireSlug bool) error {
	if in == nil {
		return ErrInvalid
	}
	in.Slug = strings.TrimSpace(strings.ToLower(in.Slug))
	if requireSlug && !ValidSlug(in.Slug) {
		return ErrInvalid
	}
	if in.Slug != "" && !ValidSlug(in.Slug) {
		return ErrInvalid
	}
	in.Title = strings.TrimSpace(in.Title)
	if !validSingleLine(in.Title, 1, 160) || !validMultiline(in.Summary, 400) || !validMultiline(in.DescriptionMD, 32000) || !validMultiline(in.RecapMD, 32000) {
		return ErrInvalid
	}
	if in.CoverURL != nil {
		trimmed := strings.TrimSpace(*in.CoverURL)
		if trimmed == "" {
			in.CoverURL = nil
		} else {
			in.CoverURL = &trimmed
		}
	}
	if !ValidCoverURL(in.CoverURL) {
		return ErrInvalid
	}
	if !validCategories(in.Categories) || !ValidFormat(in.Format) || !ValidVisibility(in.Visibility) || !ValidEligibility(in.Eligibility) {
		return ErrInvalid
	}
	if in.OnlineAccessPolicy == "" {
		in.OnlineAccessPolicy = OnlineAccessRegistered
	}
	if !ValidOnlineAccessPolicy(in.OnlineAccessPolicy) {
		return ErrInvalid
	}
	if in.DepartmentSlug != nil {
		d := strings.TrimSpace(*in.DepartmentSlug)
		if d == "" {
			in.DepartmentSlug = nil
		} else if d != "ai" && d != "hardware" && d != "networks" && d != "events" {
			return ErrInvalid
		} else {
			in.DepartmentSlug = &d
		}
	}
	in.OrganizerLabel = strings.TrimSpace(in.OrganizerLabel)
	in.Location = strings.TrimSpace(in.Location)
	if !validSingleLine(in.OrganizerLabel, 0, 120) || !validSingleLine(in.Location, 0, 240) {
		return ErrInvalid
	}
	if in.OnlineURL != nil {
		trimmed := strings.TrimSpace(*in.OnlineURL)
		if trimmed == "" {
			in.OnlineURL = nil
		} else if !ValidHTTPSURL(trimmed) {
			return ErrInvalid
		} else {
			in.OnlineURL = &trimmed
		}
	}
	if in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.EndsAt.After(in.StartsAt) {
		return ErrInvalid
	}
	if in.RegistrationOpensAt != nil && in.RegistrationClosesAt != nil && !in.RegistrationClosesAt.After(*in.RegistrationOpensAt) {
		return ErrInvalid
	}
	if in.Capacity != nil && (*in.Capacity < 1 || *in.Capacity > 10000) {
		return ErrInvalid
	}
	if in.Speakers == nil {
		in.Speakers = []Speaker{}
	}
	if len(in.Speakers) > 24 {
		return ErrInvalid
	}
	for i := range in.Speakers {
		in.Speakers[i].Name = strings.TrimSpace(in.Speakers[i].Name)
		in.Speakers[i].Role = strings.TrimSpace(in.Speakers[i].Role)
		in.Speakers[i].Bio = strings.TrimSpace(in.Speakers[i].Bio)
		if !validSingleLine(in.Speakers[i].Name, 1, 80) || !validSingleLine(in.Speakers[i].Role, 0, 100) || !validMultiline(in.Speakers[i].Bio, 300) {
			return ErrInvalid
		}
	}
	if in.Agenda == nil {
		in.Agenda = []AgendaItem{}
	}
	if len(in.Agenda) > 40 {
		return ErrInvalid
	}
	for i := range in.Agenda {
		in.Agenda[i].Time = strings.TrimSpace(in.Agenda[i].Time)
		in.Agenda[i].Title = strings.TrimSpace(in.Agenda[i].Title)
		in.Agenda[i].Speaker = strings.TrimSpace(in.Agenda[i].Speaker)
		in.Agenda[i].Description = strings.TrimSpace(in.Agenda[i].Description)
		if !validSingleLine(in.Agenda[i].Time, 1, 40) || !validSingleLine(in.Agenda[i].Title, 1, 140) || !validSingleLine(in.Agenda[i].Speaker, 0, 80) || !validMultiline(in.Agenda[i].Description, 400) {
			return ErrInvalid
		}
	}
	if in.Resources == nil {
		in.Resources = []ResourceLink{}
	}
	if len(in.Resources) > 30 {
		return ErrInvalid
	}
	for i := range in.Resources {
		in.Resources[i].Title = strings.TrimSpace(in.Resources[i].Title)
		in.Resources[i].URL = strings.TrimSpace(in.Resources[i].URL)
		in.Resources[i].Kind = strings.TrimSpace(in.Resources[i].Kind)
		if in.Resources[i].Kind == "" {
			in.Resources[i].Kind = "link"
		}
		if !validSingleLine(in.Resources[i].Title, 1, 120) || !ValidHTTPSURL(in.Resources[i].URL) || !validSingleLine(in.Resources[i].Kind, 1, 32) {
			return ErrInvalid
		}
	}
	return nil
}

func ValidateCheckpointInput(in *CheckpointInput) error {
	if in == nil || !ValidCheckpointKind(in.Kind) {
		return ErrInvalid
	}
	in.Title = strings.TrimSpace(in.Title)
	if !validSingleLine(in.Title, 1, 120) || in.SortOrder < 0 || in.SortOrder > 1000 {
		return ErrInvalid
	}
	if !in.AllowQR && !in.AllowCode {
		return ErrInvalid
	}
	if in.RotationSeconds == 0 {
		in.RotationSeconds = 30
	}
	if in.RotationSeconds < 8 || in.RotationSeconds > 120 || in.GraceSeconds < 0 || in.GraceSeconds > 30 {
		return ErrInvalid
	}
	if in.OpensAt != nil && in.ClosesAt != nil && !in.ClosesAt.After(*in.OpensAt) {
		return ErrInvalid
	}
	return nil
}

func hashBinding(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, ":")))
	return hex.EncodeToString(sum[:])
}

func BindCancel(activityID string, version int64, reason string) (string, error) {
	id, ok := CanonicalUUID(activityID)
	r, rok := ValidReason(reason)
	if !ok || !rok || version < 1 {
		return "", ErrInvalid
	}
	return hashBinding("activity_cancel", id, int64ToString(version), r), nil
}

func BindArchive(activityID string, version int64, reason string) (string, error) {
	id, ok := CanonicalUUID(activityID)
	r, rok := ValidReason(reason)
	if !ok || !rok || version < 1 {
		return "", ErrInvalid
	}
	return hashBinding("activity_archive", id, int64ToString(version), r), nil
}

func BindOrganizer(action, activityID, userID, reason string) (string, error) {
	aid, ok1 := CanonicalUUID(activityID)
	uid, ok2 := CanonicalUUID(userID)
	r, rok := ValidReason(reason)
	if !ok1 || !ok2 || !rok || (action != "add" && action != "revoke") {
		return "", ErrInvalid
	}
	return hashBinding("activity_organizer", action, aid, uid, r), nil
}

// BindAttendanceOverride computes the canonical target digest for manual check-in (requiring explicit isLate) or attendance revocation.
// BindAttendanceOverride 计算人工补签（强制显式传入 isLate）或签到撤销的规范化二次认证目标绑定摘要。
func BindAttendanceOverride(action, activityID, checkpointID, targetID string, isLate *bool, reason string) (string, error) {
	aid, ok1 := CanonicalUUID(activityID)
	tid, ok2 := CanonicalUUID(targetID)
	r, rok := ValidReason(reason)
	if !ok1 || !ok2 || !rok {
		return "", ErrInvalid
	}
	switch action {
	case "manual":
		cid, ok3 := CanonicalUUID(checkpointID)
		if !ok3 || isLate == nil {
			return "", ErrInvalid
		}
		lateToken := "late=false"
		if *isLate {
			lateToken = "late=true"
		}
		return hashBinding("activity_attendance_override", action, aid, cid, tid, lateToken, r), nil
	case "revoke":
		if isLate != nil {
			return "", ErrInvalid
		}
		return hashBinding("activity_attendance_override", action, aid, tid, r), nil
	default:
		return "", ErrInvalid
	}
}

func BindPulseCheckIn(activityID, checkpointID, challengeID string) (string, error) {
	aid, ok1 := CanonicalUUID(activityID)
	cid, ok2 := CanonicalUUID(checkpointID)
	chid, ok3 := CanonicalUUID(challengeID)
	if !ok1 || !ok2 || !ok3 {
		return "", ErrInvalid
	}
	return hashBinding("activity_checkin", aid, cid, chid), nil
}

func int64ToString(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	n := uint64(v)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
