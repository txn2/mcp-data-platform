import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { Live } from "@/lib/liveUpdates";
import { share, type Shared } from "./share";
import type { LiveEvent, StreamOptions } from "./stream";

/** The connections that were opened, without a server. */
const opened = vi.hoisted(() => [] as { o: StreamOptions; since?: number; stopped: boolean; stream: { heard: number } }[]);

vi.mock("./stream", () => ({
  LiveStream: class {
    private readonly mine: (typeof opened)[number];
    heard: number;
    constructor(o: StreamOptions, since?: number) {
      this.heard = since ?? Date.now();
      this.mine = { o, since, stopped: false, stream: this };
      opened.push(this.mine);
      o.onOpen(since !== undefined);
    }
    watch(items: string[]) {
      this.mine.o.watch = items;
    }
    now() {}
    stop() {
      this.mine.stopped = true;
    }
  },
}));

const open = () => opened.filter((s) => !s.stopped);

/** Channels and locks of one browser, as its tabs see them. */
class Channel {
  static all: Channel[] = [];
  onmessage: ((e: { data: unknown }) => void) | null = null;
  asleep = false;
  constructor(readonly name: string) {
    Channel.all.push(this);
  }
  postMessage(data: unknown) {
    if (this.asleep) return;
    for (const c of Channel.all) if (c !== this && c.name === this.name && !c.asleep) queueMicrotask(() => c.onmessage?.({ data: structuredClone(data) }));
  }
  close() {
    Channel.all = Channel.all.filter((c) => c !== this);
  }
}

interface Request {
  run: () => Promise<void>;
  done: () => void;
  lost: (why: unknown) => void;
}

class Locks {
  private readonly held = new Map<string, Request>();
  private readonly line = new Map<string, Request[]>();

  request(name: string, o: { steal?: boolean; signal?: AbortSignal }, run: () => Promise<void>): Promise<void> {
    return new Promise((done, lost) => {
      const mine = { run, done, lost };
      const waiting = this.line.get(name) ?? [];
      this.line.set(name, waiting);
      if (o.steal) {
        this.held.get(name)?.lost(new DOMException("stolen", "AbortError"));
        return this.give(name, mine);
      }
      if (!this.held.has(name)) return this.give(name, mine);
      waiting.push(mine);
      o.signal?.addEventListener("abort", () => {
        const at = waiting.indexOf(mine);
        if (at < 0) return;
        waiting.splice(at, 1);
        lost(new DOMException("aborted", "AbortError"));
      });
    });
  }

  private give(name: string, to: Request) {
    this.held.set(name, to);
    queueMicrotask(() => void to.run().then(() => {
      to.done();
      if (this.held.get(name) !== to) return;
      this.held.delete(name);
      const next = this.line.get(name)?.shift();
      if (next) this.give(name, next);
    }));
  }
}

interface Tab {
  tabs: Shared;
  events: [LiveEvent, boolean][];
  gaps: number;
  live: Live[];
}

let made: Tab[] = [];
let visible: DocumentVisibilityState;

function tab(name = "portal-live:cookie:u1"): Tab {
  const t: Tab = { events: [], gaps: 0, live: [], tabs: undefined as unknown as Shared };
  t.tabs = share({ name, app: false, onEvent: (e, leads) => t.events.push([e, leads]), onGap: () => t.gaps++, onLive: (l) => t.live.push(l) });
  made.push(t);
  return t;
}

const after = (ms: number) => vi.advanceTimersByTimeAsync(ms);

beforeEach(() => {
  vi.useFakeTimers();
  visible = "visible";
  vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visible);
  opened.length = 0;
  Channel.all = [];
  vi.stubGlobal("BroadcastChannel", Channel);
  Object.defineProperty(navigator, "locks", { value: new Locks(), configurable: true });
});

