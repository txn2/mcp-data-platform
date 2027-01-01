import { authedFetch } from "@/api/authed";
import { withSession } from "@/lib/desktopApp";
import { useAuthStore } from "@/stores/auth";

// The event stream of an open page (#3601): what the server says, and the
// connection that comes back by itself. It is read with fetch and not with
// EventSource, which cannot send the key somebody signed in with.

/** What the server says of a change: what kind it is and of which thing. */
export interface LiveEvent {
  kind: string;
  id?: string;
}

export interface StreamOptions {
  /** What the page shows, as `type:id`. */
  watch: string[];
  /** The page runs in the desktop app. */
  app: boolean;
  onEvent: (event: LiveEvent) => void;
  /** The server is there: something came, if only a sign of life. */
  onAlive: () => void;
  /** A connection is open. `gap`: something may have been missed before it. */
  onOpen: (gap: boolean) => void;
  /** There has been no connection for longer than it takes to make one. */
  onLost: () => void;
  /** The server has no live updates for this page, which then reads at an interval as before. */
  onNone: () => void;
}

const PATH = "/api/v1/portal/live";

/** How long the first word of a connection may take, and how long the server may be silent: it says something every 15 seconds. */
const READY_MS = 10_000;
const SILENT_MS = 40_000;
/** Longer than the server is silent by itself: the page slept, or the connection is dead and nobody knows yet. */
const LATE_MS = 20_000;
/** How long there may be no connection before the reader is told. */
const LOST_MS = 10_000;
/** A server that stops ends all of its connections in one moment. Each comes back at another. */
const AGAIN_MS = [500, 8_000] as const;
const FAILED_MS = 1_000;
const FAILED_MOST_MS = 60_000;
/** A server without live updates is asked again: during an upgrade the last release answers too. */
const NONE_MS = 60_000;

const between = (least: number, most: number) => least + Math.random() * (most - least);

/** The events of a stream, as they come. A line that is no event is a sign of life. */
export async function* eventsOf(body: ReadableStream<Uint8Array>, onAlive: () => void): AsyncGenerator<LiveEvent> {
  const reader = body.getReader();
  const text = new TextDecoder();
  let rest = "";
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return;
    onAlive();
    const lines = (rest + text.decode(value, { stream: true })).split("\n");
    rest = lines.pop() ?? "";
    for (const line of lines) {
      const event = line.startsWith("data:") ? eventOf(line.slice(5)) : undefined;
      if (event) yield event;
    }
  }
}

function eventOf(data: string): LiveEvent | undefined {
  try {
    const said = JSON.parse(data) as Partial<LiveEvent> | null;
    return typeof said?.kind === "string" ? { kind: said.kind, ...(typeof said.id === "string" && { id: said.id }) } : undefined;
  } catch {
    return undefined;
  }
}

/** What a connection came to: the server ended it, could not be reached or failed, or has none to give. */
type End = "over" | "failed" | "none";

/**
 * Keeps a stream open until stop is called. Another list to watch opens a new
 * connection before the old one is closed, so that nothing is missed between them.
 */
export class LiveStream {
  private readonly o: StreamOptions;
  private open: AbortController | undefined;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private lost: ReturnType<typeof setTimeout> | undefined;
  private failures = 0;
  private stopped = false;
  /** Something may have been missed. */
  private gap: boolean;
  /** When something came last. */
  private came: number;
  /** Until when everything the server told was heard. What it told after that is asked for again. */
  heard: number;

  /** `heard`: the same of the page that this one takes over from. */
  constructor(options: StreamOptions, heard?: number) {
    this.o = options;
    this.gap = heard !== undefined;
    this.came = this.heard = heard ?? Date.now();
    this.missing();
    void this.connect();
  }

  watch(items: string[]) {
    if (this.stopped || items.join() === this.o.watch.join()) return;
    this.o.watch = items;
    // One that waits to come back takes the new list along.
    if (this.open) void this.connect();
  }

  /** Comes back now: the network is there again, or the reader is. */
  now() {
    if (this.stopped || this.timer === undefined) return;
    clearTimeout(this.timer);
    void this.connect();
  }

  stop() {
    this.stopped = true;
    clearTimeout(this.timer);
    clearTimeout(this.lost);
    this.open?.abort();
  }

  private missing() {
    this.lost ??= setTimeout(this.o.onLost, LOST_MS);
  }

  private async connect() {
    this.timer = undefined;
    const before = this.open;
    this.gap ||= Date.now() - this.came > LATE_MS;
    const mine = new AbortController();
    this.open = mine;
    const end = await this.follow(mine, before).catch((): End => "failed");
    mine.abort();
    before?.abort();
    // Another one took its place, or nobody wants one any more.
    if (this.stopped || this.open !== mine) return;
    this.open = undefined;
    if (end === "none") {
      clearTimeout(this.lost);
      this.lost = undefined;
      this.o.onNone();
      this.timer = setTimeout(() => void this.connect(), between(NONE_MS / 2, NONE_MS));
      return;
    }
    this.gap = true;
    this.missing();
    this.failures = end === "over" ? 0 : this.failures + 1;
    const most = Math.min(FAILED_MS * 2 ** this.failures, FAILED_MOST_MS);
    this.timer = setTimeout(() => void this.connect(), end === "over" ? between(...AGAIN_MS) : between(most / 2, most));
  }

  private async follow(mine: AbortController, before: AbortController | undefined): Promise<End> {
    let silent = setTimeout(() => mine.abort(), READY_MS);
    let first = true;
    const alive = () => {
      clearTimeout(silent);
      silent = setTimeout(() => mine.abort(), SILENT_MS);
      // The first word comes before what was missed. One that comes late may have lain here while the page slept, and says nothing of the time since.
      if (!first && Date.now() - this.came <= LATE_MS) this.heard = Date.now();
      first = false;
      this.came = Date.now();
      this.o.onAlive();
    };
    try {
      const res = await withSession(() => authedFetch(`${PATH}?${this.query()}`, { signal: mine.signal, cache: "no-store" }));
      if (res.status === 204 || res.status === 404) return "none";
      if (res.status === 401) useAuthStore.getState().expireSession();
      if (!res.ok || !res.body) return "failed";
      for await (const event of eventsOf(res.body, alive)) {
        if (event.kind === "ready") this.opened(before);
        this.o.onEvent(event);
      }
      return "over";
    } finally {
      clearTimeout(silent);
    }
  }

  private query(): string {
    const q = new URLSearchParams(this.o.watch.map((item) => ["watch", item]));
    if (this.o.app) q.set("app", "1");
    const away = Math.ceil((Date.now() - this.heard) / 1000);
    if (this.o.app && away > 0) q.set("away", String(away));
    return q.toString();
  }

  private opened(before: AbortController | undefined) {
    before?.abort();
    clearTimeout(this.lost);
    this.lost = undefined;
    this.failures = 0;
    const gap = this.gap;
    this.gap = false;
    this.o.onOpen(gap);
  }
}
