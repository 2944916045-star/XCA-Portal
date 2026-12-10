package rbachttp

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

func decode(w http.ResponseWriter, r *http.Request, maxBody int64, fields map[string]any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(r.Header.Values("Content-Type")) != 1 || err != nil || media != "application/json" {
		transport.WriteError(w, http.StatusUnsupportedMediaType, "invalid_request")
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		transport.WriteDecodeError(w, err)
		return false
	}
	if !exactObject(raw, fields) {
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	return true
}

func exactObject(raw []byte, fields map[string]any) bool {
	if !utf8.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	for d.More() {
		token, err := d.Token()
		key, _ := token.(string)
		target := fields[key]
		var value json.RawMessage
		if err != nil || target == nil || d.Decode(&value) != nil || bytes.Equal(value, []byte("null")) || json.Unmarshal(value, target) != nil {
			return false
		}
		delete(fields, key)
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') || len(fields) != 0 {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

func decodeIntent(raw []byte, intent *authorization.Intent) bool {
	switch intent.Purpose {
	case "rbac_grant":
		return exactObject(raw, map[string]any{"user_id": &intent.UserID, "role": &intent.Role, "scope": &intent.Scope.Type})
	case "rbac_revoke":
		return exactObject(raw, map[string]any{"assignment_id": &intent.AssignmentID})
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
