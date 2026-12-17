export interface ReleaseContext {
  env: Record<string, string>;
  run(
    file: string,
    args: string[],
    opts?: { timeout?: number; env?: Record<string, string>; raw?: boolean },
  ): string;
  pause(ms: number): Promise<void>;
}

export interface ReleaseTarget {
  release: string;
  digest: string;
}

export interface ReleaseArtifact extends ReleaseTarget {
  image: string;
  revision: string;
  migrations: string[];
  blobs: string[];
}

export function checkRegistry(ctx: ReleaseContext): void;
export function listReleases(ctx: ReleaseContext): ReleaseTarget[];
export function verifyRelease(ctx: ReleaseContext, target: Partial<ReleaseTarget>): ReleaseArtifact;
export function verifyImageName(ctx: ReleaseContext, image: string): string;
export function pullRelease(ctx: ReleaseContext, artifact: ReleaseArtifact): Promise<string>;
