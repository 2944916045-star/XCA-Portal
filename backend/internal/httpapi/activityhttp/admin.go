package activityhttp

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

func (h *handler) serveAdmin(w http.ResponseWriter, r *http.Request, token string) {
	if r.URL.Path == AdminBasePath {
		switch r.Method {
		case http.MethodGet:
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
			items, err := h.service.ListAdmin(r.Context(), token, activity.AdminFilter{
				Status:   q.Get("status"),
				Category: q.Get("category"),
				Q:        q.Get("q"),
				Limit:    limit,
			})
			respond(w, http.StatusOK, struct {
				Activities []activity.ActivitySummary `json:"activities"`
			}{items}, err)
		case http.MethodPost:
			var in activity.ActivityInput
			if !decodeJSON(w, r, h.maxBody, &in) {
				return
			}
			data, err := h.service.Create(r.Context(), token, in)
			respond(w, http.StatusCreated, data, err)
		default:
			w.Header().Set("Allow", "GET, POST")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		}
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, AdminBasePath+"/")
	if rest == "audit" {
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
		page, err := h.service.ListAudit(r.Context(), token, activity.AuditFilter{
			ActivityID: q.Get("activity_id"),
			Operation:  q.Get("operation"),
			Limit:      limit,
		})
		respond(w, http.StatusOK, page, err)
		return
	}

	parts := strings.Split(rest, "/")
	activityID := parts[0]

	switch len(parts) {
	case 1:
		switch r.Method {
		case http.MethodGet:
			data, err := h.service.GetAdminByID(r.Context(), token, activityID)
			respond(w, http.StatusOK, data, err)
		case http.MethodPut:
			var req struct {
				Version int64 `json:"version"`
				activity.ActivityInput
			}
			if !decodeJSON(w, r, h.maxBody, &req) {
				return
			}
			data, err := h.service.Update(r.Context(), token, activityID, req.Version, req.ActivityInput)
			respond(w, http.StatusOK, data, err)
		default:
			w.Header().Set("Allow", "GET, PUT")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
		}
	case 2:
		h.serveAdminSubresource(w, r, token, activityID, parts[1])
	case 3:
		h.serveAdminItemSubresource(w, r, token, activityID, parts[1], parts[2])
	case 4:
		if isAttendanceRevokeParts(parts) {
			h.serveAttendanceRevoke(w, r, token, activityID, parts[2])
			return
		}
		writeErr(w, activity.ErrNotFound)
	case 5:
		if parts[1] == "pulse" && parts[2] == "checkpoints" {
			h.servePulseControl(w, r, token, activityID, parts[3], parts[4])
			return
		}
		writeErr(w, activity.ErrNotFound)
	default:
		writeErr(w, activity.ErrNotFound)
	}
}

