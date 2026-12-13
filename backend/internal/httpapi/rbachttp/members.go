package rbachttp

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/auth/passkey"
	az "github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/passkeyhttp"
)

const MembersPath = "/api/v1/admin/members"

func memberRoute(path string) (id, route string) {
	if path == MembersPath {
		return "", "members"
	}
	rest, ok := strings.CutPrefix(path, MembersPath+"/")
	if !ok || rest == "" {
		return "", ""
	}
	id, suffix, more := strings.Cut(rest, "/")
	if !more {
		return id, "detail"
	}
	switch suffix {
	case "status", "departments":
		return id, suffix
	case "step-up/options", "step-up/verify":
		return id, strings.TrimPrefix(suffix, "step-up/")
	}
	return "", ""
}

func queryValues(raw string, allowed ...string) (url.Values, error) {
	return boundedQueryValues(raw, 1024, allowed...)
}

func boundedQueryValues(raw string, maxBytes int, allowed ...string) (url.Values, error) {
	if len(raw) > maxBytes {
		return nil, az.ErrInvalid
	}
	vals, err := url.ParseQuery(raw)
	if err != nil {
		return nil, az.ErrInvalid
	}
	for key, v := range vals {
		if !slices.Contains(allowed, key) || len(v) != 1 || v[0] == "" {
			return nil, az.ErrInvalid
		}
	}
	return vals, nil
}

func pageLimit(v url.Values) (int, error) {
	if !v.Has("limit") {
		return 25, nil
	}
	n, err := strconv.Atoi(v.Get("limit"))
	if err != nil || n < 1 || n > 50 {
		return 0, az.ErrInvalid
	}
	return n, nil
}

func (h *handler) member(w http.ResponseWriter, r *http.Request, token, id, route string) {
	ctx := r.Context()
	switch route {
	case "members":
		v, err := queryValues(r.URL.RawQuery, "q", "status", "department", "account_status", "cursor", "limit")
		if err != nil {
			respond(w, 0, nil, err)
			return
		}
		limit, err := pageLimit(v)
		if err != nil {
			respond(w, 0, nil, err)
			return
		}
		data, err := az.WithAuthorizedRead(ctx, h.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (az.MemberPage, error) {
			return tx.Members(az.MemberFilter{Q: v.Get("q"), Status: v.Get("status"), Department: v.Get("department"), AccountStatus: v.Get("account_status"), Cursor: v.Get("cursor"), Limit: limit})
		})
		respond(w, 200, data, err)
	case "detail":
		data, err := az.WithAuthorizedRead(ctx, h.service, token, az.MembershipRead, az.Global(), func(tx az.ReadTx) (az.MemberDetail, error) { return tx.Member(id) })
		respond(w, 200, data, err)
	case "options", "verify":
		h.adminStepUp(w, r, token, route == "verify", func(raw json.RawMessage) (string, string, error) {
			var input az.MembershipChange
			if !transport.ExactObject(raw, memberChangeFields(&input)) {
				return "", "", az.ErrInvalid
			}
			binding, err := h.service.MembershipBinding(ctx, token, id, input)
			return az.MembershipStatusPurpose, binding, err
		})
	case "status":
		var input az.MembershipChange
		var proof string
		fields := memberChangeFields(&input)
		fields["step_up_id"] = &proof
		if !transport.DecodeObject(w, r, h.maxBody, fields) {
			return
		}
		if !passkey.ValidStepUpID(proof) {
			respond(w, 0, nil, az.ErrStepUp)
			return
		}
		_, err := az.WithAuthorizedWrite(ctx, h.service, token, az.MembershipManage, az.Global(), []string{id}, func(tx az.WriteTx) (struct{}, error) { return struct{}{}, tx.ChangeStatus(id, input, proof) })
		respond(w, 204, nil, err)
	case "departments":
		var input az.DepartmentChange
		if !transport.DecodeObject(w, r, h.maxBody, map[string]any{"version": &input.Version, "departments": &input.Departments, "reason": &input.Reason}) {
			return
		}
		_, err := az.WithAuthorizedWrite(ctx, h.service, token, az.DepartmentManage, az.Global(), []string{id}, func(tx az.WriteTx) (struct{}, error) { return struct{}{}, tx.ChangeDepartments(id, input) })
		respond(w, 204, nil, err)
	}
}

func memberChangeFields(c *az.MembershipChange) map[string]any {
	return map[string]any{"version": &c.Version, "status": &c.Status, "reason": &c.Reason}
}

func (h *handler) adminStepUp(w http.ResponseWriter, r *http.Request, token string, verify bool, resolve func(json.RawMessage) (string, string, error)) {
	var method, flow string
	var target, raw json.RawMessage
	fields := map[string]any{"target": &target}
	if verify {
		fields["flow_id"], fields["credential"] = &flow, &raw
	} else {
		fields["method"] = &method
	}
	if !transport.DecodeObject(w, r, h.maxBody, fields) {
		return
	}
	if !verify && method != "email_otp" && method != "passkey" {
		respond(w, 0, nil, az.ErrInvalid)
		return
	}
	ctx := r.Context()
	if verify {
		assertion, ok := passkeyhttp.DecodeBoundAssertion(raw)
		if !ok || !passkey.ValidStepUpID(flow) {
			respond(w, 0, nil, az.ErrInvalid)
			return
		}
		purpose, binding, err := resolve(target)
		if err == nil {
			err = h.passkeys.VerifyBoundStepUp(ctx, token, purpose, binding, flow, assertion)
		}
		respond(w, 204, nil, err)
		return
	}
	purpose, binding, err := resolve(target)
	if err != nil {
		respond(w, 0, nil, err)
		return
	}
	h.stepOptions(ctx, w, token, method, purpose, binding)
}