afterEach(() => {
  made.forEach((t) => t.tabs.stop());
  made = [];
  Reflect.deleteProperty(navigator, "locks");
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

it("has one connection for all tabs of a person, which asks for what each of them shows", async () => {
  const [a, b, c] = [tab(), tab(), tab()];
  a.tabs.watch(["knowledge_page:k1"]);
  b.tabs.watch(["knowledge_page:k2"]);
  c.tabs.watch(["knowledge_page:k2"]);
  await after(500);
  expect(open()).toHaveLength(1);
  expect(open()[0]!.o.watch).toEqual(["knowledge_page:k1", "knowledge_page:k2"]);

  open()[0]!.o.onEvent({ kind: "inbox" });
  open()[0]!.o.onLost();
  await after(0);
  // One of them acts for all: an alert is shown once.
  expect([a, b, c].map((t) => t.events)).toEqual([[[{ kind: "inbox" }, true]], [[{ kind: "inbox" }, false]], [[{ kind: "inbox" }, false]]]);
  for (const t of [a, b, c]) expect(t.live.slice(-1)).toEqual(["lost"]);

  b.tabs.watch([]);
  c.tabs.stop();
  await after(500);
  expect(open()[0]!.o.watch).toEqual(["knowledge_page:k1"]);
});

it("does not share with somebody else, who signed in to the same browser", async () => {
  tab();
  tab("portal-live:cookie:u2");
  await after(500);
  expect(open()).toHaveLength(2);
  open()[0]!.o.onEvent({ kind: "alert", id: "7" });
  await after(0);
  expect(made.map((t) => t.events.length)).toEqual([1, 0]);
});

it("goes on in another tab when the one with the connection is closed, and reads what was missed", async () => {
  const [a, b] = [tab(), tab()];
  b.tabs.watch(["knowledge_page:k2"]);
  await after(500);
  a.tabs.stop();
  await after(500);
  expect(open()).toHaveLength(1);
  expect(open()[0]!.o.watch).toEqual(["knowledge_page:k2"]);
  expect(open()[0]!.since).toBeTypeOf("number");
  expect(b.gaps).toBe(1);
});

it("takes the connection from a tab that sleeps, and from no other", async () => {
  const [a, b] = [tab(), tab()];
  await after(300_000);
  expect(opened).toHaveLength(1);

  // The browser put the first tab to sleep: it has the lock and says nothing.
  Channel.all[0]!.asleep = true;
  await after(80_000);
  expect(open()).toHaveLength(1);
  expect(opened).toHaveLength(2);
  expect(b.gaps).toBe(1);
  expect(a.gaps).toBe(0);
});

it("asks for what was missed since the server was heard, not since the other tab was", async () => {
  const [a] = [tab(), tab()];
  await after(500);
  const heard = Date.now();
  opened[0]!.stream.heard = heard;
  opened[0]!.o.onAlive();
  // The tab with the connection still speaks, and hears nothing from the server.
  await after(35_000);
  a.tabs.stop();
  await after(0);
  expect(open()[0]!.since).toBe(heard);
});

it("asks for it too when it takes over from a tab that sleeps", async () => {
  tab();
  tab();
  await after(500);
  const heard = Date.now();
  opened[0]!.stream.heard = heard;
  opened[0]!.o.onAlive();
  await after(0);
  Channel.all[0]!.asleep = true;
  await after(80_000);
  expect(opened).toHaveLength(2);
  expect(opened[1]!.since).toBe(heard);
});

it("asks for it when the reader is back, where the browser shares nothing", async () => {
  Reflect.deleteProperty(navigator, "locks");
  tab();
  const heard = Date.now() - 25_000;
  opened[0]!.stream.heard = heard;
  visible = "hidden";
  document.dispatchEvent(new Event("visibilitychange"));
  await after(40_000);
  visible = "visible";
  document.dispatchEvent(new Event("visibilitychange"));
  expect(open()[0]!.since).toBe(heard);
});

it("knows whether any tab has a page in front of the reader", async () => {
  const [a] = [tab(), tab()];
  await after(100);
  const focus = vi.spyOn(document, "hasFocus").mockReturnValue(true);
  await expect(a.tabs.inFront(`${window.location.pathname}#comment-1`)).resolves.toBe(true);
  focus.mockReturnValue(false);
  const elsewhere = a.tabs.inFront(window.location.pathname);
  await after(200);
  await expect(elsewhere).resolves.toBe(false);
  // The other tab has it.
  focus.mockReturnValueOnce(false).mockReturnValue(true);
  await expect(a.tabs.inFront(window.location.pathname)).resolves.toBe(true);
});

it("has a connection of its own where the browser shares nothing, while somebody looks at it", async () => {
  Reflect.deleteProperty(navigator, "locks");
  const a = tab();
  a.tabs.watch(["knowledge_page:k2", "knowledge_page:k1", "knowledge_page:k2"]);
  expect(open()).toHaveLength(1);
  expect(open()[0]!.o.watch).toEqual(["knowledge_page:k1", "knowledge_page:k2"]);
  open()[0]!.o.onEvent({ kind: "inbox" });
  expect(a.events).toEqual([[{ kind: "inbox" }, true]]);

  visible = "hidden";
  document.dispatchEvent(new Event("visibilitychange"));
  await after(20_000);
  expect(open()).toHaveLength(1);
  await after(20_000);
  expect(open()).toHaveLength(0);
  visible = "visible";
  document.dispatchEvent(new Event("visibilitychange"));
  expect(open()).toHaveLength(1);
  expect(a.gaps).toBe(1);
});
