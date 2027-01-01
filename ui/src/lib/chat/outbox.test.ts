import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { ChatMessage } from "@/api/portal/chatTypes";
import { forgetDrafts } from "@/lib/forgetDrafts";
import { useAuthStore } from "@/stores/auth";
import { newKey, Outbox, type Unsent } from "./outbox";

const signIn = (id: string | null) => useAuthStore.setState({ user: id === null ? null : { user_id: id, email: `${id}@example.com`, roles: [], is_admin: false } });
const refused = (status: number, message = "no") => Object.assign(new Error(message), { status });
const answer = (m: Unsent) => ({ id: `of-${m.key}`, key: m.key, text: m.text }) as ChatMessage;
const settled = () => vi.advanceTimersByTimeAsync(0);

/** A server whose answers the test gives, and what it was sent. */
function server() {
  const sent: Unsent[] = [];
  let next: (m: Unsent) => Promise<ChatMessage> = (m) => Promise.resolve(answer(m));
  return { sent, answers: (to: typeof next) => { next = to; }, send: (m: Unsent) => { sent.push(m); return next(m); } };
}

/** Everything this browser keeps. */
const kept = () => Array.from({ length: localStorage.length }, (_, i) => localStorage.getItem(localStorage.key(i)!)).join("\n");

let box: Outbox;
let close: () => void;
const arrived: ChatMessage[] = [];
function open(at: ReturnType<typeof server>) {
  box = new Outbox();
  close = box.open({ send: at.send, onSent: (m) => void arrived.push(m) });
}
const states = () => box.get().map((m) => `${m.text} ${m.state}`);

beforeEach(() => {
  vi.useFakeTimers();
  localStorage.clear();
  arrived.length = 0;
  signIn("sarah");
});
afterEach(() => {
  close();
  vi.useRealTimers();
});

it("sends a message, and has nothing left once the server has it", async () => {
  const at = server();
  open(at);
  box.add({ chat: "c", text: "hello", files: [] });
  expect(states()).toEqual(["hello sending"]);
  await settled();
  expect(at.sent).toHaveLength(1);
  expect(arrived.map((m) => m.text)).toEqual(["hello"]);
  expect(box.get()).toEqual([]);
  expect(kept()).not.toContain("hello");
});

describe("without an answer", () => {
  it("sends the same message again under the same key, later and later", async () => {
    const at = server();
    at.answers(() => Promise.reject(new TypeError("Failed to fetch")));
    open(at);
    box.add({ chat: "c", text: "hello", files: [] });
    await settled();
    expect(states()).toEqual(["hello waiting"]);
    await vi.advanceTimersByTimeAsync(1_999);
    expect(at.sent).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    expect(at.sent).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(4_999);
    expect(at.sent).toHaveLength(2);
    at.answers((m) => Promise.resolve(answer(m)));
    await vi.advanceTimersByTimeAsync(1);
    expect(at.sent).toHaveLength(3);
    expect(new Set(at.sent.map((m) => m.key)).size).toBe(1);
    expect(box.get()).toEqual([]);
  });

  it("sends at once when the connection is back", async () => {
    const at = server();
    at.answers(() => Promise.reject(new TypeError("Failed to fetch")));
    open(at);
    box.add({ chat: "c", text: "hello", files: [] });
    await settled();
    at.answers((m) => Promise.resolve(answer(m)));
    window.dispatchEvent(new Event("online"));
    await settled();
    expect(at.sent).toHaveLength(2);
    expect(box.get()).toEqual([]);
  });

  it("keeps the order in a chat, and another chat does not wait for it", async () => {
    const at = server();
    let give = (_: ChatMessage) => {};
    at.answers((m) => (m.text === "one" ? new Promise((done) => { give = done; }) : Promise.resolve(answer(m))));
    open(at);
    box.add({ chat: "c", text: "one", files: [] });
    box.add({ chat: "c", text: "two", files: [] });
    box.add({ chat: "d", text: "other", files: [] });
    await settled();
    expect(at.sent.map((m) => m.text)).toEqual(["one", "other"]);
    give(answer(at.sent[0]!));
    await settled();
    expect(at.sent.map((m) => m.text)).toEqual(["one", "other", "two"]);
  });

  it("says that a later one waits too, and that one is on its way again once it is", async () => {
    const at = server();
    at.answers(() => Promise.reject(new TypeError("Failed to fetch")));
    open(at);
    box.add({ chat: "c", text: "one", files: [] });
    await settled();
    box.add({ chat: "d", text: "two", files: [] });
    expect(states()).toEqual(["one waiting", "two waiting"]);
    let fail = (_: Error) => {};
    at.answers((m) => (m.text === "one" ? new Promise((_, no) => { fail = no; }) : Promise.reject(new TypeError("Failed to fetch"))));
    await vi.advanceTimersByTimeAsync(2_000);
    // The server may have the first one by now, so it is not one that waits.
    expect(states()).toEqual(["one sending", "two waiting"]);
    expect(box.get()[0]).toMatchObject({ waited: true });
    fail(new TypeError("Failed to fetch"));
    await settled();
    expect(states()).toEqual(["one waiting", "two waiting"]);
  });

  it("puts one that was deleted back in its place, and sends it", async () => {
    const at = server();
    at.answers(() => Promise.reject(new TypeError("Failed to fetch")));
    open(at);
    for (const text of ["one", "two", "three"]) box.add({ chat: "c", text, files: [] });
    await settled();
    const back = box.drop(box.get()[1]!.key);
    expect(states()).toEqual(["one waiting", "three waiting"]);
    back();
    expect(states()).toEqual(["one waiting", "two waiting", "three waiting"]);
    at.answers((m) => Promise.resolve(answer(m)));
    const again = box.drop(box.get()[2]!.key);
    await vi.advanceTimersByTimeAsync(2_000);
    expect(box.get()).toEqual([]);
    again();
    await settled();
    expect(at.sent.slice(1).map((m) => m.text)).toEqual(["one", "two", "three"]);
  });

  it.each([401, 408, 429, 502, 503, 504])("waits after %i, since the same message may be taken later", async (status) => {
    const at = server();
    at.answers(() => Promise.reject(refused(status)));
    open(at);
    box.add({ chat: "c", text: "hello", files: [] });
    await settled();
    expect(states()).toEqual(["hello waiting"]);
  });
});

