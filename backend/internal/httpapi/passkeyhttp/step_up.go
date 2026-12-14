package passkeyhttp

import (
	"net/http"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/go-webauthn/webauthn/protocol"
)

const (
	StepUpOptionsPath = ListPath + "/step-up/options"
	StepUpVerifyPath  = ListPath + "/step-up/verify"
)

var stepUpVerifyFields = passkeyJSONFields{
	"flow_id":    nil,
	"purpose":    nil,
	"credential": passkeyAuthenticationVerifyFields["credential"],
}

func (h *handler) stepUpOptions(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Purpose string `json:"purpose"`
	}
	if !decodePasskeyObject(w, r, passkeyJSONFields{"purpose": nil}, &body) {
		return
	}
	options, err := h.passkeys.StepUpOptions(r.Context(), h.cookie.Token(r), body.Purpose)
	writePasskeyJSON(w, http.StatusOK, options, err)
}

func (h *handler) stepUpVerify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		FlowID     string                                `json:"flow_id"`
		Purpose    string                                `json:"purpose"`
		Credential *protocol.CredentialAssertionResponse `json:"credential"`
	}
	if !decodePasskeyObject(w, r, stepUpVerifyFields, &body) {
		return
	}
	if body.FlowID == "" || !validPasskeyAssertionFields(body.Credential) {
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.passkeys.VerifyStepUp(r.Context(), h.cookie.Token(r), body.Purpose, body.FlowID, body.Credential); err != nil {
		writePasskeyError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
