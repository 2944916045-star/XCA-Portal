import type { components } from "../../../backend/api/openapi.generated";
import academics from "../../../backend/internal/account/academics.json";

export const avatarStyles = [
  "default",
  "ocean",
  "forest",
  "amber",
  "slate",
] as const satisfies readonly AvatarStyle[];
export type AvatarStyle = components["schemas"]["AccountAvatarStyle"];
export type ProfileInput = components["schemas"]["AccountProfileInput"];
export type ProfileFields = Omit<components["schemas"]["AccountProfile"], "version" | "updated_at">;
export type Verification = "current" | "both" | undefined;
export interface ProfileIssues {
  name: boolean;
  bio: boolean;
  program: boolean;
  className: boolean;
  email: boolean;
}

export const profileLimits = { name: 64, bio: 280 } as const;
export const firstClassYear = 2015;
export const classNumbers = ["1", "2", "3", "4"];
const programs = new Map(Object.entries(academics));
export const colleges = Object.keys(academics);

export function majorsFor(college: string): readonly string[] {
  return programs.get(college) ?? [];
}

export function validProgram(college: string, major: string) {
  return college === "" ? major === "" : majorsFor(college).includes(major);
}

// October 1 at midnight in Beijing is September 30 at 16:00 UTC.
// 北京时间 10 月 1 日零时对应 UTC 9 月 30 日 16 时。
export function classYearOpens(year: number) {
  return Date.UTC(year, 8, 30, 16);
}

export function latestClassYear(now = Date.now()) {
  const year = new Date(now).getUTCFullYear();
  return now >= classYearOpens(year) ? year : year - 1;
}

// A year alone is an unfinished selection, never a value to save.
// 只选年级的中间状态仅用于编辑，不能提交。
export function classParts(value: string, latest = latestClassYear()) {
  const match = /^([0-9]{4})级(?:([0-9])班)?$/u.exec(value);
  if (!match) return;
  const [, year, number] = match;
  if (!year || Number(year) < firstClassYear || Number(year) > latest) return;
  if (number && !classNumbers.includes(number)) return;
  return { year, number };
}

export function normalizedEmail(email: string) {
  return email.trim().toLowerCase();
}

export function verificationFor(baseline: ProfileFields, draft: ProfileFields): Verification {
  if (normalizedEmail(draft.email) !== baseline.email) return "both";
  if (
    draft.college !== baseline.college ||
    draft.major !== baseline.major ||
    draft.class_name !== baseline.class_name
  )
    return "current";
  return undefined;
}

export function avatarStyle(value: unknown): value is AvatarStyle {
  return avatarStyles.some((style) => style === value);
}

export function unicodeLength(value: string): number {
  return Array.from(value).length;
}

export function validateProfile(input: ProfileFields, savedClass = ""): ProfileIssues {
  const name = unicodeLength(input.display_name.trim());
  const className = input.class_name;
  const email = normalizedEmail(input.email);
  return {
    name: name < 1 || name > profileLimits.name,
    bio: unicodeLength(input.bio) > profileLimits.bio,
    program: !validProgram(input.college, input.major),
    className: className !== savedClass && className !== "" && !classParts(className)?.number,
    email:
      email.length > 254 ||
      !/^[!-~]+$/.test(email) ||
      !/^[^@]+@[^@]+$/.test(email) ||
      /(^\.|\.$|\.\.|\.@|@\.)/.test(email),
  };
}

export function prepareProfile(draft: ProfileFields): ProfileFields {
  return {
    ...draft,
    display_name: draft.display_name.trim(),
    email: normalizedEmail(draft.email),
  };
}

export function profileFields(profile: ProfileFields): ProfileFields {
  return {
    display_name: profile.display_name,
    bio: profile.bio,
    avatar_style: profile.avatar_style,
    college: profile.college,
    major: profile.major,
    class_name: profile.class_name,
    email: profile.email,
  };
}

export function profilesMatch(a: ProfileFields, b: ProfileFields): boolean {
  return (
    a.display_name === b.display_name &&
    a.bio === b.bio &&
    a.avatar_style === b.avatar_style &&
    a.college === b.college &&
    a.major === b.major &&
    a.class_name === b.class_name &&
    a.email === b.email
  );
}