describe("a message that is refused", () => {
  const refuse = async () => {
    const at = server();
    at.answers(() => Promise.reject(refused(409, "This project is archived.")));
    open(at);
    box.add({ chat: "c", text: "hello", files: [] });
    await settled();
    return at;
  };

  it("says why, is not sent again by itself, and keeps its key when the person sends it again", async () => {
    const at = await refuse();
    expect(box.get()[0]).toMatchObject({ state: "failed", why: "This project is archived." });
    await vi.advanceTimersByTimeAsync(120_000);
    window.dispatchEvent(new Event("online"));
    await settled();
    expect(at.sent).toHaveLength(1);
    at.answers((m) => Promise.resolve(answer(m)));
    box.again(box.get()[0]!.key);
    await settled();
    expect(at.sent[1]!.key).toBe(at.sent[0]!.key);
    expect(box.get()).toEqual([]);
  });

  it("does not hold up the next one, and is put back after it was deleted", async () => {
    const at = await refuse();
    at.answers((m) => Promise.resolve(answer(m)));
    box.add({ chat: "c", text: "next", files: [] });
    await settled();
    expect(states()).toEqual(["hello failed"]);
    const back = box.drop(box.get()[0]!.key);
    expect(box.get()).toEqual([]);
    back();
    expect(states()).toEqual(["hello failed"]);
  });
});

describe("what waits is kept for the person who wrote it", () => {
  const wait = async () => {
    const at = server();
    at.answers(() => Promise.reject(new TypeError("Failed to fetch")));
    open(at);
    box.add({ chat: "c", text: "a private word", files: [] });
    await settled();
    return at;
  };

  it("and is sent under the same key when the page is opened again", async () => {
    const first = await wait();
    close();
    const second = server();
    open(second);
    await settled();
    expect(second.sent.map((m) => m.key)).toEqual(first.sent.map((m) => m.key));
    expect(box.get()).toEqual([]);
  });

  it("is gone from the page and the browser once they sign out", async () => {
    const at = await wait();
    expect(kept()).toContain("a private word");
    forgetDrafts();
    expect(box.get()).toEqual([]);
    expect(kept()).not.toContain("a private word");
    const before = at.sent.length;
    await vi.advanceTimersByTimeAsync(120_000);
    expect(at.sent).toHaveLength(before);
  });

  it("stays gone when the answer to it comes after they signed out", async () => {
    const at = server();
    let fail = (_: Error) => {};
    at.answers(() => new Promise((_, no) => { fail = no; }));
    open(at);
    box.add({ chat: "c", text: "a private word", files: [] });
    forgetDrafts();
    signIn(null);
    fail(new TypeError("Failed to fetch"));
    await settled();
    expect(box.get()).toEqual([]);
    expect(kept()).not.toContain("a private word");
  });

  it("is neither shown to nor sent for somebody else who signs in", async () => {
    const at = await wait();
    const before = at.sent.length;
    signIn("marcus");
    expect(box.get()).toEqual([]);
    at.answers((m) => Promise.resolve(answer(m)));
    window.dispatchEvent(new Event("online"));
    await settled();
    expect(at.sent).toHaveLength(before);
  });
});

it("is gone here too once it was sent, or its person signed out, in another tab", async () => {
  const at = server();
  at.answers(() => Promise.reject(refused(409)));
  open(at);
  box.add({ chat: "c", text: "hello", files: [] });
  await settled();
  const key = localStorage.key(0)!;
  localStorage.removeItem(key);
  window.dispatchEvent(new StorageEvent("storage", { key }));
  expect(box.get()).toEqual([]);
});

it("makes a key of its own for each message, also where the browser has no randomUUID", () => {
  const form = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
  expect(newKey()).toMatch(form);
  vi.stubGlobal("crypto", { getRandomValues: crypto.getRandomValues.bind(crypto) });
  expect(newKey()).toMatch(form);
  expect(newKey()).not.toBe(newKey());
  vi.unstubAllGlobals();
});
