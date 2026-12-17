import { expect, test } from "bun:test";
import {
  avatarStyle,
  classParts,
  latestClassYear,
  prepareProfile,
  profileFields,
  profilesMatch,
  replacementEmail,
  unicodeLength,
  validateProfile,
} from "./profile";

const fields = { college: "", major: "", class_name: "" };
const base = {
  ...fields,
  login_name: "member",
  real_name: "Member",
  bio: "",
  avatar_style: "default",
} as const;

test("all profiles require complete academic details; setup also requires a real name", () => {
  const blank = { ...base, real_name: "" };
  expect(validateProfile(blank)).toMatchObject({ name: false, program: true, className: true });
  expect(validateProfile(blank, true)).toMatchObject({
    name: true,
    program: true,
    className: true,
  });
  const complete = { ...base, college: "信息学院", major: "软件工程", class_name: "2015级3班" };
  expect(Object.values(validateProfile(complete, true))).not.toContain(true);
  expect(validateProfile({ ...complete, class_name: "2015级" }, true).className).toBe(true);
});

test("a chosen username is canonicalized independently of the private name", () => {
  for (const login_name of ["", " Admin ", "guest", "_member", "a b", "a".repeat(129)]) {
    expect(validateProfile({ ...base, login_name }).login).toBe(true);
  }
  const draft = { ...base, real_name: "  林一  ", login_name: "  New_ID-01 " };
  expect(prepareProfile(draft)).toMatchObject({ real_name: "林一", login_name: "new_id-01" });
  expect(profilesMatch(base, { ...base, login_name: "other" })).toBe(false);
});

test("names and biographies enforce Unicode character limits instead of UTF-16 units", () => {
  const name = "𠮷".repeat(64);
  const bio = "🚀".repeat(280);
  expect(unicodeLength(name)).toBe(64);
  expect(validateProfile({ ...base, real_name: name, bio })).toMatchObject({
    name: false,
    bio: false,
  });
  expect(validateProfile({ ...base, real_name: `${name}字`, bio: `${bio}字` })).toMatchObject({
    name: true,
    bio: true,
  });
  expect(validateProfile({ ...base, real_name: "　 " })).toMatchObject({
    name: true,
    bio: false,
  });
});

test("academic choices must form an exact pair", () => {
  const student = { ...base, college: "信息学院", major: "软件工程", class_name: "2015级1班" };
  expect(validateProfile(student).program).toBe(false);
  expect(validateProfile({ ...student, college: "", major: "" }).program).toBe(true);
  for (const field of [
    { major: "" },
    { college: "" },
    { college: "商学院" },
    { major: " 软件工程" },
  ]) {
    expect(validateProfile({ ...student, ...field }).program).toBe(true);
  }
});

test("only a different valid email can receive a change request", () => {
  const current = "member@example.test";
  expect(replacementEmail(" MEMBER@EXAMPLE.TEST ", current)).toBeUndefined();
  expect(replacementEmail(" Other@Example.Test ", current)).toBe("other@example.test");
  for (const email of [
    "",
    "a@@b",
    "bad@.host",
    "bad..name@example.test",
    "bad name@example.test",
  ]) {
    expect(replacementEmail(email, current)).toBeUndefined();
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

test("year and class must be saved together, including when replacing legacy text", () => {
  for (const number of ["1", "2", "3", "4"]) {
    const student = { ...base, class_name: `2015级${number}班` };
    expect(validateProfile(student).className).toBe(false);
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
});

test("profile mutations carry only editable fields and detect dirty text or avatar", () => {
  const saved = { ...base, email: "member@example.test", updated_at: "2026-12-10T00:00:00Z" };
  expect(profileFields(saved)).toEqual(base);
  expect(profilesMatch(saved, profileFields(saved))).toBe(true);
  expect(profilesMatch(saved, { ...saved, avatar_style: "slate" })).toBe(false);
  expect(profilesMatch(saved, { ...saved, bio: "New text" })).toBe(false);
  expect(avatarStyle("ocean")).toBe(true);
  expect(avatarStyle("https://example.invalid/avatar.png")).toBe(false);
});
