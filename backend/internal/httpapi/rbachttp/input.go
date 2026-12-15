package rbachttp

import (
	"net/url"
	"strconv"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

func grantFields(intent *authorization.Intent) map[string]any {
	fields := map[string]any{"user_id": &intent.UserID, "scope": &intent.Scope.Type}
	if intent.Purpose == "rbac_bundle" {
		fields["bundle"] = &intent.Bundle
	} else {
		fields["role"] = &intent.Role
	}
	return fields
}

func decodeIntent(raw []byte, intent *authorization.Intent) bool {
	switch intent.Purpose {
	case "rbac_grant", "rbac_bundle":
		return transport.ExactObject(raw, grantFields(intent))
	case "rbac_revoke":
		return transport.ExactObject(raw, map[string]any{"assignment_id": &intent.AssignmentID})
	}
	return false
}

func readFilter(raw string) (authorization.Filter, error) {
	result := authorization.Filter{Limit: 25}
	if len(raw) > 512 {
		return result, authorization.ErrInvalid
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return result, authorization.ErrInvalid
	}
	for k, v := range values {
		if len(v) != 1 || v[0] == "" {
			return result, authorization.ErrInvalid
		}
		switch k {
		case "limit":
			result.Limit, err = strconv.Atoi(v[0])
			if err != nil {
				return result, authorization.ErrInvalid
			}
		case "role":
			result.Role = authorization.Role(v[0])
		case "user_id":
			result.UserID = v[0]
		case "cursor":
			result.Cursor = v[0]
		case "active_only":
			if v[0] != "true" && v[0] != "false" {
				return result, authorization.ErrInvalid
			}
			result.ActiveOnly = v[0] == "true"
		default:
			return result, authorization.ErrInvalid
		}
	}
	return result, nil
}