func (h *handler) serveAdminSubresource(w http.ResponseWriter, r *http.Request, token, activityID, sub string) {
	switch sub {
	case "publish", "complete":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		var req struct {
			Version int64 `json:"version"`
		}
		if !decodeJSON(w, r, h.maxBody, &req) {
			return
		}
		var data activity.ActivityDetail
		var err error
		if sub == "publish" {
			data, err = h.service.Publish(r.Context(), token, activityID, req.Version)
		} else {
			data, err = h.service.Complete(r.Context(), token, activityID, req.Version)
		}
		respond(w, http.StatusOK, data, err)
	case "cancel", "archive":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		var req struct {
			Version  int64  `json:"version"`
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
		var data activity.ActivityDetail
		var err error
		if sub == "cancel" {
			data, err = h.service.Cancel(r.Context(), token, activityID, req.Version, req.Reason, req.StepUpID)
		} else {
			data, err = h.service.Archive(r.Context(), token, activityID, req.Version, req.Reason, req.StepUpID)
		}
		respond(w, http.StatusOK, data, err)
	case "organizers":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		var req struct {
			UserID   string `json:"user_id"`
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
		org, err := h.service.AddOrganizer(r.Context(), token, activityID, req.UserID, req.Reason, req.StepUpID)
		respond(w, http.StatusCreated, org, err)
	case "checkpoints":
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		in, ok := decodeCheckpointInput(w, r, h.maxBody)
		if !ok {
			return
		}
		cp, err := h.service.UpsertCheckpoint(r.Context(), token, activityID, "", in)
		respond(w, http.StatusCreated, cp, err)
	case "registrations":
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		items, err := h.service.ListRegistrations(r.Context(), token, activityID, r.URL.Query().Get("status"))
		respond(w, http.StatusOK, struct {
			Registrations []activity.AdminRegistration `json:"registrations"`
		}{items}, err)
	case "pulse":
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		data, err := h.service.GetPulseConsole(r.Context(), token, activityID, r.URL.Query().Get("checkpoint_id"))
		respond(w, http.StatusOK, data, err)
	case "export":
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		filename, csvBytes, err := h.service.ExportCSV(r.Context(), token, activityID, r.URL.Query().Get("kind"))
		if err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(csvBytes)
	default:
		writeErr(w, activity.ErrNotFound)
	}
}

func (h *handler) serveAdminItemSubresource(w http.ResponseWriter, r *http.Request, token, activityID, sub, itemID string) {
	switch sub {
	case "organizers":
		if r.Method != http.MethodDelete {
			w.Header().Set("Allow", "DELETE")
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
		err := h.service.RevokeOrganizer(r.Context(), token, activityID, itemID, req.Reason, req.StepUpID)
		respond(w, http.StatusNoContent, nil, err)
	case "checkpoints":
		if itemID == "" {
			writeErr(w, activity.ErrInvalid)
			return
		}
		if r.Method == http.MethodDelete {
			err := h.service.DeleteCheckpoint(r.Context(), token, activityID, itemID)
			respond(w, http.StatusNoContent, nil, err)
			return
		}
		if r.Method != http.MethodPut {
			w.Header().Set("Allow", "PUT, DELETE")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		in, ok := decodeCheckpointInput(w, r, h.maxBody)
		if !ok {
			return
		}
		cp, err := h.service.UpsertCheckpoint(r.Context(), token, activityID, itemID, in)
		respond(w, http.StatusOK, cp, err)
	case "registrations":
		if r.Method != http.MethodPut {
			w.Header().Set("Allow", "PUT")
			transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			return
		}
		var req struct {
			Status string `json:"status"`
			Reason string `json:"reason"`
		}
		if !decodeJSON(w, r, h.maxBody, &req) {
			return
		}
		data, err := h.service.AdjustRegistration(r.Context(), token, activityID, itemID, req.Status, req.Reason)
		respond(w, http.StatusOK, data, err)
	case "pulse":
		if itemID == "projection-token" {
			switch r.Method {
			case http.MethodPost:
				issued, err := h.service.RotateProjectionToken(r.Context(), token, activityID)
				respond(w, http.StatusCreated, struct {
					DisplayToken string    `json:"display_token"`
					ExpiresAt    time.Time `json:"expires_at"`
				}{issued.Token, issued.ExpiresAt}, err)
			case http.MethodDelete:
				err := h.service.RevokeProjectionToken(r.Context(), token, activityID)
				respond(w, http.StatusNoContent, nil, err)
			default:
				w.Header().Set("Allow", "POST, DELETE")
				transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
			}
			return
		}
		writeErr(w, activity.ErrNotFound)
	case "attendance":
		if itemID == "manual" {
			if r.Method != http.MethodPost {
				w.Header().Set("Allow", "POST")
				transport.WriteError(w, http.StatusMethodNotAllowed, "invalid_request")
				return
			}
			var req struct {
				CheckpointID string `json:"checkpoint_id"`
				UserID       string `json:"user_id"`
				IsLate       *bool  `json:"is_late"`
				Reason       string `json:"reason"`
				StepUpID     string `json:"step_up_id"`
			}
			if !decodeJSON(w, r, h.maxBody, &req) {
				return
			}
			if req.IsLate == nil {
				writeErr(w, activity.ErrInvalid)
				return
			}
			if !passkey.ValidStepUpID(req.StepUpID) {
				writeErr(w, activity.ErrStepUp)
				return
			}
			rec, err := h.service.ManualCheckIn(r.Context(), token, activityID, req.CheckpointID, req.UserID, *req.IsLate, req.Reason, req.StepUpID)
			respond(w, http.StatusCreated, rec, err)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/revoke") {
			writeErr(w, activity.ErrNotFound)
			return
		}
		writeErr(w, activity.ErrNotFound)
	default:
		writeErr(w, activity.ErrNotFound)
	}
}
