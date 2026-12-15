//go:build integration

package authorization_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/authorization"
	"github.com/getkin/kin-openapi/openapi3"
)

// Compare the migrated directory, D3 decisions and the example consumed by the browser contract test.
// 比对迁移后的目录、实际授权判断与浏览器接口测试使用的示例。
func TestCatalogMatchesPublishedRoleMatrix(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	check(t, err, nil)
	media := doc.Paths.Find("/api/v1/rbac/roles").Get.Responses.Status(200).Value.Content.Get("application/json")
	var example struct {
		Roles []authorization.CatalogRole `json:"roles"`
	}
	published := media.Examples["global"]
	if published == nil || published.Value == nil {
		t.Fatal("missing global catalog example")
	}
	raw, err := json.Marshal(published.Value.Value)
	check(t, err, nil)
	check(t, json.Unmarshal(raw, &example), nil)
	f := setup(t)
	admin, token := f.user(t, "catalog-access", false)
	_, err = f.op("bootstrap", admin, "", "")
	check(t, err, nil)
	actual, err := f.service.Catalog(f.ctx, token)
	check(t, err, nil)
	if len(actual) != len(example.Roles) || len(actual) != 3 {
		t.Fatalf("catalog role count: database=%d published=%d", len(actual), len(example.Roles))
	}
	var allPermissions []authorization.Permission
	for _, role := range example.Roles {
		index := slices.IndexFunc(actual, func(row authorization.CatalogRole) bool { return row.Role == role.Role })
		slices.Sort(role.Permissions)
		if index < 0 || !reflect.DeepEqual(actual[index], role) {
			t.Fatalf("published role differs from installed catalog: %s", role.Role)
		}
		if !role.RequiresActiveMember || role.WebDelegable != authorization.IsWebDelegable(role.Role) {
			t.Fatalf("unexpected eligibility for role %s", role.Role)
		}
		allPermissions = append(allPermissions, role.Permissions...)
		if role.Role == authorization.AccessAdmin {
			continue
		}
		user, session := f.user(t, "catalog-"+string(role.Role), role.RequiresActiveMember)
		_, err := f.op("grant", user, "", role.Role)
		check(t, err, nil)
		effective, err := f.service.MyPermissions(f.ctx, session)
		check(t, err, nil)
		if !slices.Equal(effective.Roles, []authorization.EffectiveRole{{Role: role.Role, Scope: role.Scope}}) || !slices.Equal(effective.Permissions, role.Permissions) {
			t.Fatalf("effective permissions differ from the installed role: %s", role.Role)
		}
	}
	state, err := f.service.MyPermissions(f.ctx, token)
	check(t, err, nil)
	slices.Sort(state.Permissions)
	slices.Sort(allPermissions)
	if len(state.Roles) != 3 || !slices.Equal(state.Permissions, slices.Compact(allPermissions)) {
		t.Fatalf("global administrator does not have exactly the catalog union: %+v", state)
	}
}
