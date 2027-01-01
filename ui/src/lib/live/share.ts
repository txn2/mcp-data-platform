import type { Live } from "@/lib/liveUpdates";
import { compareOrdinal } from "@/lib/sortByName";
import { isInFront } from "./front";
import { LiveStream, type LiveEvent } from "./stream";

// Several tabs of one browser share one stream (#3601). The tab that holds a lock
// has the connection and passes on what comes; when it is closed, another one gets
// the lock. A browser gives a page few connections to one host, and a stream keeps
// one of them.

/** What tabs say to each other. */
type Said =
  | { is: "event"; event: LiveEvent }
  | { is: "alive"; live: Live; heard?: number }
  | { is: "gap" }
  | { is: "who" }
  | { is: "watching"; tab: string; items: string[] }
  | { is: "gone"; tab: string }
  | { is: "in-front"; ask: string; path: string }
  | { is: "yes"; ask: string };

export interface ShareOptions {
  /** Names whose stream it is: tabs of one person share it, and of nobody else. */
  name: string;
  app: boolean;
  /** Something changed. `leads`: this tab has the connection, so it alone acts for all of them. */
  onEvent: (event: LiveEvent, leads: boolean) => void;
  /** Something may have been missed. */
  onGap: () => void;
  onLive: (live: Live) => void;
}

/** How often the tab with the connection says that it is there and asks the others what they show. */
const ASK_MS = 20_000;
/** What several tabs show anew is asked for in one connection. */
const SETTLE_MS = 100;
/** A tab that the browser put to sleep keeps the lock and hears nothing. A tab somebody looks at takes it over. */
const ASLEEP_MS = 50_000;
/** As many as the server takes. */
const MOST_WATCHED = 20;
/** How long the other tabs have to say that they show something. */
const ANSWER_MS = 150;

/** What a page has of the stream. */
export type Shared = Pick<SharedStream, "watch" | "stop" | "inFront">;

/** Joins the tabs of one person. A browser shares nothing between the tabs of an address without https: each has its own stream, while somebody looks at it. */
export const share = (options: ShareOptions): Shared => ("locks" in navigator && "BroadcastChannel" in window ? new SharedStream(options) : new OwnStream(options));

/** How long a tab nobody looks at keeps its stream. */
const HIDDEN_MS = 30_000;

export class OwnStream implements Shared {
  private readonly o: ShareOptions;
  private readonly end = new AbortController();
  private items: string[] = [];
  private stream: LiveStream | undefined;
  /** Until when the last stream heard everything. */
  private left: number | undefined;
  private hiding: ReturnType<typeof setTimeout> | undefined;

  constructor(options: ShareOptions) {
    this.o = options;
    document.addEventListener("visibilitychange", this.looked, { signal: this.end.signal });
    window.addEventListener("online", () => this.stream?.now(), { signal: this.end.signal });
    this.looked();
  }

  watch(items: string[]) {
    this.items = [...new Set(items)].slice(0, MOST_WATCHED).sort(compareOrdinal);
    this.stream?.watch(this.items);
  }

  stop() {
    this.end.abort();
    this.leave();
  }

  inFront = (path: string) => Promise.resolve(isInFront(path));

  private leave() {
    clearTimeout(this.hiding);
    this.stream?.stop();
    if (this.stream) this.left = this.stream.heard;
    this.stream = undefined;
  }

  private readonly looked = () => {
    clearTimeout(this.hiding);
    if (document.visibilityState !== "visible") {
      this.hiding = setTimeout(() => this.leave(), HIDDEN_MS);
      return;
    }
    if (this.stream) return this.stream.now();
    const { app, onEvent, onGap, onLive } = this.o;
    this.stream = new LiveStream({
      watch: this.items,
      app,
      onEvent: (event) => onEvent(event, true),
      onAlive: () => undefined,
      onOpen: (gap) => { onLive("on"); if (gap) onGap(); },
      onLost: () => onLive("lost"),
      onNone: () => onLive("on"),
    }, this.left);
  };
}

export class SharedStream {
  private readonly o: ShareOptions;
  private readonly me = Math.random().toString(36).slice(2);
  /** What the other tabs show, and in which round of asking they said so last. */
  private readonly tabs = new Map<string, { items: string[]; round: number }>();
  private round = 0;
  private live: Live = "on";
  private readonly answers = new Map<string, () => void>();
  private readonly channel: BroadcastChannel;
  private readonly end = new AbortController();
  private mine: string[] = [];
  private stream: LiveStream | undefined;
  /** Lets go of the lock. */
  private release: (() => void) | undefined;
  /** Until when the server was heard, as the tab with the connection says, for a tab that is not it. */
  private heard: number | undefined;
  /** When that tab last said something, or this one began to wait for it to. */
  private word = Date.now();
  /** Stops waiting for the lock. */
  private waiting: AbortController | undefined;
  private settling: ReturnType<typeof setTimeout> | undefined;
  private readonly timers: ReturnType<typeof setInterval>[] = [];

