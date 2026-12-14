package passkeyhttp_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi"
)

func TestStepUpRouteRequiresSessionAndOrigin(t *testing.T) {
	handler, err := httpapi.NewAuthHandler(nil, nil, passkeyHTTPConfig())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, origin, body, code string
		status                   int
	}{
		{"/options", "", `{"purpose":"register"}`, "invalid_request", 403},
		{"/options", passkeyOrigin, `{"purpose":"register"}`, "authentication_required", 401},
		{"/options", passkeyOrigin, `{"purpose":"login"}`, "invalid_request", 400},
		{"/verify", passkeyOrigin, `{"purpose":"register","flow_id":"YQ"}`, "invalid_request", 400},
	} {
		r := httptest.NewRequest(http.MethodPost, passkeyListPath+"/step-up"+tc.path, strings.NewReader(tc.body))
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		assertPasskeyResponse(t, w.Result(), w.Body.String(), tc.status, tc.code)
	}
}
