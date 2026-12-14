import type { AuthSnapshot } from "./types";

type LinkWindow = Pick<EventTarget, "addEventListener" | "removeEventListener"> & {
  location: Pick<Location, "hash" | "pathname" | "search" | "origin" | "replace">;
  history: Pick<History, "replaceState">;
};

// Give each arrival a separate handle so a suspended login cannot claim a later link.
// 每次打开链接都使用独立的凭据对象，避免等待中的登录取走后来的邀请。
export class InvitationLink {
  #token: string | undefined;

  constructor(token: string) {
    this.#token = token;
  }

  get pending(): boolean {
    return this.#token !== undefined;
  }

  clear(): void {
    this.#token = undefined;
  }

  sync(snapshot: AuthSnapshot): void {
    if (snapshot.identity || snapshot.needsReconciliation || snapshot.status === "error")
      this.clear();
  }

  take(): string | undefined {
    const token = this.#token;
    this.clear();
    return token;
  }
}

function readLink({ location, history }: LinkWindow): InvitationLink | undefined {
  const { hash, pathname, search, origin } = location;
  if (!/(?:^#|[&?])invite(?:=|%3d|&|$)/i.test(hash)) return;
  const clean = origin + pathname + search;
  try {
    // Discard even malformed fragments and any old router state before routing starts.
    // 路由启动前一并清除格式错误的邀请片段和旧的路由状态。
    history.replaceState(null, "", clean);
  } catch {
    location.replace(clean);
    throw new Error("Could not remove the invitation fragment.");
  }
  if (pathname !== "/" || search) return;
  const token = /^#invite=([A-Za-z0-9_-]{43})$/.exec(hash)?.[1];
  return token ? new InvitationLink(token) : undefined;
}

export function listenForInvitationLinks(
  browser: LinkWindow,
  receive: (link: InvitationLink | undefined) => void,
): () => void {
  let current: InvitationLink | undefined;
  function capture() {
    current?.clear();
    current = readLink(browser);
    receive(current);
  }
  function clear() {
    current?.clear();
    current = undefined;
    receive(undefined);
  }
  capture();
  browser.addEventListener("popstate", capture, true);
  browser.addEventListener("pagehide", clear);
  return () => {
    browser.removeEventListener("popstate", capture, true);
    browser.removeEventListener("pagehide", clear);
    clear();
  };
}
