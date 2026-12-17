import type { MessageKey, MessageParams, SiteLocale, Translator } from "../../../i18n";

export type TerminalTone = "normal" | "muted" | "success" | "error" | "accent";
export type TerminalEntry =
  | {
      id: number;
      type: "line";
      text: string;
      tone: TerminalTone;
      message?: { key: MessageKey; params?: MessageParams };
    }
  | { id: number; type: "command"; source: string; prompt: PromptIdentity }
  | { id: number; type: "banner" }
  | { id: number; type: "links"; items: { label: string; route: string }[] };
export type EntryInput = TerminalEntry extends infer T
  ? T extends { id: number }
    ? Omit<T, "id">
    : never
  : never;
export type ThemeChoice = "light" | "dark" | "system";
export type CommandGroup = "session" | "files" | "system" | "site";
export interface PromptIdentity {
  user: string;
  host: string;
  directory: string;
  status: number;
}
export interface TerminalSize {
  columns: number;
  rows: number;
}
export interface TerminalMenuItem {
  id: string;
  label: string;
  description?: string;
}
interface TerminalPrompt {
  label: string;
  kind: "text" | "email" | "secret" | "otp";
  description?: string;
  submitLabel?: string;
  error?: string;
}
export type TerminalInteraction =
  | (TerminalPrompt & { type: "prompt"; submit(value: string): void })
  | { type: "menu"; title: string; items: readonly TerminalMenuItem[]; select(id: string): void };
/**
 * Framework-neutral TUI surface; keyboard and resize events reach only the active app.
 * 与框架无关的 TUI 界面。键盘和尺寸事件仅传递给当前活动的应用。
 */
export interface TerminalApplication {
  title: string;
  lines: readonly string[];
  onKey(key: string): void;
  onResize?(size: TerminalSize): void;
  dispose?(): void;
}
export interface AuthIdentity {
  user: string;
  label: string;
}
export type AuthResult<T> =
  | { ok: true; value: T }
  | {
      ok: false;
      code:
        | "invalid_request"
        | "invalid_or_expired_code"
        | "already_authenticated"
        | "rate_limited"
        | "service_unavailable"
        | "write_coordination_unavailable";
      retryAfterSeconds?: number;
    };
export interface AuthGateway {
  getSession(signal: AbortSignal): Promise<AuthResult<AuthIdentity | null>>;
  login(
    context: Pick<CommandContext, "ask" | "choose" | "write" | "t">,
    signal: AbortSignal,
  ): Promise<AuthResult<AuthIdentity>>;
  logout(signal: AbortSignal): Promise<AuthResult<null>>;
}
export interface TerminalServices {
  getLocale?(): SiteLocale;
  navigate(route: string): Promise<void> | void;
  getTheme(): ThemeChoice;
  setTheme(value: ThemeChoice): void;
  replayIntro(): void;
  auth?: AuthGateway;
  now?: () => Date;
}
export interface CommandContext {
  t: Translator;
  services: TerminalServices;
  // Current terminal width in character cells, so output can fit the measured screen.
  // 当前终端列数，使输出能够适配实测屏幕宽度。
  columns(): number;
  listCommands(): CommandDefinition[];
  history(): string[];
  clearHistory(): void;
  clear(): void;
  workspace: import("./workspace").VirtualWorkspace;
  appearance: import("./appearance").AppearanceRegistry;
  getAppearance(): import("./appearance").TerminalAppearance;
  setAppearance(value: Partial<import("./appearance").TerminalAppearance>): void;
  identity(): PromptIdentity;
  setIdentity(identity: AuthIdentity | null): boolean;
  write(...entries: EntryInput[]): void;
  ask(request: TerminalPrompt & { timeoutMs?: number }): Promise<string>;
  choose(title: string, items: readonly TerminalMenuItem[]): Promise<string>;
  openApplication(application: TerminalApplication): void;
  closeApplication(): void;
  refresh(): void;
}
export interface CommandDefinition {
  name: string;
  summary: string;
  summaryKey?: MessageKey;
  usage: string;
  usageKey?: MessageKey;
  // Accepted values shown beneath the usage line; functions can read runtime registries.
  // 显示在用法行下方的可接受值。函数形式用于读取运行时注册表。
  usageParams?: readonly string[] | ((context: CommandContext) => readonly string[]);
  group?: CommandGroup;
  aliases?: string[];
  subcommands?: CommandDefinition[];
  complete?(args: string[], context: CommandContext): string[];
  sensitive?: boolean;
  // Sensitive commands may opt in to remembering only an argument-free invocation.
  // 敏感命令可选择仅将不带参数的调用写入历史。
  recordInvocation?: boolean;
  // Keep identity-bearing output out of saved transcripts without dropping the command itself.
  // 身份相关输出不写入终端记录，命令本身仍正常保留。
  privateOutput?: boolean;
  timeoutMs?: number;
  execute(
    args: string[],
    context: CommandContext,
    signal: AbortSignal,
  ): Promise<EntryInput[] | undefined> | EntryInput[] | undefined;
}
