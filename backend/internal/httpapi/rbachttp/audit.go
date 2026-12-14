package rbachttp

import (
	"net/http"
	"strings"

	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

const AuditPath = "/api/v1/admin/audit"
const OverviewPath = "/api/v1/admin/overview"

func auditDetailID(path string) (string, bool) {
	id, ok := strings.CutPrefix(path, AuditPath+"/")
	return id, ok && id != "" && !strings.ContainsRune(id, '/')
}

func (h *handler) auditList(w http.ResponseWriter, r *http.Request, token string) {
	values, err := boundedQueryValues(r.URL.RawQuery, 4096, "domain", "operation", "actor_id", "operator",
		"target_type", "target_user_id", "role_assignment_id", "department_assignment_id",
		"correlation_id", "event_id", "invitation_id", "actor_source", "from", "to", "cursor", "limit")
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	limit, err := pageLimit(values)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	filter := az.AuditFilter{
		Domain: values.Get("domain"), Operation: values.Get("operation"),
		ActorID: values.Get("actor_id"), Operator: values.Get("operator"),
		ActorSource: values.Get("actor_source"), InvitationID: values.Get("invitation_id"),
		TargetType: values.Get("target_type"), TargetUserID: values.Get("target_user_id"),
		RoleAssignmentID: values.Get("role_assignment_id"), DepartmentAssignmentID: values.Get("department_assignment_id"),
		CorrelationID: values.Get("correlation_id"), EventID: values.Get("event_id"),
		From: values.Get("from"), To: values.Get("to"), Cursor: values.Get("cursor"), Limit: limit,
	}
	data, err := h.service.Audit(r.Context(), token, filter)
	respond(w, http.StatusOK, data, err)
}
