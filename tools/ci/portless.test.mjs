import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import assert from "node:assert/strict";
import { test } from "node:test";

const origin = "https://appassets.androidplatform.net";
const script = readFileSync(new URL("../../android/game/src/main/assets/portless.js", import.meta.url), "utf8");

function browser() {
    const messages = [];
    const native = {postMessage(message) { messages.push(JSON.parse(message)); }};
    class RelativeRequest extends Request {
        constructor(input, init) {
            super(typeof input === "string" ? new URL(input, origin) : input, init);
        }
    }
    class TestCloseEvent extends Event {
        constructor(type, init) { super(type); this.code = init.code; }
    }
    const window = {KartSimNative: native, fetch: () => Promise.resolve(new Response("file"))};
    window.top = window;
    const navigator = {serviceWorker: {}};
    runInNewContext(script, {
        window, navigator, Request: RelativeRequest, Response, Uint8Array, btoa, atob, URL,
        EventTarget, Event, CloseEvent: TestCloseEvent, DOMException, queueMicrotask,
        location: {origin}, setTimeout, clearTimeout,
    });
    return {window, native, messages, navigator};
}

test("routes binary content and authentication to the native bridge", async () => {
    const {window, native, messages} = browser();
    const result = window.fetch("/api/account/profile?q=a", {
        method: "PUT", body: new Uint8Array([0, 255, 65]), headers: {authorization: "Bearer token"},
    });
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(messages.length, 1);
    assert.equal(messages[0].path, "/api/account/profile?q=a");
    assert.equal(messages[0].token, "token");
    assert.equal(messages[0].body, "AP9B");
    native.onmessage({data: JSON.stringify({
        id: messages[0].id, status: 206, contentType: "application/octet-stream", body: "AP9B",
    })});
    const response = await result;
    assert.equal(response.status, 206);
    assert.deepEqual(new Uint8Array(await response.arrayBuffer()), new Uint8Array([0, 255, 65]));
    assert.equal(await (await window.fetch("/index.html")).text(), "file");
});

test("blocks external requests, oversized bodies, workers and real sockets", async () => {
    const {window, messages, navigator} = browser();
    await assert.rejects(window.fetch("https://example.invalid/api/account"), /External/);
    await assert.rejects(window.fetch("/api/test", {method: "POST", body: new Uint8Array(1048577)}), /too large/);
    assert.equal(messages.length, 0);
    await assert.rejects(navigator.serviceWorker.register("/sw.js"), /disabled/);
    const closed = new Promise(resolve => {
        new window.WebSocket("wss://example.invalid/room").addEventListener("close", resolve);
    });
    assert.equal((await closed).code, 1006);
});

test("abort rejects a pending request and ignores its late reply", async () => {
    const {window, native, messages} = browser();
    const abort = new AbortController();
    const result = window.fetch("/api/account", {signal: abort.signal});
    await new Promise(resolve => setImmediate(resolve));
    abort.abort(new Error("stop"));
    await assert.rejects(result, /stop/);
    native.onmessage({data: JSON.stringify({id: messages[0].id, status: 200, body: ""})});
});