  constructor(options: ShareOptions) {
    this.o = options;
    this.channel = new BroadcastChannel(options.name);
    this.channel.onmessage = (e: MessageEvent<Said>) => this.listen(e.data);
    const signal = this.end.signal;
    document.addEventListener("visibilitychange", this.looked, { signal });
    window.addEventListener("online", () => this.stream?.now(), { signal });
    window.addEventListener("pagehide", () => this.say({ is: "gone", tab: this.me }), { signal });
    // A page that comes back from the browser's own store is there again.
    window.addEventListener("pageshow", (e) => { if (e.persisted) this.tell(); }, { signal });
    this.timers.push(setInterval(() => this.stream && this.ask(), ASK_MS), setInterval(this.looked, ASLEEP_MS / 2));
    this.queue(false);
  }

  /** What this tab shows. */
  watch(items: string[]) {
    this.mine = items;
    this.tell();
    this.rewatch();
  }

  stop() {
    this.say({ is: "gone", tab: this.me });
    this.end.abort();
    this.waiting?.abort();
    this.timers.forEach((t) => clearInterval(t));
    clearTimeout(this.settling);
    this.stream?.stop();
    this.stream = undefined;
    this.release?.();
    this.channel.close();
  }

  /** Whether a tab that somebody looks at shows the page. */
  async inFront(path: string): Promise<boolean> {
    if (isInFront(path)) return true;
    const ask = Math.random().toString(36).slice(2);
    try {
      return await new Promise<boolean>((answer) => {
        this.answers.set(ask, () => answer(true));
        setTimeout(() => answer(false), ANSWER_MS);
        this.say({ is: "in-front", ask, path });
      });
    } finally {
      this.answers.delete(ask);
    }
  }

  private say(said: Said) {
    if (!this.end.signal.aborted) this.channel.postMessage(said);
  }

  private tell() {
    this.say({ is: "watching", tab: this.me, items: this.mine });
  }

  /** Waits for the lock, or takes it from a tab that sleeps. */
  private queue(steal: boolean) {
    this.waiting?.abort();
    const waiting = new AbortController();
    this.waiting = waiting;
    navigator.locks
      .request(this.o.name, steal ? { steal } : { signal: waiting.signal }, () => this.hold())
      .catch(() => {
        // This tab stopped waiting, or it had the lock and another tab took it over.
        if (this.waiting !== waiting || !this.release || this.end.signal.aborted) return;
        this.release = undefined;
        this.stream?.stop();
        this.heard = this.stream?.heard;
        this.stream = undefined;
        this.word = Date.now();
        this.queue(false);
      });
  }

  /** Has the lock until it is let go. */
  private hold(): Promise<void> {
    if (this.end.signal.aborted) return Promise.resolve();
    return new Promise((release) => {
      this.release = release;
      this.lead();
    });
  }

  private lead() {
    this.tabs.clear();
    this.stream?.stop();
    const live = (now: Live) => {
      this.live = now;
      this.o.onLive(now);
      this.alive();
    };
    this.stream = new LiveStream({
      watch: this.all(),
      app: this.o.app,
      onEvent: (event) => {
        this.say({ is: "event", event });
        this.o.onEvent(event, true);
      },
      onAlive: () => this.alive(),
      onOpen: (gap) => {
        live("on");
        if (!gap) return;
        this.say({ is: "gap" });
        this.o.onGap();
      },
      onLost: () => live("lost"),
      onNone: () => live("on"),
    }, this.heard);
    this.ask();
  }

  private alive() {
    this.say({ is: "alive", live: this.live, heard: this.stream?.heard });
  }

  private ask() {
    // One that did not answer the last time was closed without a word.
    for (const [tab, { round }] of this.tabs) if (round < this.round) this.tabs.delete(tab);
    this.round++;
    this.alive();
    this.say({ is: "who" });
    this.rewatch();
  }

  private all(): string[] {
    // What this tab shows comes first, since there is an end to the list.
    return [...new Set([...this.mine, ...[...this.tabs.values()].flatMap((t) => t.items)])].slice(0, MOST_WATCHED).sort(compareOrdinal);
  }

  private rewatch() {
    if (!this.stream) return;
    clearTimeout(this.settling);
    this.settling = setTimeout(() => this.stream?.watch(this.all()), SETTLE_MS);
  }

  private readonly looked = () => {
    if (document.visibilityState !== "visible") return;
    this.stream?.now();
    if (this.stream || Date.now() - this.word < ASLEEP_MS) return;
    this.heard ??= this.word;
    this.word = Date.now();
    this.queue(true);
  };

  private listen(said: Said) {
    switch (said.is) {
      case "who":
        return this.tell();
      case "watching":
        return this.shows(said.tab, said.items);
      case "gone":
        if (this.tabs.delete(said.tab)) this.rewatch();
        return;
      case "in-front":
        if (isInFront(said.path)) this.say({ is: "yes", ask: said.ask });
        return;
      case "yes":
        return this.answers.get(said.ask)?.();
      default:
        this.follow(said);
    }
  }

  /** What another tab shows. A new one learns at once from when on it would have missed something. */
  private shows(tab: string, items: string[]) {
    if (this.stream && !this.tabs.has(tab)) this.alive();
    this.tabs.set(tab, { items, round: this.round });
    this.rewatch();
  }

  /** What the tab with the connection says. */
  private follow(said: Extract<Said, { is: "event" | "alive" | "gap" }>) {
    if (this.stream) return;
    this.word = Date.now();
    if (said.is === "alive") {
      this.heard = said.heard ?? this.heard;
      this.o.onLive(said.live);
    } else if (said.is === "gap") this.o.onGap();
    else this.o.onEvent(said.event, false);
  }
}
