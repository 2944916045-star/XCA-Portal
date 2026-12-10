package rbachttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/authhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/passkeyhttp"
	"github.com/go-webauthn/webauthn/protocol"
)

const (
	MinePath        = "/api/v1/account/permissions"
	CatalogPath     = "/api/v1/rbac/roles"
	AssignmentsPath = "/api/v1/rbac/assignments"
	OptionsPath     = "/api/v1/rbac/step-up/options"
	VerifyPath      = "/api/v1/rbac/step-up/verify"
)

func Matches(path string) bool {
	return path == MinePath || path == CatalogPath || path == OptionsPath || path == VerifyPath ||
		path == AssignmentsPath || strings.HasPrefix(path, AssignmentsPath+"/")
}

type handler struct {
	service       *authorization.Service
	passkeys      *passkey.Passkeys
	cookie        transport.SessionCookie
	origin        string
	maxBody       int64
	timeout       time.Duration
	trusted       []netip.Prefix
	reads, writes authhttp.SessionBudget
}

func New(service *authorization.Service, passkeys *passkey.Passkeys, cookie transport.SessionCookie, cfg *config.Config) http.Handler {
	return &handler{service: service, passkeys: passkeys, cookie: cookie, origin: cfg.PublicOrigin,
		maxBody: min(cfg.MaxBodyBytes, 32*1024), timeout: cfg.DependencyTimeout, trusted: cfg.TrustedProxies}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	transport.SetSecurityHeaders(w)
	allow := allowed(r.URL.Path)
	write := r.Method != http.MethodGet
	if !slices.Contains(strings.Split(allow, ", "), r.Method) {
		w.Header().Set("Allow", allow)
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	origins := r.Header.Values("Origin")
	if (write || len(origins) > 0) && (len(origins) != 1 || origins[0] != h.origin || h.origin == "") {
		transport.WriteError(w, http.StatusForbidden, "invalid_request")
		return
	}
	ip, err := transport.SourceIP(r, h.trusted)
	if err != nil {
		respond(w, 0, nil, authorization.ErrUnavailable)
		return
	}
	budget := &h.reads
	if write {
		budget = &h.writes
	}
	if after := budget.Admit(ip, time.Now()); after > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(after))
		transport.WriteError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	token := h.cookie.Token(r)
	if token == "" {
		respond(w, 0, nil, authorization.ErrUnauthenticated)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	r = r.WithContext(ctx)
	if write {
		h.write(w, r, token)
		return
	}
	h.read(w, r, token)
}

func allowed(path string) string {
	switch path {
	case MinePath, CatalogPath:
		return "GET"
	case AssignmentsPath:
		return "GET, POST"
	case OptionsPath, VerifyPath:
		return "POST"
	default:
		return "DELETE"
	}
}

func (h *handler) read(w http.ResponseWriter, r *http.Request, token string) {
	ctx := r.Context()
	switch r.URL.Path {
	case MinePath:
		data, err := h.service.MyPermissions(ctx, token)
		respond(w, http.StatusOK, data, err)
	case CatalogPath:
		data, err := h.service.Catalog(ctx, token)
		respond(w, http.StatusOK, struct {
			Roles []authorization.CatalogRole `json:"roles"`
		}{data}, err)
	default:
		filter, err := readFilter(r.URL.RawQuery)
		if err != nil {
			respond(w, 0, nil, err)
			return
		}
		data, err := h.service.Assignments(ctx, token, filter)
		respond(w, http.StatusOK, data, err)
	}
}

func (h *handler) write(w http.ResponseWriter, r *http.Request, token string) {
	ctx := r.Context()
	switch r.URL.Path {
	case OptionsPath, VerifyPath:
		h.stepUp(w, r, token)
		return
	case AssignmentsPath:
		h.grant(w, r, token)
		return
	default:
		var proof, reason string
		if !decode(w, r, h.maxBody, map[string]any{"step_up_id": &proof, "reason": &reason}) {
			return
		}
		intent := authorization.Intent{Purpose: "rbac_revoke", AssignmentID: strings.TrimPrefix(r.URL.Path, AssignmentsPath+"/")}
		h.change(w, ctx, token, intent, proof, reason, http.StatusOK)
	}
}

func (h *handler) grant(w http.ResponseWriter, r *http.Request, token string) {
	var proof, reason, scope string
	intent := authorization.Intent{Purpose: "rbac_grant"}
	if !decode(w, r, h.maxBody, map[string]any{"user_id": &intent.UserID, "role": &intent.Role, "scope": &scope,
		"step_up_id": &proof, "reason": &reason}) {
		return
	}
	intent.Scope.Type = scope
	h.change(w, r.Context(), token, intent, proof, reason, http.StatusCreated)
}

func (h *handler) change(w http.ResponseWriter, ctx context.Context, token string, intent authorization.Intent, proof, reason string, status int) {
	if !passkey.ValidStepUpID(proof) {
		respond(w, 0, nil, authorization.ErrStepUp)
		return
	}
	data, err := h.service.WebChange(ctx, token, intent, proof, reason, h.passkeys.ConsumeBoundStepUp)
	respond(w, status, data, err)
}

func (h *handler) stepUp(w http.ResponseWriter, r *http.Request, token string) {
	var purpose, method, flow string
	var rawIntent, rawCredential json.RawMessage
	fields := map[string]any{"purpose": &purpose, "target": &rawIntent}
	verify := r.URL.Path == VerifyPath
	if verify {
		fields["flow_id"], fields["credential"] = &flow, &rawCredential
	} else {
		fields["method"] = &method
	}
	if !decode(w, r, h.maxBody, fields) {
		return
	}
	intent := authorization.Intent{Purpose: purpose}
	if !decodeIntent(rawIntent, &intent) {
		respond(w, 0, nil, authorization.ErrInvalid)
		return
	}
	var credential *protocol.CredentialAssertionResponse
	if verify {
		var ok bool
		if passkey.ValidStepUpID(flow) {
			credential, ok = passkeyhttp.DecodeBoundAssertion(rawCredential)
		}
		if !ok {
			respond(w, 0, nil, authorization.ErrInvalid)
			return
		}
	} else if method != "passkey" && method != "email_otp" {
		respond(w, 0, nil, authorization.ErrInvalid)
		return
	}
	ctx := r.Context()
	binding, err := intent.Binding()
	if err == nil {
		err = h.service.CheckIntent(ctx, token, intent)
	}
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	if verify {
		err := h.passkeys.VerifyBoundStepUp(ctx, token, purpose, binding, flow, credential)
		respond(w, http.StatusNoContent, nil, err)
		return
	}
	h.stepOptions(ctx, w, token, method, purpose, binding)
}

func (h *handler) stepOptions(ctx context.Context, w http.ResponseWriter, token, method, purpose, binding string) {
	switch method {
	case "passkey":
		options, err := h.passkeys.BoundStepUpOptions(ctx, token, purpose, binding)
		respond(w, http.StatusOK, options, err)
	case "email_otp":
		proof, err := h.passkeys.BoundOTPProof(ctx, token, purpose, binding)
		respond(w, http.StatusOK, struct {
			StepUpID string `json:"step_up_id"`
		}{proof}, err)
	default:
		respond(w, 0, nil, authorization.ErrInvalid)
	}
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
	case errors.Is(err, authorization.ErrNotFound):
		transport.WriteError(w, http.StatusNotFound, "assignment_not_found")
	case errors.Is(err, authorization.ErrConflict):
		transport.WriteError(w, http.StatusConflict, "assignment_conflict")
	case errors.Is(err, authorization.ErrStepUp), errors.Is(err, passkey.ErrPasskeyInvalidStepUp):
		transport.WriteError(w, http.StatusBadRequest, "invalid_or_expired_step_up")
	case errors.Is(err, passkey.ErrPasskeyRecentOTP):
		transport.WriteError(w, http.StatusForbidden, "recent_otp_required")
	case errors.Is(err, authorization.ErrInvalid), errors.Is(err, auth.ErrInvalidRequest):
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
	default:
		transport.WriteError(w, http.StatusServiceUnavailable, "service_unavailable")
	}
}
