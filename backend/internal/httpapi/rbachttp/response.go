package rbachttp

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
)

// Log only the rejection class, never a URL, request body, credential or response.
// 安全日志只记录拒绝类别，不记录地址、正文、凭据或响应。
type securityResponse struct{ http.ResponseWriter }

func (w securityResponse) WriteHeader(status int) {
	if status >= 400 && status != http.StatusConflict {
		slog.Warn("management request rejected", "status", status)
	}
	w.ResponseWriter.WriteHeader(status)
}

func respond(w http.ResponseWriter, status int, data any, err error) {
	var limit *ratelimit.Error
	switch {
	case err == nil && status == http.StatusNoContent:
		w.WriteHeader(status)
	case err == nil:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(data)
	case errors.As(err, &limit):
		w.Header().Set("Retry-After", strconv.Itoa(limit.RetryAfterSeconds))
		transport.WriteError(w, http.StatusTooManyRequests, "rate_limited")
	case errors.Is(err, authorization.ErrUnauthenticated), errors.Is(err, passkey.ErrPasskeyUnauthenticated):
		transport.WriteError(w, http.StatusUnauthorized, "authentication_required")
	case errors.Is(err, authorization.ErrForbidden):
		transport.WriteError(w, http.StatusForbidden, "permission_denied")
	case errors.Is(err, invitation.ErrConflict), errors.Is(err, invitation.ErrNotRevocable):
		transport.WriteError(w, http.StatusConflict, "invitation_conflict")
	case errors.Is(err, invitation.ErrNotFound):
		transport.WriteError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, authorization.ErrMemberConflict):
		transport.WriteError(w, http.StatusConflict, "member_version_conflict")
	case errors.Is(err, account.ErrInvalidTransition):
		transport.WriteError(w, http.StatusConflict, "invalid_membership_transition")
	case errors.Is(err, account.ErrAccountNotFound), errors.Is(err, account.ErrDepartmentNotFound), errors.Is(err, authorization.ErrAuditNotFound):
		transport.WriteError(w, http.StatusNotFound, "not_found")
	case errors.Is(err, authorization.ErrNotFound):
		transport.WriteError(w, http.StatusNotFound, "assignment_not_found")
	case errors.Is(err, authorization.ErrConflict), errors.Is(err, authorization.ErrLastAdmin):
		transport.WriteError(w, http.StatusConflict, "assignment_conflict")
	case errors.Is(err, authorization.ErrStepUp), errors.Is(err, passkey.ErrPasskeyInvalidStepUp):
		transport.WriteError(w, http.StatusBadRequest, "invalid_or_expired_step_up")
	case errors.Is(err, passkey.ErrPasskeyRequired):
		transport.WriteError(w, http.StatusForbidden, "passkey_required")
	case errors.Is(err, passkey.ErrPasskeyRecentOTP):
		transport.WriteError(w, http.StatusForbidden, "recent_otp_required")
	case errors.Is(err, authorization.ErrInvalid), errors.Is(err, auth.ErrInvalidRequest):
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
	default:
		transport.WriteError(w, http.StatusServiceUnavailable, "service_unavailable")
	}
}
