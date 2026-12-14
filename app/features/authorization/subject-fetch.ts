import type { Fetcher } from "../auth/session/http";

// A cookie change between the session check and dispatch must not change the actor.
// 会话复核和实际请求之间切换 Cookie，不得把操作转移给另一账户。
export function forSubject(fetcher: Fetcher, subject: string): Fetcher {
  return (path, init) => {
    const headers = new Headers(init?.headers);
    headers.set("X-XCA-Expected-User", subject);
    return fetcher(path, {
      ...init,
      headers,
      credentials: "same-origin",
      cache: "no-store",
      redirect: "error",
    });
  };
}
