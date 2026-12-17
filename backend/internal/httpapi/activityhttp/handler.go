package activityhttp

import (
	"context"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/authhttp"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

const (
	PublicBasePath  = "/api/v1/activities"
	AdminBasePath   = "/api/v1/admin/activities"
	AccountBasePath = "/api/v1/account/activities"

	categoryPath      = "/api/v1/activity-categories"
	adminCategoryPath = "/api/v1/admin/activity-categories"
)

func Matches(path string) bool {
	return path == categoryPath || path == adminCategoryPath || strings.HasPrefix(path, adminCategoryPath+"/") ||
		path == PublicBasePath || strings.HasPrefix(path, PublicBasePath+"/") ||
		path == AdminBasePath || strings.HasPrefix(path, AdminBasePath+"/") ||
		strings.HasPrefix(path, AccountBasePath+"/")
}

type handler struct {
	service       *activity.Service
	passkeys      *passkey.Passkeys
	cookie        transport.SessionCookie
	origin        string
	maxBody       int64
	timeout       time.Duration
	trusted       []netip.Prefix
	reads, writes authhttp.SessionBudget
}

func New(service *activity.Service, passkeys *passkey.Passkeys, cookie transport.SessionCookie, cfg *config.Config) http.Handler {
	return &handler{
		service:  service,
		passkeys: passkeys,
		cookie:   cookie,
		origin:   cfg.PublicOrigin,
		maxBody:  min(cfg.MaxBodyBytes, 128*1024),
		timeout:  cfg.DependencyTimeout,
		trusted:  cfg.TrustedProxies,
	}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	transport.SetSecurityHeaders(w)
	w.Header().Set("Referrer-Policy", "no-referrer")

	write := r.Method != http.MethodGet
	origins := r.Header.Values("Origin")
	if (write || len(origins) > 0) && (len(origins) != 1 || origins[0] != h.origin || h.origin == "") {
		transport.WriteError(w, http.StatusForbidden, "invalid_request")
		return
	}
	ip, err := transport.SourceIP(r, h.trusted)
	if err != nil {
		writeErr(w, activity.ErrUnavailable)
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

	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	if subjects := r.Header.Values("X-XCA-Expected-User"); len(subjects) > 0 {
		if len(subjects) != 1 {
			writeErr(w, activity.ErrInvalid)
			return
		}
		var sErr error
		ctx, sErr = authorization.WithExpectedSubject(ctx, subjects[0])
		if sErr != nil {
			writeErr(w, activity.ErrInvalid)
			return
		}
	}
	r = r.WithContext(ctx)
	token := h.cookie.Token(r)

	switch {
	case r.URL.Path == categoryPath || strings.HasPrefix(r.URL.Path, adminCategoryPath):
		h.serveCategories(w, r, token)
	case strings.HasPrefix(r.URL.Path, AdminBasePath):
		if token == "" {
			writeErr(w, activity.ErrUnauthenticated)
			return
		}
		h.serveAdmin(w, r, token)
	case strings.HasPrefix(r.URL.Path, AccountBasePath+"/"):
		if token == "" {
			writeErr(w, activity.ErrUnauthenticated)
			return
		}
		h.serveAccount(w, r, token)
	default:
		h.servePublic(w, r, token, ip)
	}
}

func (h *handler) serveCategories(w http.ResponseWriter, r *http.Request, token string) {
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeErr(w, activity.ErrInvalid)
		return
	}
	if r.URL.Path == categoryPath {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			writeErr(w, activity.ErrInvalid)
			return
		}
		items, err := h.service.ListCategories(r.Context())
		respond(w, http.StatusOK, struct {
			Categories []activity.ActivityCategoryPreset `json:"categories"`
		}{items}, err)
		return
	}
	if token == "" {
		writeErr(w, activity.ErrUnauthenticated)
		return
	}
	code, method, status := "", http.MethodPost, http.StatusCreated
	if r.URL.Path != adminCategoryPath {
		code = strings.TrimPrefix(r.URL.Path, adminCategoryPath+"/")
		if code == "" || strings.Contains(code, "/") {
			writeErr(w, activity.ErrNotFound)
			return
		}
		method, status = http.MethodPut, http.StatusOK
	}
	if r.Method != method {
		w.Header().Set("Allow", method)
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	var in activity.ActivityCategoryInput
	if !decodeJSON(w, r, h.maxBody, &in) {
		return
	}
	data, err := h.service.SaveCategory(r.Context(), token, code, in)
	respond(w, status, data, err)
}

func (h *handler) serveAccount(w http.ResponseWriter, r *http.Request, token string) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, AccountBasePath+"/")
	if rest == "passport" {
		data, err := h.service.GetPassport(r.Context(), token)
		respond(w, http.StatusOK, data, err)
		return
	}
	parts := strings.Split(rest, "/")
	if len(parts) == 2 && parts[1] == "pass" {
		data, err := h.service.GetActivityPass(r.Context(), token, parts[0])
		respond(w, http.StatusOK, data, err)
		return
	}
	writeErr(w, activity.ErrNotFound)
}

func (h *handler) servePublic(w http.ResponseWriter, r *http.Request, token string, ip netip.Addr) {
	if r.URL.Path == PublicBasePath {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		q := r.URL.Query()
		limit := 50
		if raw := q.Get("limit"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 100 {
				writeErr(w, activity.ErrInvalid)
				return
			}
			limit = n
		}
		items, err := h.service.ListPublic(r.Context(), token, activity.PublicFilter{
			Scope:    q.Get("scope"),
			Category: q.Get("category"),
			Q:        q.Get("q"),
			Featured: q.Get("featured") == "true",
			Sort:     q.Get("sort"),
			Limit:    limit,
		})
		respond(w, http.StatusOK, struct {
			Activities []activity.ActivitySummary `json:"activities"`
		}{items}, err)
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, PublicBasePath+"/")
	switch rest {
	case "pulse/context":
		h.pulseContext(w, r, token, ip)
		return
	case "pulse/checkin":
		h.pulseCheckIn(w, r, token, ip)
		return
	case "step-up/options", "step-up/verify":
		if token == "" {
			writeErr(w, activity.ErrUnauthenticated)
			return
		}
		h.stepUp(w, r, token, ip, rest == "step-up/verify")
		return
	}

	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 1:
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		data, err := h.service.GetPublicBySlug(r.Context(), token, parts[0])
		respond(w, http.StatusOK, data, err)
	case len(parts) == 2 && parts[1] == "register":
		if token == "" {
			writeErr(w, activity.ErrUnauthenticated)
			return
		}
		switch r.Method {
		case http.MethodPost:
			reg, err := h.service.Register(r.Context(), token, parts[0])
			respond(w, http.StatusCreated, reg, err)
		case http.MethodDelete:
			reg, err := h.service.CancelRegistration(r.Context(), token, parts[0])
			respond(w, http.StatusOK, reg, err)
		default:
			w.Header().Set("Allow", "POST, DELETE")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		}
	case len(parts) == 3 && parts[1] == "pulse" && parts[2] == "display":
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		displayToken := strings.TrimSpace(r.Header.Get("X-XCA-Pulse-Display"))
		data, err := h.service.GetPulseDisplay(r.Context(), token, displayToken, parts[0], r.URL.Query().Get("checkpoint_id"))
		respond(w, http.StatusOK, data, err)
	default:
		writeErr(w, activity.ErrNotFound)
	}
}
