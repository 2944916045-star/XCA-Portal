// Keep session reads and write locks usable on WebKit without Promise.withResolvers.
// 让不支持 Promise.withResolvers 的 WebKit 也能读取会话和获取写锁。
export function deferred<T>(): PromiseWithResolvers<T> {
  if (typeof Promise.withResolvers === "function") return Promise.withResolvers<T>();
  let resolve!: PromiseWithResolvers<T>["resolve"];
  let reject!: PromiseWithResolvers<T>["reject"];
  const promise = new Promise<T>((fulfill, fail) => {
    resolve = fulfill;
    reject = fail;
  });
  return { promise, resolve, reject };
}
