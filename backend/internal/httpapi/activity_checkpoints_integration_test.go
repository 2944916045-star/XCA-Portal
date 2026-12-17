//go:build integration

package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/activity"
)

func TestActivityCheckpointHTTP(t *testing.T) {
	f := adminSetup(t)
	admin := f.activityAdmin(t)
	const path = "/api/v1/admin/activities"
	const draft = `{"slug":"checkpoint-contract","title":"Workshop","format":"offline","categories":["workshop"],
		"visibility":"public","eligibility":"authenticated","starts_at":"2030-02-01T00:00:00Z","ends_at":"2030-02-01T01:00:00Z"}`
	var detail activity.ActivityDetail
	body := f.request(t, admin, "", "POST", path, draft, adminOrigin, 201)
	if err := json.Unmarshal([]byte(body), &detail); err != nil || len(detail.Checkpoints) != 1 {
		t.Fatalf("missing default checkpoint: %v", err)
	}
	base := path + "/" + detail.ID
	collection := base + "/checkpoints"
	const input = `{"kind":"checkpoint","title":"Workshop","allow_qr":true,"allow_code":false}`
	var cp activity.Checkpoint
	body = f.request(t, admin, "", "POST", collection, input, adminOrigin, 201)
	if err := json.Unmarshal([]byte(body), &cp); err != nil || cp.ID == "" {
		t.Fatalf("missing created checkpoint: %v", err)
	}
	item := collection + "/" + cp.ID
	const edit = `{"kind":"check_out","title":"Exit","allow_qr":true,"allow_code":false,"require_passkey":true,"rotation_seconds":12}`
	body = f.request(t, admin, "", "PUT", item, edit, adminOrigin, 200)
	if err := json.Unmarshal([]byte(body), &cp); err != nil || cp.Kind != "check_out" || cp.Title != "Exit" || !cp.RequirePasskey || cp.RotationSeconds != 12 {
		t.Fatalf("checkpoint update: %s %v", body, err)
	}
	f.request(t, nil, "", "DELETE", item, "", adminOrigin, 401)
	f.request(t, admin, f.managerID, "DELETE", item, "", adminOrigin, 401)
	f.request(t, admin, "", "DELETE", item, "", "https://evil.example", 403)
	f.request(t, f.manager, f.managerID, "DELETE", item, "", adminOrigin, 403)
	f.request(t, admin, "", "DELETE", item, "", adminOrigin, 204)
	f.request(t, admin, "", "DELETE", item, "", adminOrigin, 404)
	entry := collection + "/" + detail.Checkpoints[0].ID
	if body := f.request(t, admin, "", "DELETE", entry, "", adminOrigin, 409); !strings.Contains(body, `"last_checkpoint"`) {
		t.Fatalf("delete sole checkpoint: %s", body)
	}
	f.request(t, admin, "", "POST", base+"/publish", `{"version":1}`, adminOrigin, 200)
	f.request(t, admin, "", "POST", collection, input, adminOrigin, 201)
	pulse := base + "/pulse/checkpoints/" + detail.Checkpoints[0].ID
	f.request(t, admin, "", "POST", pulse+"/open", "", adminOrigin, 201)
	if body := f.request(t, admin, "", "DELETE", entry, "", adminOrigin, 409); !strings.Contains(body, `"checkpoint_session_active"`) {
		t.Fatalf("delete active checkpoint: %s", body)
	}
	if body := f.request(t, admin, "", "PUT", entry, edit, adminOrigin, 409); !strings.Contains(body, `"checkpoint_has_history"`) {
		t.Fatalf("replace active checkpoint: %s", body)
	}
	f.request(t, admin, "", "POST", pulse+"/pause", "", adminOrigin, 200)
	if body := f.request(t, admin, "", "DELETE", entry, "", adminOrigin, 409); !strings.Contains(body, `"checkpoint_session_active"`) {
		t.Fatalf("delete paused checkpoint: %s", body)
	}
	f.request(t, admin, "", "POST", pulse+"/close", "", adminOrigin, 200)
	f.request(t, admin, "", "DELETE", entry, "", adminOrigin, 204)
	f.request(t, admin, "", "DELETE", entry, "", adminOrigin, 404)
	body = f.request(t, admin, "", "GET", base, "", adminOrigin, 200)
	if err := json.Unmarshal([]byte(body), &detail); err != nil || len(detail.Checkpoints) != 1 || detail.Checkpoints[0].Title != "Workshop" {
		t.Fatalf("expected only the remaining checkpoint: %v", err)
	}
}
