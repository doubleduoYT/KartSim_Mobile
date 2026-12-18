(() => {
  "use strict";
  if (window !== window.top) return;

  const native = window.KartSimNative;
  const fallback = window.fetch.bind(window);
  const pending = new Map();
  let number = 0;
  const maxBody = 1024 * 1024;

  function encode(bytes) {
    let binary = "";
    for (let i = 0; i < bytes.length; i += 8192) {
      binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
    }
    return btoa(binary);
  }

  async function readBody(request) {
    if (!request.body) return new Uint8Array(0);
    const reader = request.body.getReader();
    const chunks = [];
    let length = 0;
    try {
      for (;;) {
        const { value, done } = await reader.read();
        if (done) break;
        length += value.length;
        if (length > maxBody) {
          await reader.cancel();
          throw new TypeError("Offline request body is too large");
        }
        chunks.push(value);
      }
    } finally {
      reader.releaseLock();
    }
    const bytes = new Uint8Array(length);
    let offset = 0;
    for (const chunk of chunks) {
      bytes.set(chunk, offset);
      offset += chunk.length;
    }
    return bytes;
  }

  native.onmessage = ({ data }) => {
    const message = JSON.parse(data);
    const request = pending.get(message.id);
    if (!request) return;
    request.finish(message);
  };

  window.fetch = async (input, init) => {
    const request = new Request(input, init);
    const url = new URL(request.url);
    if (url.origin !== location.origin) throw new TypeError("External requests are disabled");
    if (!/^\/(api|multiplayer)\//.test(url.pathname)) return fallback(request);
    if (request.signal.aborted) throw request.signal.reason;
    if (pending.size >= 4) throw new TypeError("Offline backend is busy");

    const bytes = await readBody(request);
    if (request.signal.aborted) throw request.signal.reason;
    if (bytes.length > maxBody || pending.size >= 4) throw new TypeError("Offline request limit exceeded");
    const authorization = request.headers.get("Authorization") || "";
    const id = ++number;
    return new Promise((resolve, reject) => {
      const clean = () => {
        pending.delete(id);
        clearTimeout(timer);
        request.signal.removeEventListener("abort", abort);
      };
      const abort = () => { clean(); reject(request.signal.reason); };
      const timer = setTimeout(() => { clean(); reject(new TypeError("Offline request timed out")); }, 15000);
      pending.set(id, { finish(message) {
        clean();
        if (message.error) {
          reject(new TypeError(message.error));
          return;
        }
        try {
          const body = Uint8Array.from(atob(message.body), c => c.charCodeAt(0));
          const status = message.status;
          resolve(new Response([204, 205, 304].includes(status) ? null : body, {
            status,
            headers: message.contentType ? { "Content-Type": message.contentType } : {},
          }));
        } catch (error) { reject(error); }
      }});
      request.signal.addEventListener("abort", abort, { once: true });
      try {
        native.postMessage(JSON.stringify({
          id, method: request.method, path: url.pathname + url.search,
          token: /^Bearer /i.test(authorization) ? authorization.slice(7) : "",
          body: encode(bytes),
        }));
      } catch (error) { clean(); reject(error); }
    });
  };

  class OfflineSocket extends EventTarget {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSING = 2;
    static CLOSED = 3;
    readyState = 0;
    constructor(url) {
      super();
      this.url = String(url);
      queueMicrotask(() => {
        if (this.readyState === 3) return;
        const error = new Event("error");
        this.dispatchEvent(error);
        this.onerror?.(error);
        this.close();
      });
    }
    send() { throw new DOMException("WebSocket unavailable offline", "InvalidStateError"); }
    close() {
      if (this.readyState === 3) return;
      this.readyState = 3;
      const event = new CloseEvent("close", { code: 1006, wasClean: false });
      this.dispatchEvent(event);
      this.onclose?.(event);
    }
  }
  window.WebSocket = OfflineSocket;
  if ("serviceWorker" in navigator) {
    navigator.serviceWorker.register = () => Promise.reject(new Error("Service workers are disabled offline"));
  }
})();
