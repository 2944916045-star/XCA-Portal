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
