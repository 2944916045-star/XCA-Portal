import { expect, test } from "bun:test";
import {
  avatarStyle,
  classParts,
  latestClassYear,
  profileFields,
  profilesMatch,
  unicodeLength,
  validateProfile,
  verificationFor,
} from "./profile";

const fields = { college: "", major: "", class_name: "", email: "member@example.test" };
const base = { ...fields, display_name: "Member", bio: "", avatar_style: "default" } as const;

test("names and biographies enforce Unicode character limits instead of UTF-16 units", () => {
  const name = "𠮷".repeat(64);
  const bio = "🚀".repeat(280);
  expect(unicodeLength(name)).toBe(64);
  expect(validateProfile({ ...base, display_name: name, bio })).toMatchObject({
    name: false,
    bio: false,
  });
  expect(validateProfile({ ...base, display_name: `${name}字`, bio: `${bio}字` })).toMatchObject({
    name: true,
    bio: true,
  });
  expect(validateProfile({ ...base, display_name: "　 " })).toMatchObject({
    name: true,
    bio: false,
  });
});

test("academic choices must form an exact pair and changes require verification", () => {
  const student = { ...base, college: "信息学院", major: "软件工程", class_name: "2015级1班" };
  expect(validateProfile(student).program).toBe(false);
  expect(validateProfile(base).program).toBe(false);
  for (const field of [
    { major: "" },
    { college: "" },
    { college: "商学院" },
    { major: " 软件工程" },
  ]) {
    expect(validateProfile({ ...student, ...field }).program).toBe(true);
  }
  expect(verificationFor(base, student)).toBe("current");
  expect(verificationFor(student, base)).toBe("current");
  expect(verificationFor(base, { ...base, email: " MEMBER@EXAMPLE.TEST " })).toBeUndefined();
  expect(verificationFor(base, { ...base, email: "other@example.test" })).toBe("both");
  for (const email of [
    "",
    "a@@b",
    "bad@.host",
    "bad..name@example.test",
    "bad name@example.test",
  ]) {
    expect(validateProfile({ ...base, email }).email).toBe(true);
  }
});

test("the next entry year opens only after September in Beijing", () => {
  for (const [date, expected] of [
    ["2026-01-01T00:00:00+08:00", 2025],
    ["2026-09-01T00:00:00+08:00", 2025],
    ["2026-09-30T15:59:59.999Z", 2025],
    ["2026-09-30T16:00:00Z", 2026],
    ["2027-01-01T00:00:00+08:00", 2026],
  ] as const) {
    const latest = latestClassYear(Date.parse(date));
    expect(latest).toBe(expected);
    expect(classParts(`${expected}级4班`, latest)?.number).toBe("4");
    expect(classParts(`${expected + 1}级1班`, latest)).toBeUndefined();
  }
});

test("year and class are saved together; legacy text can only be kept or cleared", () => {
  for (const number of ["1", "2", "3", "4"]) {
    const student = { ...base, class_name: `2015级${number}班` };
    expect(validateProfile(student).className).toBe(false);
    expect(verificationFor(base, student)).toBe("current");
  }
  for (const class_name of [
    "2014级1班",
    "2015级",
    "1班",
    "2015级0班",
    "2015级5班",
    "2015级01班",
    "甲班",
    " 2015级2班 ",
  ]) {
    expect(validateProfile({ ...base, class_name }).className).toBe(true);
  }
  expect(validateProfile({ ...base, class_name: "甲班" }, "甲班").className).toBe(false);
  expect(validateProfile({ ...base, class_name: "乙班" }, "甲班").className).toBe(true);
  expect(validateProfile(base, "甲班").className).toBe(false);
});

test("profile mutations carry only editable fields and detect dirty text or avatar", () => {
  const saved = { ...base, updated_at: "2026-12-10T00:00:00Z" };
  expect(profileFields(saved)).toEqual(base);
  expect(profilesMatch(saved, profileFields(saved))).toBe(true);
  expect(profilesMatch(saved, { ...saved, avatar_style: "slate" })).toBe(false);
  expect(profilesMatch(saved, { ...saved, bio: "New text" })).toBe(false);
  expect(avatarStyle("ocean")).toBe(true);
  expect(avatarStyle("https://example.invalid/avatar.png")).toBe(false);
});
