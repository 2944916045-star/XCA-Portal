package account

import (
	"errors"
	"strings"
	"testing"
)

func TestProfileValidation(t *testing.T) {
	good := ProfileUpdate{Version: 1, DisplayName: " " + strings.Repeat("學", 64) + " ", Bio: strings.Repeat("網", 280), AvatarStyle: "ocean"}
	accepted, err := cleanProfile(good)
	if err != nil || accepted.DisplayName != strings.TrimSpace(good.DisplayName) || accepted.Bio != good.Bio {
		t.Fatalf("exact Unicode limits rejected: %v", err)
	}
	for _, invalid := range []ProfileUpdate{
		{Version: 1, DisplayName: "  ", AvatarStyle: "default"},
		{Version: 1, DisplayName: strings.Repeat("字", 65), AvatarStyle: "default"},
		{Version: 1, DisplayName: "A", Bio: strings.Repeat("字", 281), AvatarStyle: "default"},
		{Version: 1, DisplayName: "A\nB", AvatarStyle: "default"},
		{Version: 1, DisplayName: "A", Bio: "X\x00Y", AvatarStyle: "default"},
		{Version: 1, DisplayName: "A", Bio: "\xff", AvatarStyle: "default"},
		{Version: 1, DisplayName: "A", AvatarStyle: "remote.png"},
		{Version: 0, DisplayName: "A", AvatarStyle: "default"},
		{Version: MaxProfileVersion + 1, DisplayName: "A", AvatarStyle: "default"},
	} {
		if _, err := cleanProfile(invalid); !errors.Is(err, ErrInvalidProfile) {
			t.Fatalf("invalid profile accepted: %v", err)
		}
	}
	for _, style := range []string{"default", "ocean", "forest", "amber", "slate"} {
		if _, err := cleanProfile(ProfileUpdate{Version: 1, DisplayName: "A", AvatarStyle: style}); err != nil {
			t.Fatalf("style %q rejected: %v", style, err)
		}
	}
}
