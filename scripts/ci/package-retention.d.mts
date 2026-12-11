type VersionResponse = {
  id: number;
  name: string;
  created_at: string;
  updated_at: string;
  metadata: { container: { tags: string[] } };
};
type Version = {
  id: number;
  digest: string;
  tags: string[];
  created: number;
  updated: number;
};
type RetentionPlan = { versions: Version[]; candidates: Version[] };

export declare const CONFIRMATION: string;
export declare function planRetention(
  rawVersions: VersionResponse[],
  protectedDigests: Set<string>,
  now?: number,
): RetentionPlan;
export declare function parseProtectedDigests(input?: string): Set<string>;
export declare function parseReviewedVersions(input?: string): Map<number, string>;
export declare function assertReleaseIndex(bytes: Buffer, digest: string): void;
export declare function applyReviewed(options: {
  plan: RetentionPlan;
  protectedDigests: Set<string>;
  reviewed: Map<number, string>;
  confirmation: string;
  currentVersion: (id: number) => Promise<VersionResponse>;
  inspectIndex: (digest: string) => Promise<Buffer>;
  deleteVersion: (id: number) => Promise<void>;
}): Promise<void>;
