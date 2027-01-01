import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useAuthStore } from "@/stores/auth";
import { LiveStream, type LiveEvent } from "./stream";

/** A server whose connections a test holds. */
class Server {
  asked: { query: URLSearchParams; at: number; signal: AbortSignal; body: ReadableStreamDefaultController<Uint8Array> }[] = [];
  /** What it answers in place of a stream. */
  status: number | "down" = 200;

  readonly fetch = vi.fn((url: string, init: RequestInit) => {
    if (this.status === "down") return Promise.reject(new TypeError("failed to fetch"));
    const signal = init.signal!;
    let body!: ReadableStreamDefaultController<Uint8Array>;
    const stream = new ReadableStream<Uint8Array>({ start: (c) => { body = c; } });
    signal.addEventListener("abort", () => { try { body.error(new DOMException("aborted", "AbortError")); } catch { /* it had ended */ } });
    this.asked.push({ query: new URL(url, "http://portal.example.com").searchParams, at: Date.now(), signal, body });
    return Promise.resolve(this.status === 200 ? new Response(stream) : new Response(null, { status: this.status }));
  });

  get last() {
    return this.asked[this.asked.length - 1]!;
  }

  async say(text: string, to = this.last) {
    to.body.enqueue(new TextEncoder().encode(text));
    await settle();
  }

  async close(to = this.last) {
    to.body.close();
    await settle();
  }

  open = () => this.asked.filter((a) => !a.signal.aborted).length;
}

const settle = () => vi.advanceTimersByTimeAsync(0);
const READY = 'data: {"kind":"ready"}\n\n';

let server: Server;
let events: LiveEvent[];
let said: string[];
let stream: LiveStream | undefined;

const start = async (o: { watch?: string[]; app?: boolean; heard?: number } = {}) => {
  stream = new LiveStream({
    watch: o.watch ?? [],
    app: o.app ?? false,
    onEvent: (e) => events.push(e),
    onAlive: () => undefined,
    onOpen: (gap) => said.push(gap ? "open after a gap" : "open"),
    onLost: () => said.push("lost"),
    onNone: () => said.push("none"),
  }, o.heard);
  await settle();
};

beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(Math, "random").mockReturnValue(0.5);
  server = new Server();
  events = [];
  said = [];
  vi.stubGlobal("fetch", server.fetch);
});

afterEach(() => {
  stream?.stop();
  stream = undefined;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
  delete window.plexaraDesktop;
});

