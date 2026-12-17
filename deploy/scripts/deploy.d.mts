export declare function runDocker(args: string[], cwd?: string): void;
export declare function composeBaseArgs(envFiles: string[]): string[];
export declare function loadMergedEnv(envFiles: string[]): Record<string, string>;
export declare function parseFlags(
  argv: string[],
  resolvePath?: (file: string) => string,
): {
  envFiles: string[];
  options: Record<string, string | boolean | undefined>;
  passthrough: string[];
};
