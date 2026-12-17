package activity

import (
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity/domain"
)

// Re-export domain constants, errors, models, and pure validators for callers without exposing SQL layers.
// 为调用方统一导出活动领域常量、错误、数据结构与纯校验函数，不暴露底层 SQL 层。
const (
	CategoryTechTalk    = domain.CategoryTechTalk
	CategoryWorkshop    = domain.CategoryWorkshop
	CategoryCompetition = domain.CategoryCompetition
	CategoryClubMeeting = domain.CategoryClubMeeting
	CategoryJointEvent  = domain.CategoryJointEvent
	CategoryOther       = domain.CategoryOther

	FormatOffline = domain.FormatOffline
	FormatOnline  = domain.FormatOnline
	FormatHybrid  = domain.FormatHybrid

	VisibilityPublic        = domain.VisibilityPublic
	VisibilityAuthenticated = domain.VisibilityAuthenticated
	VisibilityMember        = domain.VisibilityMember

	EligibilityAuthenticated = domain.EligibilityAuthenticated
	EligibilityActiveMember  = domain.EligibilityActiveMember

	OnlineAccessPublic        = domain.OnlineAccessPublic
	OnlineAccessAuthenticated = domain.OnlineAccessAuthenticated
	OnlineAccessRegistered    = domain.OnlineAccessRegistered

	StatusDraft     = domain.StatusDraft
	StatusPublished = domain.StatusPublished
	StatusCompleted = domain.StatusCompleted
	StatusCancelled = domain.StatusCancelled
	StatusArchived  = domain.StatusArchived

	RegRegistered = domain.RegRegistered
	RegWaitlisted = domain.RegWaitlisted
	RegCancelled  = domain.RegCancelled
	RegRejected   = domain.RegRejected

	CheckpointCheckIn    = domain.CheckpointCheckIn
	CheckpointCheckpoint = domain.CheckpointCheckpoint
	CheckpointCheckOut   = domain.CheckpointCheckOut

	PulseOpen   = domain.PulseOpen
	PulsePaused = domain.PulsePaused
	PulseClosed = domain.PulseClosed

	MethodQR          = domain.MethodQR
	MethodCode        = domain.MethodCode
	MethodQRPasskey   = domain.MethodQRPasskey
	MethodCodePasskey = domain.MethodCodePasskey
	MethodManual      = domain.MethodManual

	DefaultProjectionTokenTTL = domain.DefaultProjectionTokenTTL
)

var (
	ErrUnauthenticated    = domain.ErrUnauthenticated
	ErrForbidden          = domain.ErrForbidden
	ErrInvalid            = domain.ErrInvalid
	ErrNotFound           = domain.ErrNotFound
	ErrConflict           = domain.ErrConflict
	ErrVersionConflict    = domain.ErrVersionConflict
	ErrUnavailable        = domain.ErrUnavailable
	ErrStepUp             = domain.ErrStepUp
	ErrNotEligible        = domain.ErrNotEligible
	ErrRegistrationClosed = domain.ErrRegistrationClosed
	ErrCapacityFull       = domain.ErrCapacityFull
	ErrChallengeInvalid   = domain.ErrChallengeInvalid
	ErrPasskeyRequired    = domain.ErrPasskeyRequired
	ErrAlreadyCheckedIn   = domain.ErrAlreadyCheckedIn
	ErrCheckpointHistory  = domain.ErrCheckpointHistory
	ErrCheckpointActive   = domain.ErrCheckpointActive
	ErrLastCheckpoint     = domain.ErrLastCheckpoint
	ErrRateLimited        = domain.ErrRateLimited
	ErrProjectionExpired  = domain.ErrProjectionExpired
	ErrProjectionRevoked  = domain.ErrProjectionRevoked
)

type (
	ActivityCategoryInput  = domain.ActivityCategoryInput
	ActivityCategoryPreset = domain.ActivityCategoryPreset

	Speaker               = domain.Speaker
	AgendaItem            = domain.AgendaItem
	ResourceLink          = domain.ResourceLink
	ActivitySummary       = domain.ActivitySummary
	ActivityDetail        = domain.ActivityDetail
	CheckpointMark        = domain.CheckpointMark
	Organizer             = domain.Organizer
	Checkpoint            = domain.Checkpoint
	CheckpointInput       = domain.CheckpointInput
	ActivityInput         = domain.ActivityInput
	Registration          = domain.Registration
	AdminRegistration     = domain.AdminRegistration
	AttendanceRecord      = domain.AttendanceRecord
	AuditEvent            = domain.AuditEvent
	PulseSession          = domain.PulseSession
	PulseLiveChallenge    = domain.PulseLiveChallenge
	PulseStats            = domain.PulseStats
	PulseConsoleState     = domain.PulseConsoleState
	PulseDisplayState     = domain.PulseDisplayState
	PulseScanContext      = domain.PulseScanContext
	CheckInRequest        = domain.CheckInRequest
	ActivityPass          = domain.ActivityPass
	PassportItem          = domain.PassportItem
	PassportSummary       = domain.PassportSummary
	PublicFilter          = domain.PublicFilter
	AdminFilter           = domain.AdminFilter
	AuditFilter           = domain.AuditFilter
	AuditPage             = domain.AuditPage
	StepUpIntent          = domain.StepUpIntent
	ProjectionTokenIssued = domain.ProjectionTokenIssued
)

var (
	ValidSlug               = domain.ValidSlug
	ValidHTTPSURL           = domain.ValidHTTPSURL
	ValidCoverURL           = domain.ValidCoverURL
	ValidCategory           = domain.ValidCategory
	ValidFormat             = domain.ValidFormat
	ValidVisibility         = domain.ValidVisibility
	ValidEligibility        = domain.ValidEligibility
	ValidOnlineAccessPolicy = domain.ValidOnlineAccessPolicy
	ValidCheckpointKind     = domain.ValidCheckpointKind
	ValidReason             = domain.ValidReason
	ValidateInput           = domain.ValidateInput
	ValidateCheckpointInput = domain.ValidateCheckpointInput
	BindCancel              = domain.BindCancel
	BindArchive             = domain.BindArchive
	BindOrganizer           = domain.BindOrganizer
	BindAttendanceOverride  = domain.BindAttendanceOverride
	BindPulseCheckIn        = domain.BindPulseCheckIn
	NormalizeManualCode     = domain.NormalizeManualCode
	SanitizeCSVCell         = domain.SanitizeCSVCell
)
