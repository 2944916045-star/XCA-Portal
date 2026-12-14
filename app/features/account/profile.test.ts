import { expect, test } from "bun:test";
import {
  avatarStyle,
  profileFields,
  profilesMatch,
  unicodeLength,
  validateProfile,
} from "./profile";

test("names and biographies enforce Unicode character limits instead of UTF-16 units", () => {
  const name = "𠮷".repeat(64);
  const bio = "🚀".repeat(280);
  expect(unicodeLength(name)).toBe(64);
  expect(validateProfile({ display_name: name, bio, avatar_style: "ocean" })).toEqual({
    name: false,
    bio: false,
  });
  expect(
    validateProfile({ display_name: `${name}字`, bio: `${bio}字`, avatar_style: "forest" }),
  ).toEqual({ name: true, bio: true });
  expect(validateProfile({ display_name: "　 ", bio: "", avatar_style: "amber" })).toEqual({
    name: true,
    bio: false,
  });
});

test("profile mutations carry only editable fields and detect dirty text or avatar", () => {
  const saved = {
    display_name: "Member",
    bio: "",
    avatar_style: "default",
    updated_at: "2026-12-10T00:00:00Z",
  } as const;
  expect(profileFields(saved)).toEqual({
    display_name: "Member",
    bio: "",
    avatar_style: "default",
  });
  expect(profilesMatch(saved, profileFields(saved))).toBe(true);
  expect(profilesMatch(saved, { ...saved, avatar_style: "slate" })).toBe(false);
  expect(profilesMatch(saved, { ...saved, bio: "New text" })).toBe(false);
  expect(avatarStyle("ocean")).toBe(true);
  expect(avatarStyle("https://example.invalid/avatar.png")).toBe(false);
});
