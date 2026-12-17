import type { composeBaseArgs, parseFlags } from "../deploy.mjs";

import type * as database from "./database.mjs";
import type * as release from "./release.mjs";

interface Deployment {
  id: string;
  status: string;
  exitCode: number;
  error?: string;
  activeDigest?: string;
  previousDigest: string | null;
  targetDigest: string | null;
  previousSchema: number | null;
  targetSchema: number | null;
  plan?: { pending: string[]; maintenance: boolean; backupPath: string | null };
  snapshot?: string;
  backup: database.Backup | null;
  rollbackStatus: string;
  requiresRecovery: boolean;
  history?: Deployment[];
  unfinished?: string[];
  databaseError?: string;
  stages: { name: string; status: string; durationMs?: number }[];
}
interface Services {
  tty?: boolean;
  log?(message: string): void;
  ask?(prompt: string): Promise<string>;
  run?(
    file: string,
    args: string[],
    options?: { timeout?: number; env?: Record<string, string> },
  ): string;
  fetch?(url: URL, options: RequestInit): Promise<Response>;
  pause?(ms: number): Promise<void>;
  db?: Pick<
    typeof database,
    "MAX_SCHEMA" | "readSchema" | "checkDatabase" | "checkMigration" | "backup"
  >;
  release?: typeof release;
}
export declare function runDeployment(
  command: string,
  flags: ReturnType<typeof parseFlags>,
  compose: typeof composeBaseArgs,
  services?: Services,
): Promise<Deployment>;
