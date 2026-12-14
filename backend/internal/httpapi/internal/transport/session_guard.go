package transport

import (
	"net/http"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
)

// RequireGuest prevents login side effects with an existing valid session.
// RequireGuest 阻止已有有效会话的请求再次触发登录副作用。
func RequireGuest(w http.ResponseWriter, r *http.Request, sessions *session.Sessions, cookie SessionCookie) bool {
	active, err := sessions.Active(r.Context(), cookie.Token(r))
	if err != nil {
		WriteError(w, http.StatusServiceUnavailable, "service_unavailable")
		return false
	}
	if active {
		WriteError(w, http.StatusConflict, "already_authenticated")
		return false
	}
	return true
}
