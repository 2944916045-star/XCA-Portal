package accounthttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XAUFE-CA/XCA-Portal/backend/internal/account"
)

func TestProfileInputAllowsOnlyExplicitEditableFields(t *testing.T) {
	const valid = `{"login_name":"example","real_name":"Example","bio":"","avatar_style":"ocean","college":"信息学院","major":"电子商务","class_name":"2015级1班","version":1}`
	decode := func(raw string) (account.ProfileUpdate, bool) {
		r := httptest.NewRequest(http.MethodPut, ProfilePath, strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		return decodeProfile(httptest.NewRecorder(), r, 2048)
	}
	p, ok := decode(valid)
	if !ok || p.LoginName != "example" || p.RealName != "Example" || p.Bio != "" || p.AvatarStyle != "ocean" || p.Version != 1 ||
		p.College != "信息学院" || p.Major != "电子商务" || p.ClassName != "2015级1班" || p.NewEmail != nil {
		t.Fatalf("valid profile not decoded: %+v", p)
	}
	for _, pair := range [][2]string{
		{`"login_name":"example",`, ""}, {`"real_name":"Example",`, ""},
		{`"login_name":"example"`, `"login_name":null`}, {`"real_name":"Example"`, `"real_name":null`},
		{`"real_name"`, `"Real_Name"`}, {`}`, `,"display_name":"Public"}`},
		{`}`, `,"profile_setup_pending":false}`}, {`}`, `,"profile_setup_required":false}`},
		{`"bio":"",`, ""}, {`"bio":""`, `"bio":null`},
		{`"bio":""`, `"bio":"","bio":"Second"`}, {`"bio":""`, `"bio":"","status":"active"`},
		{`,"version":1`, ""}, {`"version":1`, `"version":1,"version":1`},
		{`"version":1`, `"version":null`}, {`"version":1`, `"version":0`}, {`"version":1`, `"version":1.25`},
		{`"version":1`, `"version":"1"`}, {`"version":1`, `"version":9007199254740992`},
		{`"college":"信息学院",`, ""}, {`"major":"电子商务",`, ""}, {`"class_name":"2015级1班",`, ""},
		{`}`, `,"email":"victim@example.invalid"}`}, {`}`, `,"new_email":null}`},
		{`}`, `,"code":"012345","code":"123456"}`}, {`}`, `}{}`},
	} {
		raw := strings.Replace(valid, pair[0], pair[1], 1)
		if _, ok := decode(raw); ok {
			t.Errorf("accepted invalid profile shape: %s", raw)
		}
	}
}
