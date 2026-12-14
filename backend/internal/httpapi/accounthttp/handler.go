package accounthttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

const (
	MePath          = "/api/v1/account/me"
	ProfilePath     = "/api/v1/account/profile"
	MembershipPath  = "/api/v1/account/membership"
	DepartmentsPath = "/api/v1/departments"
)

type service interface {
	Me(context.Context, string) (account.Me, error)
	Profile(context.Context, string) (account.Profile, error)
	UpdateProfile(context.Context, string, account.ProfileUpdate) (account.Profile, error)
	Membership(context.Context, string) (*account.Membership, error)
	Departments(context.Context) ([]account.Department, error)
}

type handler struct {
	accounts service
	cookie   transport.SessionCookie
	origin   string
	maxBody  int64
}

func New(accounts service, cookie transport.SessionCookie, origin string, maxBody int64) http.Handler {
	return &handler{accounts: accounts, cookie: cookie, origin: origin, maxBody: min(maxBody, 8*1024)}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	transport.SetSecurityHeaders(w)
	write := r.URL.Path == ProfilePath && r.Method == http.MethodPut
	if r.Method != http.MethodGet && !write {
		allow := http.MethodGet
		if r.URL.Path == ProfilePath {
			allow = "GET, PUT"
		}
		w.Header().Set("Allow", allow)
		transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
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
	switch {
	case errors.Is(err, account.ErrUnauthenticated):
		transport.WriteError(w, http.StatusUnauthorized, "authentication_required")
	case errors.Is(err, account.ErrProfileVersionConflict):
		transport.WriteError(w, http.StatusConflict, "profile_version_conflict")
	case errors.Is(err, account.ErrInvalidProfile):
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
	case err != nil:
		transport.WriteError(w, http.StatusServiceUnavailable, "service_unavailable")
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(data)
	}
}
