package rbachttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/invitation"
)

const InvitationsPath = "/api/v1/admin/invitations"

func invitationRoute(path string) (id, kind string) {
	switch path {
	case InvitationsPath:
		return "", "invitations"
	case InvitationsPath + "/batch":
		return "", "batch"
	case InvitationsPath + "/step-up/options":
		return "", "options"
	case InvitationsPath + "/step-up/verify":
		return "", "verify"
	}
	if id, ok := strings.CutPrefix(path, InvitationsPath+"/"); ok && id != "" && !strings.ContainsRune(id, '/') {
		return id, "invitation"
	}
	return "", ""
}

func draftFields(d *az.InvitationDraft) map[string]any {
	return map[string]any{"email": &d.Email, "request_id": &d.RequestID, "ttl_us": &d.TTLUS, "reason": &d.Reason,
		"login_name": transport.Optional{Target: &d.LoginName}, "display_name": transport.Optional{Target: &d.DisplayName},
		"account_type": transport.Optional{Target: &d.AccountType}, "department_slugs": transport.Optional{Target: &d.DepartmentSlugs},
		"role_preset": transport.Optional{Target: &d.RolePreset}}
}

func invitationTarget(raw json.RawMessage) az.InvitationTarget {
	if batch, ok := decodeBatch(raw); ok {
		return batch
	}
	var draft az.InvitationDraft
	if transport.ExactObject(raw, draftFields(&draft)) {
		return draft
	}
	var revoke az.InvitationRevocation
	if transport.ExactObject(raw, map[string]any{"invitation_id": &revoke.ID, "reason": &revoke.Reason}) {
		return revoke
	}
	return nil
}

func decodeBatch(raw json.RawMessage) (az.InvitationBatch, bool) {
	var batch az.InvitationBatch
	var rows []json.RawMessage
	if !transport.ExactObject(raw, map[string]any{"recipients": &rows, "ttl_us": &batch.TTLUS, "reason": &batch.Reason}) ||
		len(rows) == 0 || len(rows) > invitation.MaxBatchSize {
		return az.InvitationBatch{}, false
	}
	for _, data := range rows {
		var r az.InvitationRecipient
		if !transport.ExactObject(data, map[string]any{"email": &r.Email, "request_id": &r.RequestID,
			"login_name": transport.Optional{Target: &r.LoginName}, "display_name": transport.Optional{Target: &r.DisplayName},
			"account_type": transport.Optional{Target: &r.AccountType}, "department_slugs": transport.Optional{Target: &r.DepartmentSlugs},
			"role_preset": transport.Optional{Target: &r.RolePreset}}) {
			return az.InvitationBatch{}, false
		}
		batch.Recipients = append(batch.Recipients, r)
	}
	return batch, true
}

func (h *handler) invitationBatch(w http.ResponseWriter, r *http.Request, token string) {
	var raw json.RawMessage
	var proof string
	if !transport.DecodeObject(w, r, h.maxBody, map[string]any{"target": &raw, "step_up_id": &proof}) {
		return
	}
	batch, valid := decodeBatch(raw)
	if !valid {
		respond(w, 0, nil, az.ErrInvalid)
		return
	}
	if !passkey.ValidStepUpID(proof) {
		respond(w, 0, nil, az.ErrStepUp)
		return
	}
	created, err := az.WithAuthorizedWrite(r.Context(), h.service, token, az.InvitationCreate, az.Global(), nil, func(tx az.WriteTx) ([]az.InvitationCreated, error) {
		return tx.CreateInvitationBatch(batch, proof)
	})
	var conflict invitation.BatchConflict
	if errors.As(err, &conflict) {
		respond(w, http.StatusConflict, map[string]any{"error": map[string]any{"code": "invitation_conflict", "position": conflict.Position}}, nil)
		return
	}
	respond(w, http.StatusCreated, created, err)
}

func (h *handler) invitation(w http.ResponseWriter, r *http.Request, token, id, kind string) {
	ctx := r.Context()
	if kind == "batch" {
		h.invitationBatch(w, r, token)
		return
	}
	if kind == "options" || kind == "verify" {
		h.adminStepUp(w, r, token, kind == "verify", func(raw json.RawMessage) (string, string, error) {
			target := invitationTarget(raw)
			if target == nil {
				return "", "", az.ErrInvalid
			}
			intent, err := az.WithAuthorizedRead(ctx, h.service, token, target.Permission(), az.Global(), func(tx az.ReadTx) (az.InvitationIntent, error) {
				return tx.InvitationBinding(target)
			})
			return intent.Purpose, intent.Binding, err
		})
		return
	}
	if r.Method == http.MethodGet {
		if id == "" {
			h.invitationList(w, r, token)
			return
		}
		item, err := az.WithAuthorizedRead(ctx, h.service, token, az.InvitationRead, az.Global(), func(tx az.ReadTx) (az.AdminInvitation, error) {
			return tx.Invitation(id)
		})
		respond(w, http.StatusOK, item, err)
		return
	}
	var proof string
	var draft az.InvitationDraft
	revoke := az.InvitationRevocation{ID: id}
	var fields map[string]any
	if r.Method == http.MethodDelete {
		fields = map[string]any{"reason": &revoke.Reason}
	} else {
		fields = draftFields(&draft)
	}
	fields["step_up_id"] = &proof
	if !transport.DecodeObject(w, r, h.maxBody, fields) {
		return
	}
	if !passkey.ValidStepUpID(proof) {
		respond(w, 0, nil, az.ErrStepUp)
		return
	}
	if r.Method == http.MethodDelete {
		_, err := az.WithAuthorizedWrite(ctx, h.service, token, az.InvitationRevoke, az.Global(), nil, func(tx az.WriteTx) (struct{}, error) {
			return struct{}{}, tx.RevokeInvitation(revoke, proof)
		})
		respond(w, http.StatusNoContent, nil, err)
		return
	}
	created, err := az.WithAuthorizedWrite(ctx, h.service, token, az.InvitationCreate, az.Global(), nil, func(tx az.WriteTx) (az.InvitationCreated, error) {
		return tx.CreateInvitation(draft, proof)
	})
	respond(w, http.StatusCreated, created, err)
}

func (h *handler) invitationList(w http.ResponseWriter, r *http.Request, token string) {
	v, err := queryValues(r.URL.RawQuery, "status", "creator_id", "request_id", "request_ids", "from", "to", "cursor", "limit")
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	limit, err := pageLimit(v)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	filter := az.InvitationFilter{Status: v.Get("status"), CreatorID: v.Get("creator_id"), RequestID: v.Get("request_id"),
		From: v.Get("from"), To: v.Get("to"), Cursor: v.Get("cursor"), Limit: limit}
	if v.Has("request_ids") {
		filter.RequestIDs = strings.Split(v.Get("request_ids"), ",")
	}
	page, err := az.WithAuthorizedRead(r.Context(), h.service, token, az.InvitationRead, az.Global(), func(tx az.ReadTx) (az.InvitationPage, error) {
		return tx.Invitations(filter)
	})
	respond(w, http.StatusOK, page, err)
}
