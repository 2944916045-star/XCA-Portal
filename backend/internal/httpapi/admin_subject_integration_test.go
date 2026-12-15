//go:build integration

package httpapi

import (
	"fmt"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/httpapi/rbachttp"
)

func TestRoleHTTPDoesNotSwitchActorsBetweenSessionCheckAndDispatch(t *testing.T) {
	f := adminSetup(t)
	ctx := t.Context()
	_, memberID := f.activeMember(t, "candidate")
	target := fmt.Sprintf(`{"user_id":%q,"role":"membership_admin","scope":"global"}`, memberID)
	intent := `{"method":"email_otp","purpose":"rbac_grant","target":` + target + `}`
	// The global administrator's cookie is valid but the user's selection belongs to a different actor.
	// Cookie 对应有效全局管理员，但当前选中的操作并不属于该账户。
	f.request(t, f.access, f.managerID, "GET", rbachttp.AssignmentsPath, "", "", 401)
	f.request(t, f.access, f.managerID, "POST", rbachttp.OptionsPath, intent, adminOrigin, 401)
	var proofs int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM passkey_step_up`).Scan(&proofs); err != nil || proofs != 0 {
		t.Fatalf("proofs after subject switch: %d %v", proofs, err)
	}
	f.request(t, f.access, f.accessID, "POST", rbachttp.OptionsPath, intent, adminOrigin, 200)
}
