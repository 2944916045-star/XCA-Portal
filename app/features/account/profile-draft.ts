import { computed, ref, shallowRef } from "vue";
import type { AccountProfile } from "./client";
import {
  normalizedEmail,
  type ProfileFields,
  prepareProfile,
  profileFields,
  profilesMatch,
  validateProfile,
  verificationFor,
} from "./profile";

export type SaveAttempt = { prepared: ProfileFields; version: number };

export class ProfileDraft {
  readonly value = ref<ProfileFields>();
  readonly validationShown = ref(false);
  private readonly baseline = shallowRef<AccountProfile>();
  private readonly rejectedVersion = ref<number>();
  private uncertain: SaveAttempt | undefined;

  readonly dirty = computed(() => {
    const baseline = this.baseline.value;
    const draft = this.value.value;
    return Boolean(baseline && draft && !profilesMatch(baseline, draft));
  });

  readonly verification = computed(() => {
    const baseline = this.baseline.value;
    const draft = this.value.value;
    return baseline && draft && verificationFor(baseline, draft);
  });

  conflictsWith(latest?: AccountProfile) {
    const baseline = this.baseline.value;
    return (
      this.dirty.value &&
      !!baseline &&
      (latest?.version !== baseline.version || this.rejectedVersion.value === baseline.version)
    );
  }

  hasNewVersion(latest?: AccountProfile) {
    return latest?.version !== this.baseline.value?.version;
  }

  reset(profile?: AccountProfile) {
    this.baseline.value = profile;
    this.value.value = profile && profileFields(profile);
    this.rejectedVersion.value = undefined;
    this.validationShown.value = false;
  }

  clear() {
    this.reset();
    this.uncertain = undefined;
  }

  keep(latest?: AccountProfile) {
    const baseline = this.baseline.value;
    const draft = this.value.value;
    if (!baseline || !latest || !draft) return false;
    const program =
      draft.college === baseline.college && draft.major === baseline.major ? latest : draft;
    this.baseline.value = latest;
    this.value.value = {
      display_name:
        draft.display_name === baseline.display_name ? latest.display_name : draft.display_name,
      bio: draft.bio === baseline.bio ? latest.bio : draft.bio,
      avatar_style:
        draft.avatar_style === baseline.avatar_style ? latest.avatar_style : draft.avatar_style,
      college: program.college,
      major: program.major,
      class_name: draft.class_name === baseline.class_name ? latest.class_name : draft.class_name,
      email: normalizedEmail(draft.email) === baseline.email ? latest.email : draft.email,
    };
    this.rejectedVersion.value = undefined;
    return true;
  }

  prepare(): SaveAttempt | undefined {
    const draft = this.value.value;
    const baseline = this.baseline.value;
    if (!draft || !baseline) return undefined;
    this.validationShown.value = true;
    const problems = validateProfile(draft, baseline.class_name);
    if (Object.values(problems).some(Boolean)) return undefined;
    return { prepared: prepareProfile(draft), version: baseline.version };
  }

  reject(version: number) {
    this.rejectedVersion.value = version;
  }

  markUncertain(attempt: SaveAttempt) {
    this.uncertain = attempt;
  }

  confirm(profile: AccountProfile) {
    this.uncertain = undefined;
    this.reset(profile);
  }

  reconcile(profile: AccountProfile) {
    const uncertain = this.uncertain;
    if (
      !uncertain ||
      profile.version <= uncertain.version ||
      !profilesMatch(uncertain.prepared, profile)
    ) {
      return false;
    }
    this.uncertain = undefined;
    const draft = this.value.value;
    if (draft && profilesMatch(prepareProfile(draft), uncertain.prepared)) {
      this.reset(profile);
    }
    return true;
  }
}
