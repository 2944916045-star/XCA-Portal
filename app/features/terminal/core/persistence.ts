import { TERMINAL } from "../config";
import type { TerminalSession } from "./session";
import type { EntryInput } from "./types";

const KEY = "xca.terminal.session.v1";
const MAX_LENGTH = 256 * 1024;
const MAX_FIELD = 8192;
const tones = ["normal", "muted", "success", "error", "accent"] as const;
interface TabStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

interface Snapshot {
  version: 1;
  history: string[];
  entries: EntryInput[];
  cwd: string;
  background: string;
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function shortText(value: unknown): value is string {
  return typeof value === "string" && value.length <= MAX_FIELD;
}

function decodeEntry(value: unknown): EntryInput | undefined {
  if (!record(value)) return;
  if (value.type === "banner") return { type: "banner" };
  if (value.type === "line" && shortText(value.text)) {
    const tone = tones.find((candidate) => candidate === value.tone);
    if (!tone) return;
    const message = value.message;
    const key = record(message)
      ? TERMINAL.welcome.find((candidate) => candidate === message.key)
      : undefined;
    return { type: "line", text: value.text, tone, ...(key ? { message: { key } } : {}) };
  }
  if (value.type !== "command" || !shortText(value.source) || !record(value.prompt)) return;
  const { user, host, directory, status } = value.prompt;
  if (
    !shortText(user) ||
    !shortText(host) ||
    !shortText(directory) ||
    typeof status !== "number" ||
    !Number.isSafeInteger(status)
  )
    return;
  return {
    type: "command",
    source: value.source,
    prompt: { user: TERMINAL.identity.user, host, directory, status },
  };
}

function decode(raw: string | null): Snapshot | undefined {
  if (!raw || raw.length > MAX_LENGTH) return;
  const value: unknown = JSON.parse(raw);
  if (
    !record(value) ||
    value.version !== 1 ||
    !Array.isArray(value.entries) ||
    !Array.isArray(value.history) ||
    !shortText(value.cwd) ||
    !shortText(value.background)
  )
    return;
  return {
    version: 1,
    history: value.history.slice(-TERMINAL.limits.history).filter(shortText),
    entries: value.entries.slice(-TERMINAL.limits.output).flatMap((row: unknown) => {
      const entry = decodeEntry(row);
      return entry ? [entry] : [];
    }),
    cwd: value.cwd,
    background: value.background,
  };
}

function snapshot(session: TerminalSession): string {
  const entries = session.persistedEntries().flatMap((row) => {
    const entry = decodeEntry(row);
    return entry ? [entry] : [];
  });
  const data: Snapshot = {
    version: 1,
    entries,
    history: session.history.filter(shortText),
    cwd: session.workspace.cwd,
    background: session.appearance.background,
  };
  let raw = JSON.stringify(data);
  while (raw.length > MAX_LENGTH && (entries.length || data.history.length)) {
    if (entries.length > 1) entries.splice(0, Math.ceil(entries.length / 4));
    else if (entries.length) entries.shift();
    else data.history.splice(0, Math.ceil(data.history.length / 4));
    raw = JSON.stringify(data);
  }
  return raw;
}

/** Restore and save only the tab's display data; never replay commands or resume authentication. */
export function attachTranscriptStorage(session: TerminalSession, storage: TabStorage): void {
  let last = "";
  try {
    const saved = decode(storage.getItem(KEY));
    if (saved) {
      try {
        session.workspace.cd(saved.cwd);
      } catch {
        // Removed virtual directories fall back to the normal home.
      }
      if (session.appearanceRegistry.backgrounds.has(saved.background)) {
        session.setAppearance({ background: saved.background });
      }
      session.history = saved.history;
      session.clear();
      session.append(...saved.entries);
    }
    last = snapshot(session);
  } catch {
    // A corrupt snapshot or disabled browser storage must not block the terminal.
  }

  let queued = false;
  session.subscribe(() => {
    if (queued) return;
    queued = true;
    queueMicrotask(() => {
      queued = false;
      const raw = snapshot(session);
      if (raw === last) return;
      try {
        storage.setItem(KEY, raw);
        last = raw;
      } catch {
        // The terminal still works in memory when browser storage is unavailable.
      }
    });
  });
}
