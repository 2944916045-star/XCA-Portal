import type { AdminOptions } from "./database.mjs";

export declare function initPostgresDatabase(
  deployDir: string,
  envFiles: string[],
  options: AdminOptions & { writeHba?: string; backupComposeFile?: string },
): void;
export declare function restoreDatabase(
  envFiles: string[],
  options: AdminOptions & { in: string; confirm: boolean; sha256?: string },
): void;
export declare function inspectNetworkSubnet(networkName: string): string;
export declare function renderPgHba(
  templateContent: string,
  params: {
    dbName: string;
    migratorRole: string;
    appRole: string;
    xcaSubnet: string;
    adminUser?: string;
    osUser?: string;
  },
): string;
export declare function writePgHbaCandidate(outPath: string, rendered: string): void;
export declare function buildPostRestorePrivilegeSql(
  dbName: string,
  migratorRole: string,
  appRole: string,
): string;
export declare function ensureNetwork(networkName: string): string;
