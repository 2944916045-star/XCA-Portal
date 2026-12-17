package account

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAcademicProfileValidation(t *testing.T) {
	valid := ProfileUpdate{Version: 1, LoginName: "reader", AvatarStyle: "default", ClassName: "2015级1班"}
	for college, majors := range majorsByCollege {
		for _, major := range majors {
			input := valid
			input.College, input.Major = college, major
			if got, err := cleanProfile(input); err != nil || got.ClassName != valid.ClassName {
				t.Errorf("rejected %s / %s: %v", college, major, err)
			}
		}
	}
	for _, pair := range [][2]string{
		{"", "法学"}, {"法学院", ""}, {"信息学院", "法学"}, {"经济学院 ", "经济学"},
		{"统计与数据科学学院", "数据科学与大数据技术"}, {"数学学院", "数据科学"},
		{"信息学院", "计算机"}, {"其他学院", "其他专业"},
	} {
		input := valid
		input.College, input.Major = pair[0], pair[1]
		if _, err := cleanProfile(input); !errors.Is(err, ErrInvalidProfile) {
			t.Errorf("accepted unlisted pair %q", pair)
		}
	}
	for _, class := range []string{strings.Repeat("班", 65), "班\n级", "\x00", "\xff"} {
		input := valid
		input.ClassName = class
		if _, err := cleanProfile(input); !errors.Is(err, ErrInvalidProfile) {
			t.Errorf("accepted invalid class %q", class)
		}
	}
}

func TestProfileClassYearAndNumber(t *testing.T) {
	open := time.Date(2026, time.September, 30, 16, 0, 0, 0, time.UTC)
	before := open.Add(-time.Nanosecond)
	for _, value := range []string{"2015级1班", "2015级2班", "2015级3班", "2015级4班", "2025级4班"} {
		if !validClassName(value, before) {
			t.Errorf("rejected allowed class %q", value)
		}
	}
	for _, value := range []string{"", "2014级1班", "2027级1班", "2015级0班", "2015级5班", "2015级01班", "2015级", "1班", "甲班", " 2015级1班 "} {
		if validClassName(value, open) {
			t.Errorf("accepted invalid class %q", value)
		}
	}
	for _, now := range []time.Time{open.AddDate(0, -8, 0), open.AddDate(0, 0, -30), before} {
		if validClassName("2026级1班", now) {
			t.Errorf("2026 cohort was available too early at %v", now)
		}
	}
	if !validClassName("2026级1班", open) || !validClassName("2026级1班", open.AddDate(0, 4, 0)) {
		t.Fatal("2026 cohort unavailable after September in Beijing")
	}
}

func TestProfileValidation(t *testing.T) {
	good := ProfileUpdate{Version: 1, LoginName: " Reader-01_A ", RealName: " " + strings.Repeat("𠮷", 64) + " ", Bio: strings.Repeat("網", 280), AvatarStyle: "ocean"}
	accepted, err := cleanProfile(good)
	if err != nil || accepted.LoginName != "reader-01_a" || accepted.RealName != strings.TrimSpace(good.RealName) || accepted.Bio != good.Bio {
		t.Fatalf("normalization or exact Unicode limits rejected: %v", err)
	}
	for _, login := range []string{"", "  ", " GUEST ", "root", "_reader", "a.b", "two names", strings.Repeat("a", 129)} {
		invalid := good
		invalid.LoginName = login
		if _, err := cleanProfile(invalid); !errors.Is(err, ErrInvalidProfile) {
			t.Errorf("accepted invalid login %q", login)
		}
	}
	for _, invalid := range []ProfileUpdate{
		{Version: 1, LoginName: "a", RealName: strings.Repeat("字", 65), AvatarStyle: "default"},
		{Version: 1, LoginName: "a", RealName: "A\nB", AvatarStyle: "default"},
		{Version: 1, LoginName: "a", RealName: "A\t", AvatarStyle: "default"},
		{Version: 1, LoginName: "a", RealName: "\xff", AvatarStyle: "default"},
		{Version: 1, LoginName: "a", Bio: strings.Repeat("字", 281), AvatarStyle: "default"},
		{Version: 1, LoginName: "a", Bio: "X\x00Y", AvatarStyle: "default"},
		{Version: 1, LoginName: "a", Bio: "\xff", AvatarStyle: "default"},
		{Version: 1, LoginName: "a", AvatarStyle: "remote.png"},
		{Version: 0, LoginName: "a", AvatarStyle: "default"},
		{Version: MaxProfileVersion + 1, LoginName: "a", AvatarStyle: "default"},
	} {
		if _, err := cleanProfile(invalid); !errors.Is(err, ErrInvalidProfile) {
			t.Fatalf("invalid profile accepted: %v", err)
		}
	}
	for _, style := range []string{"default", "ocean", "forest", "amber", "slate"} {
		if saved, err := cleanProfile(ProfileUpdate{Version: 1, LoginName: "a", RealName: "  ", AvatarStyle: style}); err != nil || saved.RealName != "" {
			t.Fatalf("style %q with blank real name rejected: %v", style, err)
		}
	}
}
