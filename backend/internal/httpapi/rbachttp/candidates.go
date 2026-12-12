package rbachttp

import (
	"net/http"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
)

const CandidatesPath = "/api/v1/rbac/candidates"

func (h *handler) candidates(w http.ResponseWriter, r *http.Request, token string) {
	v, err := queryValues(r.URL.RawQuery, "q", "limit", "cursor")
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	limit, err := pageLimit(v)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	page, err := h.service.Candidates(r.Context(), token, authorization.CandidateFilter{Q: v.Get("q"), Limit: limit, Cursor: v.Get("cursor")})
	respond(w, http.StatusOK, page, err)
}