describe("the stream of an open page", () => {
  it("reads events wherever they are cut, and takes nothing else for one", async () => {
    await start({ watch: ["knowledge_page:k1", "knowledge_page:k2"] });
    expect(server.last.query.getAll("watch")).toEqual(["knowledge_page:k1", "knowledge_page:k2"]);
    await server.say(READY);
    await server.say(':\n\ndata: {"kind":"discus');
    await server.say('sion","id":"knowledge_page:k1"}\n\ndata: not json\n\ndata: {"id":"1"}\n\ndata: {"kind":"inbox"}\n\n');
    expect(events).toEqual([{ kind: "ready" }, { kind: "discussion", id: "knowledge_page:k1" }, { kind: "inbox" }]);
    expect(said).toEqual(["open"]);
  });

  it("comes back by itself, and says that something may have been missed", async () => {
    await start({ app: true });
    await server.say(READY);
    await server.close();
    expect(server.asked).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(8_000);
    expect(server.asked).toHaveLength(2);
    expect(Number(server.last.query.get("away"))).toBeGreaterThanOrEqual(4);
    await server.say(READY);
    expect(said).toEqual(["open", "open after a gap"]);
  });

  const away = () => Number(server.last.query.get("away"));
  /** The computer sleeps: the time goes on and no timer does. */
  const sleep = (ms: number) => vi.setSystemTime(Date.now() + ms);

  it("asks for what it missed since the server was last heard, not since it noticed", async () => {
    await start({ app: true });
    await server.say(READY);
    await vi.advanceTimersByTimeAsync(15_000);
    await server.say(":\n\n");
    // Silence is noticed after 40 seconds.
    await vi.advanceTimersByTimeAsync(43_000);
    expect(server.asked).toHaveLength(2);
    expect(away()).toBeGreaterThanOrEqual(40);
    expect(away()).toBeLessThan(45);

    await server.say(READY);
    await vi.advanceTimersByTimeAsync(15_000);
    await server.say(":\n\n");
    sleep(180_000);
    await server.close();
    await vi.advanceTimersByTimeAsync(8_000);
    expect(server.asked).toHaveLength(3);
    expect(away()).toBeGreaterThanOrEqual(180);
  });

  it("does not take for news what lay here while the page slept, nor the first word of a connection for what it missed", async () => {
    await start({ app: true });
    await server.say(READY);
    await vi.advanceTimersByTimeAsync(15_000);
    await server.say(":\n\n");
    sleep(180_000);
    await server.say(":\n\n");
    await server.close();
    await vi.advanceTimersByTimeAsync(8_000);
    expect(away()).toBeGreaterThanOrEqual(180);
    // It breaks again before what was missed has come.
    await server.say(READY);
    await server.close();
    await vi.advanceTimersByTimeAsync(8_000);
    expect(server.asked).toHaveLength(3);
    expect(away()).toBeGreaterThanOrEqual(180);
  });

  it("reads again when it shows something else after the page slept, though nobody saw the connection break", async () => {
    await start({ app: true });
    await server.say(READY);
    sleep(180_000);
    stream!.watch(["knowledge_page:k2"]);
    await settle();
    expect(away()).toBeGreaterThanOrEqual(180);
    await server.say(READY);
    expect(said).toEqual(["open", "open after a gap"]);
  });

  it("counts from what the page it takes over from had heard", async () => {
    await start({ app: true, heard: Date.now() - 90_000 });
    expect(away()).toBe(90);
    await server.say(READY);
    expect(said).toEqual(["open after a gap"]);
  });

  it("comes back at another moment than the other pages", async () => {
    const waits: number[] = [];
    for (const drawn of [0, 0.999]) {
      vi.mocked(Math.random).mockReturnValue(drawn);
      await start();
      await server.say(READY);
      const ended = Date.now();
      await server.close();
      await vi.advanceTimersByTimeAsync(9_000);
      waits.push(server.last.at - ended);
      stream?.stop();
    }
    expect(waits[1]! - waits[0]!).toBeGreaterThan(7_000);
  });

  it("says that the connection is lost when there was none for ten seconds, and tries again less and less often", async () => {
    server.status = "down";
    await start();
    await vi.advanceTimersByTimeAsync(9_900);
    expect(said).toEqual([]);
    await vi.advanceTimersByTimeAsync(200);
    expect(said).toEqual(["lost"]);
    server.fetch.mockClear();
    await vi.advanceTimersByTimeAsync(600_000);
    expect(server.fetch.mock.calls.length).toBeLessThanOrEqual(16);
    server.status = 200;
    for (let s = 0; s < 60 && server.asked.length === 0; s++) await vi.advanceTimersByTimeAsync(1_000);
    await server.say(READY);
    expect(said).toEqual(["lost", "open after a gap"]);
  });

  it("takes a connection that brings nothing for a lost one", async () => {
    await start();
    // A proxy that holds the stream back: the answer begins and no event comes.
    await vi.advanceTimersByTimeAsync(11_000);
    expect(said).toEqual(["lost"]);
    expect(server.asked[0]!.signal.aborted).toBe(true);
    await vi.advanceTimersByTimeAsync(2_000);
    await server.say(READY);
    // It is kept while the server says that it is there, and no longer.
    const kept = server.last;
    for (let i = 0; i < 6; i++) {
      await vi.advanceTimersByTimeAsync(15_000);
      await server.say(":\n\n", kept);
    }
    expect(kept.signal.aborted).toBe(false);
    await vi.advanceTimersByTimeAsync(41_000);
    expect(kept.signal.aborted).toBe(true);
  });

  it("opens the next connection before it closes the one it has", async () => {
    await start({ watch: ["knowledge_page:k1"] });
    await server.say(READY);
    const first = server.last;
    stream!.watch(["knowledge_page:k2"]);
    await settle();
    expect(server.last.query.getAll("watch")).toEqual(["knowledge_page:k2"]);
    expect(first.signal.aborted).toBe(false);
    await server.say('data: {"kind":"inbox"}\n\n', first);
    expect(events).toContainEqual({ kind: "inbox" });
    await server.say(READY);
    expect(first.signal.aborted).toBe(true);
    expect(server.open()).toBe(1);
    // Nothing was missed, so nothing is read again.
    expect(said).toEqual(["open", "open"]);
    stream!.watch(["knowledge_page:k2"]);
    await settle();
    expect(server.asked).toHaveLength(2);
  });

  it("asks a server without live updates now and then, and does not call it lost", async () => {
    server.status = 404;
    await start();
    await vi.advanceTimersByTimeAsync(29_000);
    expect(said).toEqual(["none"]);
    expect(server.asked).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(31_000);
    expect(server.asked).toHaveLength(2);
  });

  it("comes back at once when it is told to", async () => {
    server.status = "down";
    await start();
    await vi.advanceTimersByTimeAsync(120_000);
    server.status = 200;
    stream!.now();
    await settle();
    expect(server.asked).toHaveLength(1);
    stream!.now();
    await settle();
    expect(server.asked).toHaveLength(1);
  });

  it("opens nothing after it was stopped", async () => {
    await start();
    await server.say(READY);
    stream!.stop();
    await vi.advanceTimersByTimeAsync(120_000);
    expect(server.asked).toHaveLength(1);
    expect(server.open()).toBe(0);
  });

  it("asks for the sign-in when the session has ended", async () => {
    const expire = vi.spyOn(useAuthStore.getState(), "expireSession").mockImplementation(() => undefined);
    server.status = 401;
    await start();
    expect(expire).toHaveBeenCalledOnce();
  });

  it("has the desktop app renew the session and goes on", async () => {
    const renewed = vi.fn(() => {
      server.status = 200;
      return Promise.resolve(true);
    });
    window.plexaraDesktop = { version: 1, renewSession: renewed, signIn: vi.fn(), setUnread: vi.fn(), notify: vi.fn(), onOpen: vi.fn() };
    server.status = 401;
    await start({ app: true });
    await server.say(READY);
    expect(renewed).toHaveBeenCalledOnce();
    expect(said).toEqual(["open"]);
  });
});
