package transport

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"unicode/utf8"
)

func DecodeObject(w http.ResponseWriter, r *http.Request, maxBody int64, fields map[string]any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(r.Header.Values("Content-Type")) != 1 || err != nil || media != "application/json" {
		WriteError(w, http.StatusUnsupportedMediaType, "invalid_request")
		return false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		WriteDecodeError(w, err)
		return false
	}
	if !ExactObject(raw, fields) {
		WriteError(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	return true
}

// Optional permits omission only, never null, duplicate or unknown fields.
// 可选字段只允许省略，仍拒绝空值、重复键和未知字段。
type Optional struct{ Target any }

func ExactObject(raw []byte, fields map[string]any) bool {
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
		if field, ok := target.(Optional); ok {
			target = field.Target
		}
		var value json.RawMessage
		if err != nil || target == nil || d.Decode(&value) != nil || bytes.Equal(value, []byte("null")) || json.Unmarshal(value, target) != nil {
			return false
		}
		delete(fields, key)
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return false
	}
	for _, field := range fields {
		if _, ok := field.(Optional); !ok {
			return false
		}
	}
	_, err := d.Token()
	return err == io.EOF
}
