import type { components } from "../../../backend/api/openapi.generated";

export const avatarStyles = [
  "default",
  "ocean",
  "forest",
  "amber",
  "slate",
] as const satisfies readonly AvatarStyle[];
export type AvatarStyle = components["schemas"]["AccountAvatarStyle"];
export type ProfileInput = components["schemas"]["AccountProfileInput"];
export type ProfileFields = Omit<ProfileInput, "version">;

export const profileLimits = { name: 64, bio: 280 } as const;

export function avatarStyle(value: unknown): value is AvatarStyle {
  return avatarStyles.some((style) => style === value);
}

export function unicodeLength(value: string): number {
  return Array.from(value).length;
}

export function validateProfile(input: ProfileFields) {
  const name = unicodeLength(input.display_name.trim());
  return {
    name: name < 1 || name > profileLimits.name,
    bio: unicodeLength(input.bio) > profileLimits.bio,
  };
}

export function profileFields(profile: ProfileFields): ProfileFields {
  return {
    display_name: profile.display_name,
    bio: profile.bio,
    avatar_style: profile.avatar_style,
  };
}

export function profilesMatch(a: ProfileFields, b: ProfileFields): boolean {
  return a.display_name === b.display_name && a.bio === b.bio && a.avatar_style === b.avatar_style;
}
