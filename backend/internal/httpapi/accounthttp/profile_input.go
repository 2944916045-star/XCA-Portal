package accounthttp

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

func decodeProfile(w http.ResponseWriter, r *http.Request, maxBody int64) (account.ProfileUpdate, bool) {
	var input account.ProfileUpdate
	if !transport.DecodeObject(w, r, maxBody, map[string]any{
		"login_name":   &input.LoginName,
		"real_name":    &input.RealName,
		"bio":          &input.Bio,
		"avatar_style": &input.AvatarStyle,
		"college":      &input.College,
		"major":        &input.Major,
		"class_name":   &input.ClassName,
		"version":      &input.Version,
		"flow_id":      transport.Optional{Target: &input.FlowID},
		"code":         transport.Optional{Target: &input.Code},
		"new_email":    transport.Optional{Target: &input.NewEmail},
		"new_flow_id":  transport.Optional{Target: &input.NewFlowID},
		"new_code":     transport.Optional{Target: &input.NewCode},
	}) {
		return account.ProfileUpdate{}, false
	}
	if input.Version < 1 || input.Version > account.MaxProfileVersion {
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
		return account.ProfileUpdate{}, false
	}
	return input, true
}

func (h *handler) requestProfileCode(w http.ResponseWriter, r *http.Request, token string) {
	var input account.ProfileCodeRequest
	if !transport.DecodeObject(w, r, h.maxBody, map[string]any{
		"version":   &input.Version,
		"target":    &input.Target,
		"new_email": &input.NewEmail,
	}) {
		return
	}
	ip, err := transport.SourceIP(r, h.trusted)
	if err != nil {
		respond(w, nil, account.ErrUnavailable)
		return
	}
	challenge, err := h.accounts.RequestProfileCode(r.Context(), token, input, ip)
	if err != nil {
		respond(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Retry-After", strconv.Itoa(challenge.RetryAfterSeconds))
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(challenge)
}
