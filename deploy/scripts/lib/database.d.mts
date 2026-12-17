export declare const MAX_SCHEMA: number;

export type AdminOptions = {
  container?: string;
  osUser?: string;
  adminUser?: string;
  adminDatabase?: string;
};

export type ArchiveRunner = (
  args: string[],
  inputFd: number | null,
  outputFd: number | null,
) => string;
export type DatabaseContext = {
  env: Record<string, string>;
  options: AdminOptions;
  run: (file: string, args: string[]) => string;
  runArchive?: ArchiveRunner;
};
export type Backup = { path: string; sha256: string; bytes: number };
export type Schema = { version: number; dirty: boolean };

export declare function discover(ctx: DatabaseContext, host: string): string;
export declare function checkDatabase(ctx: DatabaseContext): void;
export declare function readSchema(ctx: DatabaseContext): Schema;
export declare function checkMigration(
  ctx: DatabaseContext,
  version: number,
  stopped: boolean,
): void;
export declare function backup(ctx: DatabaseContext, outPath: string): Backup;

export declare function assertSafeIdentifier(value: string, label: string): void;
export declare function postgresAdmin(
  options: AdminOptions & { container: string },
): Required<AdminOptions>;
export declare function adminExec(
  admin: Required<AdminOptions>,
  command: string,
  options?: { input?: boolean; database?: string | null; port?: string; readOnly?: boolean },
): string[];
export declare const runArchive: ArchiveRunner;
export declare function verifyArchive(
  admin: Required<AdminOptions>,
  path: string,
  run: ArchiveRunner,
  expectedSha?: string,
  restore?: (fd: number) => void,
): Backup;
