package galleryhttp

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/session"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/config"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/gallery"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

const (
	Projects = "/api/v1/gallery/projects"
	Mine     = "/api/v1/gallery/mine"
	Reviews  = "/api/v1/gallery/reviews"
)

type handler struct {
	store    *gallery.Store
	sessions *session.Sessions
	cookie   transport.SessionCookie
	origin   string
	limit    int64
}

func New(store *gallery.Store, sessions *session.Sessions, cookie transport.SessionCookie, cfg config.Config) http.Handler {
	return &handler{store, sessions, cookie, cfg.PublicOrigin, cfg.MaxBodyBytes}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	transport.SetSecurityHeaders(w)
	if r.URL.RawQuery != "" {
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if r.Method != http.MethodGet && (r.Method != http.MethodPost || r.URL.Path == Mine) {
		allow := "GET, POST"
		if r.URL.Path == Mine {
			allow = "GET"
		}
		w.Header().Set("Allow", allow)
		transport.WriteError(w, 405, "invalid_request")
		return
	}
	if r.Method == http.MethodPost {
		origins := r.Header.Values("Origin")
		if len(origins) != 1 || h.origin == "" || origins[0] != h.origin {
			transport.WriteError(w, 403, "invalid_request")
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			transport.WriteError(w, 415, "invalid_request")
			return
		}
		if h.limit < 1 || r.ContentLength > h.limit {
			transport.WriteError(w, 413, "invalid_request")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, h.limit)
	}
	ctx := r.Context()
	if r.URL.Path == Projects && r.Method == http.MethodGet {
		projects, err := h.store.Published(ctx)
		respond(w, projects, err)
		return
	}
	id, err := h.sessions.Get(ctx, h.cookie.Token(r))
	if err != nil {
		respond(w, nil, err)
		return
	}
	if id == nil {
		transport.WriteError(w, 401, "authentication_required")
		return
	}
	access, err := h.store.Access(ctx, id.UserID)
	if err != nil {
		respond(w, nil, err)
		return
	}
	if r.URL.Path == Mine {
		projects, err := h.store.Mine(ctx, id.UserID)
		respond(w, struct {
			gallery.Access
			Projects []gallery.Project `json:"projects"`
		}{access, projects}, err)
		return
	}
	if r.URL.Path == Projects {
		if !access.CanSubmit() {
			respond(w, nil, gallery.ErrForbidden)
			return
		}
		var input gallery.Submission
		if !decode(w, r, &input) {
			return
		}
		projectID, err := h.store.Submit(ctx, id.UserID, input)
		respond(w, map[string]string{"id": projectID}, err)
		return
	}
	if !access.CanReview {
		respond(w, nil, gallery.ErrForbidden)
		return
	}
	if r.Method == http.MethodGet {
		projects, err := h.store.Pending(ctx, id.UserID)
		respond(w, projects, err)
		return
	}
	var review gallery.Review
	if !decode(w, r, &review) {
		return
	}
	respond(w, nil, h.store.Review(ctx, id.UserID, review))
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		transport.WriteDecodeError(w, err)
		return false
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		transport.WriteDecodeError(w, err)
		return false
	}
	return true
}

func respond(w http.ResponseWriter, value any, err error) {
	switch {
	case errors.Is(err, gallery.ErrInvalid):
		transport.WriteError(w, 400, "invalid_request")
	case errors.Is(err, gallery.ErrForbidden):
		transport.WriteError(w, 403, "forbidden")
	case errors.Is(err, gallery.ErrConflict):
		transport.WriteError(w, 409, "conflict")
	case err != nil:
		transport.WriteError(w, 503, "service_unavailable")
	case value == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(value)
	}
}
