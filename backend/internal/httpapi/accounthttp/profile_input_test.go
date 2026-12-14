package accounthttp

import "testing"

func TestProfileInputAllowsOnlyExplicitEditableFields(t *testing.T) {
	valid := `{"display_name":"Example","bio":"","avatar_style":"ocean","version":1}`
	p, ok := profileFields([]byte(valid))
	if !ok || p.DisplayName != "Example" || p.Bio != "" || p.AvatarStyle != "ocean" || p.Version != 1 {
		t.Fatalf("valid profile not decoded: %+v", p)
	}
	for _, raw := range []string{
		`{"display_name":"Example","avatar_style":"ocean","version":1}`,
		`{"display_name":"Example","bio":null,"avatar_style":"ocean","version":1}`,
		`{"Display_Name":"Example","bio":"","avatar_style":"ocean","version":1}`,
		`{"display_name":"Example","bio":"","bio":"Second","avatar_style":"ocean","version":1}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean","version":1,"status":"active"}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean"}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean","version":1,"version":1}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean","version":null}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean","version":0}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean","version":1.25}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean","version":"1"}`,
		`{"display_name":"Example","bio":"","avatar_style":"ocean","version":9007199254740992}`,
		valid + `{}`,
	} {
		if _, ok := profileFields([]byte(raw)); ok {
			t.Errorf("accepted invalid profile shape: %s", raw)
		}
	}
}
