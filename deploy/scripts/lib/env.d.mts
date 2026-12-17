export {
  buildSanitizedDockerEnv,
  COMPOSE_MANAGED_KEYS,
  isProductionTarget,
  parseImageReference,
  parsePostgresURL,
  REQUIRED_KEYS,
  redactSecrets,
  validateEnv,
} from "./validate.mjs";

export declare function generateBase64Secret(): string;
export declare function generateUrlSafeSecret(bytes?: number): string;
export declare function restrictPermissions(targetPath: string, mode: number): void;
export declare function writeSecretFile(filePath: string, content: string): void;
export declare function parseEnvFile(filePath: string, content?: string): Record<string, string>;
export declare function promptSecret(
  label: string,
  hasExistingSecret: boolean,
  io?: { input: NodeJS.ReadableStream; output: NodeJS.WritableStream },
): Promise<string>;
export declare function initEnvironment(
  deployDir: string,
  options: {
    env?: string;
    envFile: string;
    migrateEnvFile?: string;
    proxySecretFile?: string;
    nonInteractive?: boolean;
    rotateOtp?: boolean;
    rotateRateLimit?: boolean;
    rotateProxySecret?: boolean;
    image?: string;
    trustedProxyCidrs?: string;
    caCertPath?: string;
    postgresNetwork?: string;
  },
): Promise<void>;
export declare function updateImageReference(envFile: string, newImage: string): void;
