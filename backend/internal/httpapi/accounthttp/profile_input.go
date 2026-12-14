package accounthttp

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"unicode/utf8"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/internal/transport"
)

func decodeProfile(w http.ResponseWriter, r *http.Request, maxBody int64) (account.ProfileUpdate, bool) {
	var empty account.ProfileUpdate
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(r.Header.Values("Content-Type")) != 1 || err != nil || mediaType != "application/json" {
		transport.WriteError(w, http.StatusUnsupportedMediaType, "invalid_request")
		return empty, false
	}
	if maxBody < 1 || r.ContentLength > maxBody {
		transport.WriteError(w, http.StatusRequestEntityTooLarge, "invalid_request")
		return empty, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		transport.WriteDecodeError(w, err)
		return empty, false
	}
	out, ok := profileFields(raw)
	if !ok {
		transport.WriteError(w, http.StatusBadRequest, "invalid_request")
	}
	return out, ok
}

// profileFields accepts each editable field exactly once and rejects extra content.
// profileFields 仅接收各可编辑字段一次，并拒绝附加内容。
func profileFields(raw []byte) (account.ProfileUpdate, bool) {
	var input account.ProfileUpdate
	if !utf8.Valid(raw) {
		return input, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return input, false
	}
	fields := map[string]any{
		"display_name": &input.DisplayName,
		"bio":          &input.Bio,
		"avatar_style": &input.AvatarStyle,
		"version":      &input.Version,
	}
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		target := fields[name]
		if err != nil || !ok || target == nil {
			return input, false
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, target) != nil {
			return input, false
		}
		delete(fields, name)
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') || len(fields) != 0 {
		return input, false
	}
	_, err := decoder.Token()
	return input, err == io.EOF && input.Version >= 1 && input.Version <= account.MaxProfileVersion
}
