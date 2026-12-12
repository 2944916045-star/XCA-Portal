package audit

import "time"

type Domain string

const (
	Membership Domain = "membership"
	RBAC       Domain = "rbac"
)

// Event contains only the business facts allowed by the versioned database schema.
// Event 只包含数据库版本约束所允许的业务事实。
type Event struct {
	ID                     string    `json:"id"`
	Domain                 Domain    `json:"domain"`
	Operation              string    `json:"operation"`
	ActorSource            string    `json:"actor_source"`
	ActorID                *string   `json:"actor_id"`
	Operator               *string   `json:"operator"`
	TargetType             string    `json:"target_type"`
	TargetUserID           *string   `json:"target_user_id"`
	InvitationID           *string   `json:"invitation_id"`
	DepartmentAssignmentID *string   `json:"department_assignment_id"`
	DepartmentSlug         *string   `json:"department_slug"`
	RoleAssignmentID       *string   `json:"role_assignment_id"`
	RoleID                 *string   `json:"role_id"`
	BeforeState            *string   `json:"before_state"`
	AfterState             string    `json:"after_state"`
	Reason                 *string   `json:"reason"`
	CorrelationID          string    `json:"correlation_id"`
	UpstreamEventID        *string   `json:"upstream_event_id"`
	OccurredAt             time.Time `json:"occurred_at"`
}
