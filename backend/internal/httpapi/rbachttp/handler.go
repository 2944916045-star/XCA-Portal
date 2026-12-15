package rbachttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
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
	BundlePath      = AssignmentsPath + "/bundle"
	OptionsPath     = "/api/v1/rbac/step-up/options"
	VerifyPath      = "/api/v1/rbac/step-up/verify"
)

func Matches(path string) bool {
	if _, route := memberRoute(path); route != "" {
		return true
	}
	if _, route := invitationRoute(path); route != "" {
		return true
	}
	if _, detail := auditDetailID(path); detail || path == AuditPath || path == OverviewPath {
		return true
	}
	return path == MinePath || path == CatalogPath || path == OptionsPath || path == VerifyPath ||
		path == CandidatesPath || path == AssignmentsPath || strings.HasPrefix(path, AssignmentsPath+"/")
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
	w = securityResponse{w}
	w.Header().Set("Referrer-Policy", "no-referrer")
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
	if !write && (r.ContentLength != 0 || len(r.TransferEncoding) != 0) ||
		r.URL.RawQuery != "" && (write || !acceptsQuery(r.URL.Path)) {
		respond(w, 0, nil, authorization.ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	if subjects := r.Header.Values("X-XCA-Expected-User"); len(subjects) > 0 {
		var err error
		if len(subjects) != 1 {
			respond(w, 0, nil, authorization.ErrInvalid)
			return
		}
		ctx, err = authorization.WithExpectedSubject(ctx, subjects[0])
		if err != nil {
			respond(w, 0, nil, err)
			return
		}
	}
	r = r.WithContext(ctx)
	if id, detail := auditDetailID(r.URL.Path); detail {
		data, err := h.service.AuditEvent(ctx, token, id)
		respond(w, http.StatusOK, data, err)
		return
	}
	if id, route := memberRoute(r.URL.Path); route != "" {
		h.member(w, r, token, id, route)
		return
	}
	if id, route := invitationRoute(r.URL.Path); route != "" {
		h.invitation(w, r, token, id, route)
		return
	}
	if write {
		h.write(w, r, token)
		return
	}
	h.read(w, r, token)
}

func acceptsQuery(path string) bool {
	return path == MembersPath || path == InvitationsPath || path == AssignmentsPath || path == CandidatesPath || path == AuditPath
}

func allowed(path string) string {
	if _, detail := auditDetailID(path); detail {
		return "GET"
	}
	if _, kind := invitationRoute(path); kind != "" {
		switch kind {
		case "invitations":
			return "GET, POST"
		case "invitation":
			return "GET, DELETE"
		default:
			return "POST"
		}
	}
	_, route := memberRoute(path)
	switch route {
	case "members", "detail":
		return "GET"
	case "status", "departments":
		return "PUT"
	case "options", "verify":
		return "POST"
	}
	switch path {
	case MinePath, CatalogPath, CandidatesPath, AuditPath, OverviewPath:
		return "GET"
	case AssignmentsPath:
		return "GET, POST"
	case OptionsPath, VerifyPath, BundlePath:
		return "POST"
	default:
		return "DELETE"
	}
}

func (h *handler) read(w http.ResponseWriter, r *http.Request, token string) {
	ctx := r.Context()
	switch r.URL.Path {
	case OverviewPath:
		data, err := h.service.Overview(ctx, token)
		respond(w, http.StatusOK, data, err)
	case AuditPath:
		h.auditList(w, r, token)
	case MinePath:
		data, err := h.service.MyPermissions(ctx, token)
		respond(w, http.StatusOK, data, err)
	case CatalogPath:
		data, err := h.service.Catalog(ctx, token)
		respond(w, http.StatusOK, struct {
			Roles []authorization.CatalogRole `json:"roles"`
		}{data}, err)
	case CandidatesPath:
		h.candidates(w, r, token)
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
	case AssignmentsPath, BundlePath:
		h.grant(w, r, token)
		return
	default:
		var proof, reason string
		if !transport.DecodeObject(w, r, h.maxBody, map[string]any{"step_up_id": &proof, "reason": &reason}) {
			return
		}
		intent := authorization.Intent{Purpose: "rbac_revoke", AssignmentID: strings.TrimPrefix(r.URL.Path, AssignmentsPath+"/")}
		h.change(w, ctx, token, intent, proof, reason, http.StatusOK)
	}
}

func (h *handler) grant(w http.ResponseWriter, r *http.Request, token string) {
	var proof, reason string
	intent := authorization.Intent{Purpose: "rbac_grant"}
	if r.URL.Path == BundlePath {
		intent.Purpose = "rbac_bundle"
	}
	fields := grantFields(&intent)
	fields["step_up_id"], fields["reason"] = &proof, &reason
	if !transport.DecodeObject(w, r, h.maxBody, fields) {
		return
	}
	h.change(w, r.Context(), token, intent, proof, reason, http.StatusCreated)
}

func (h *handler) change(w http.ResponseWriter, ctx context.Context, token string, intent authorization.Intent, proof, reason string, status int) {
	if !passkey.ValidStepUpID(proof) {
		respond(w, 0, nil, authorization.ErrStepUp)
		return
	}
	if intent.Purpose == "rbac_bundle" {
		data, err := h.service.WebGrantBundle(ctx, token, intent, proof, reason, h.passkeys.ConsumeBoundStepUp)
		respond(w, status, struct {
			Assignments []authorization.Assignment `json:"assignments"`
		}{data}, err)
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
	if !transport.DecodeObject(w, r, h.maxBody, fields) {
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
	purpose = intent.StepUpPurpose()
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
