package accounthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strconv"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/ratelimit"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

const (
	MePath          = "/api/v1/account/me"
	ProfilePath     = "/api/v1/account/profile"
	ProfileCodePath = ProfilePath + "/code"
	MembershipPath  = "/api/v1/account/membership"
	DepartmentsPath = "/api/v1/departments"
)

type service interface {
	Me(context.Context, string) (account.Me, error)
	Profile(context.Context, string) (account.Profile, error)
	UpdateProfile(context.Context, string, account.ProfileUpdate) (account.Profile, error)
	RequestProfileCode(context.Context, string, account.ProfileCodeRequest, netip.Addr) (account.ProfileChallenge, error)
	Membership(context.Context, string) (*account.Membership, error)
	Departments(context.Context) ([]account.Department, error)
}

type handler struct {
	accounts service
	cookie   transport.SessionCookie
	origin   string
	maxBody  int64
	trusted  []netip.Prefix
}

func New(accounts service, cookie transport.SessionCookie, cfg *config.Config) http.Handler {
	return &handler{accounts: accounts, cookie: cookie, origin: cfg.PublicOrigin, maxBody: min(cfg.MaxBodyBytes, 8*1024), trusted: cfg.TrustedProxies}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	transport.SetSecurityHeaders(w)
	allow := http.MethodGet
	allowed := r.Method == http.MethodGet
	switch r.URL.Path {
	case ProfilePath:
		allow, allowed = "GET, PUT", allowed || r.Method == http.MethodPut
	case ProfileCodePath:
		allow, allowed = http.MethodPost, r.Method == http.MethodPost
	}
	if !allowed {
		w.Header().Set("Allow", allow)
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		return
	}
	write := r.Method != http.MethodGet
	if write && (h.maxBody < 1 || r.ContentLength > h.maxBody) {
		transport.WriteError(w, http.StatusRequestEntityTooLarge, "invalid_request")
		return
	}
	origins := r.Header.Values("Origin")
	if (write || (r.URL.Path != DepartmentsPath && len(origins) > 0)) &&
		(len(origins) != 1 || origins[0] != h.origin || h.origin == "") {
		transport.WriteError(w, http.StatusForbidden, "invalid_request")
		return
	}
	ctx := r.Context()
	token := h.cookie.Token(r)
	switch r.URL.Path {
	case MePath:
		data, err := h.accounts.Me(ctx, token)
		respond(w, data, err)
	case ProfilePath:
		if write {
			if input, ok := decodeProfile(w, r, h.maxBody); ok {
				data, err := h.accounts.UpdateProfile(ctx, token, input)
				respond(w, data, err)
			}
			return
		}
		data, err := h.accounts.Profile(ctx, token)
		respond(w, data, err)
	case ProfileCodePath:
		h.requestProfileCode(w, r, token)
	case MembershipPath:
		data, err := h.accounts.Membership(ctx, token)
		respond(w, struct {
			Membership *account.Membership `json:"membership"`
		}{data}, err)
	case DepartmentsPath:
		data, err := h.accounts.Departments(ctx)
		if data == nil {
			data = []account.Department{}
		}
		respond(w, struct {
			Departments []account.Department `json:"departments"`
		}{data}, err)
	default:
		transport.WriteError(w, http.StatusNotFound, "invalid_request")
	}
}

func respond(w http.ResponseWriter, data any, err error) {
	var rate *ratelimit.Error
	switch {
	case errors.As(err, &rate):
		w.Header().Set("Retry-After", strconv.Itoa(rate.RetryAfterSeconds))
		transport.WriteError(w, http.StatusTooManyRequests, "rate_limited")
	case errors.Is(err, account.ErrInvalidProfileCode):
		transport.WriteError(w, http.StatusBadRequest, "invalid_or_expired_code")
	case errors.Is(err, account.ErrUnauthenticated):
		transport.WriteError(w, http.StatusUnauthorized, "authentication_required")
	case errors.Is(err, account.ErrProfileVersionConflict):
		transport.WriteError(w, http.StatusConflict, "profile_version_conflict")
	case errors.Is(err, account.ErrLoginNameUnavailable):
		transport.WriteError(w, http.StatusConflict, "login_name_unavailable")
	case errors.Is(err, account.ErrInvalidProfile), errors.Is(err, auth.ErrInvalidRequest):
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
	case err != nil:
		transport.WriteError(w, http.StatusServiceUnavailable, "service_unavailable")
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(data)
	}
}
