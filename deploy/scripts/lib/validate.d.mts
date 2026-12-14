export declare const REQUIRED_KEYS: readonly string[];
export declare const COMPOSE_MANAGED_KEYS: readonly string[];
export declare function buildSanitizedDockerEnv(
  baseEnv?: NodeJS.ProcessEnv | Record<string, string | undefined>,
): Record<string, string | undefined>;
export declare function redactSecrets(text: string, secrets?: string[]): string;
export declare function isProductionTarget(
  values: Record<string, string>,
  options?: { env?: string; requireDigest?: boolean },
): boolean;
export declare function parseImageReference(raw: string): {
  name: string;
  tag: string | null;
  digest: string | null;
  hasDigest: boolean;
};
export declare function parsePostgresURL(
  rawUrl: string,
  label: string,
  requireVerifyFull?: boolean,
): { dbName: string; role: string; password: string; host: string; port: string };
export declare function validateCidrList(raw: string): string[];
export declare function validateEnv(
  values: Record<string, string>,
  checkCertFile: boolean,
  options?: { env?: string; requireDigest?: boolean; oidcOperator?: boolean },
): void;
