package activityhttp

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/passkeyhttp"
	"github.com/go-webauthn/webauthn/protocol"
)

func (h *handler) pulseContext(w http.ResponseWriter, r *http.Request, token string, ip netip.Addr) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	var req struct {
		Slug         string `json:"slug"`
		CheckpointID string `json:"checkpoint_id"`
		QRToken      string `json:"qr_token"`
		Code         string `json:"code"`
	}
	if !decodeJSON(w, r, h.maxBody, &req) {
		return
	}
	data, retryAfter, err := h.service.ResolveScanContext(r.Context(), token, ip, req.Slug, req.CheckpointID, req.QRToken, req.Code)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	respond(w, http.StatusOK, data, err)
}

func (h *handler) pulseCheckIn(w http.ResponseWriter, r *http.Request, token string, ip netip.Addr) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	if token == "" {
		writeErr(w, activity.ErrUnauthenticated)
		return
	}
	var req activity.CheckInRequest
	if !decodeJSON(w, r, h.maxBody, &req) {
		return
	}
	if req.StepUpID != "" && !passkey.ValidStepUpID(req.StepUpID) {
		writeErr(w, activity.ErrStepUp)
		return
	}
	pass, retryAfter, err := h.service.CheckIn(r.Context(), token, ip, req)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	respond(w, http.StatusCreated, pass, err)
}

func (h *handler) servePulseControl(w http.ResponseWriter, r *http.Request, token, activityID, checkpointID, action string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	if action == "open" {
		data, err := h.service.OpenPulseSession(r.Context(), token, activityID, checkpointID)
		respond(w, http.StatusCreated, data, err)
		return
	}
	data, err := h.service.TransitionPulseSession(r.Context(), token, activityID, checkpointID, action)
	respond(w, http.StatusOK, data, err)
}

func (h *handler) serveAttendanceRevoke(w http.ResponseWriter, r *http.Request, token, activityID, attendanceID string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	var req struct {
		Reason   string `json:"reason"`
		StepUpID string `json:"step_up_id"`
	}
	if !decodeJSON(w, r, h.maxBody, &req) {
		return
	}
	if !passkey.ValidStepUpID(req.StepUpID) {
		writeErr(w, activity.ErrStepUp)
		return
	}
	rec, err := h.service.RevokeAttendance(r.Context(), token, activityID, attendanceID, req.Reason, req.StepUpID)
	respond(w, http.StatusOK, rec, err)
}

func (h *handler) stepUp(w http.ResponseWriter, r *http.Request, token string, ip netip.Addr, verify bool) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	var req struct {
		Purpose    string                `json:"purpose"`
		Method     string                `json:"method"`
		FlowID     string                `json:"flow_id"`
		Target     activity.StepUpIntent `json:"target"`
		Credential json.RawMessage       `json:"credential"`
	}
	if !decodeJSON(w, r, h.maxBody, &req) {
		return
	}
	req.Target.Purpose = req.Purpose
	var credential *protocol.CredentialAssertionResponse
	if verify {
		var ok bool
		if passkey.ValidStepUpID(req.FlowID) {
			credential, ok = passkeyhttp.DecodeBoundAssertion(req.Credential)
		}
		if !ok {
			writeErr(w, activity.ErrInvalid)
			return
		}
	} else {
		if req.Method != "passkey" && req.Method != "email_otp" {
			writeErr(w, activity.ErrInvalid)
			return
		}
		if req.Purpose == "activity_checkin" && req.Method != "passkey" {
			writeErr(w, activity.ErrInvalid)
			return
		}
	}
	binding, retryAfter, err := h.service.CheckStepUpIntent(r.Context(), token, ip, req.Target)
	if retryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	if verify {
		err := h.passkeys.VerifyBoundStepUp(r.Context(), token, req.Purpose, binding, req.FlowID, credential)
		respond(w, http.StatusNoContent, nil, err)
		return
	}
	if req.Method == "passkey" {
		options, err := h.passkeys.BoundStepUpOptions(r.Context(), token, req.Purpose, binding)
		respond(w, http.StatusOK, options, err)
		return
	}
	proof, err := h.passkeys.BoundOTPProof(r.Context(), token, req.Purpose, binding)
	respond(w, http.StatusOK, struct {
		StepUpID string `json:"step_up_id"`
	}{proof}, err)
}

func isAttendanceRevokeParts(parts []string) bool {
	return len(parts) == 4 && parts[1] == "attendance" && parts[3] == "revoke" && strings.TrimSpace(parts[2]) != ""
}
