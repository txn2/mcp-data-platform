import type { ChatFile, ChatMessage } from "@/api/portal/chatTypes";
import { dropDraft, keepDraft, onDraftElsewhere, readDraft } from "@/lib/drafts";
import { onForget } from "@/lib/forgetDrafts";
import { useAuthStore } from "@/stores/auth";

// The messages that are on their way (#3602). Each has a key of its own, under
// which the server takes it once, so a message whose answer got lost is sent
// again and is there one time. Without a connection they wait, also when
// another page is opened. They are kept as drafts are: for the person who wrote
// them, and gone once that person signs out.

export interface Unsent {
  key: string;
  chat: string;
  /** The message whose thread it is in. */
  reply_to?: string;
  text: string;
  files: ChatFile[];
  /** When it was written. */
  at: string;
  /** waiting: nobody answered, and it is tried again. failed: the server did not take it. */
  state: "sending" | "waiting" | "failed";
  /** It waited before, and is on its way again. */
  waited?: boolean;
  why?: string;
}

interface Setup {
  send: (message: Unsent) => Promise<ChatMessage>;
  /** The server has it. */
  onSent: (message: ChatMessage) => void;
}

const KEPT = "chat-outbox";
/** How long after each failure it is tried again. */
const AGAIN_MS = [2_000, 5_000, 15_000, 30_000];
/** Nobody answered, or nobody who knows: the same request may be taken later. */
export const comesLater = (error: unknown): boolean => {
  const status = (error as { status?: unknown } | null)?.status;
  return typeof status !== "number" || [401, 408, 429, 502, 503, 504].includes(status);
};

/** A name for a message that no other one has. A page without https has no randomUUID. */
export function newKey(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6]! & 0x0f) | 0x40;
  bytes[8] = (bytes[8]! & 0x3f) | 0x80;
  const hex = [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join("-");
}

export class Outbox {
  private list: Unsent[] = [];
  private readonly heard = new Set<() => void>();
  /** The chats with a message under way. The next one of a chat waits for it, so that they arrive in order. */
  private readonly going = new Set<string>();
  private timer: ReturnType<typeof setTimeout> | undefined;
  private failures = 0;
  private setup: Setup | undefined;

  readonly subscribe = (hear: () => void) => {
    this.heard.add(hear);
    return () => void this.heard.delete(hear);
  };

  readonly get = (): Unsent[] => this.list;

  /** Begins to send, also what was kept when the page was closed. Returns what stops it. */
  open(setup: Setup): () => void {
    this.setup = setup;
    this.read();
    this.now();
    const online = () => this.now();
    window.addEventListener("online", online);
    const elsewhere = onDraftElsewhere(KEPT, () => this.read());
    const signedOut = onForget(() => { this.list = []; this.tell(); });
    const person = useAuthStore.subscribe((is, was) => {
      if (is.user?.user_id !== was.user?.user_id) this.read();
      if (was.sessionExpired && !is.sessionExpired) this.now();
    });
    return () => {
      window.removeEventListener("online", online);
      elsewhere();
      signedOut();
      person();
      if (this.setup !== setup) return;
      this.setup = undefined;
      clearTimeout(this.timer);
    };
  }

  add(message: Omit<Unsent, "key" | "at" | "state">): void {
    this.show([...this.list, { ...message, key: newKey(), at: new Date().toISOString(), state: this.next() }]);
    this.pump();
  }

  /** Sends one that failed again, under the same key. */
  again(key: string): void {
    this.change(key, { state: this.next(), why: undefined });
    this.pump();
  }

  /** Takes one out that is not on its way. Returns what puts it back in its place. */
  drop(key: string): () => void {
    const at = this.list.findIndex((m) => m.key === key);
    const was = this.list[at];
    this.show(this.list.filter((m) => m.key !== key));
    return () => {
      if (!was) return;
      this.show([...this.list.slice(0, at), was, ...this.list.slice(at)]);
      this.pump();
    };
  }

  /** What one is that is to be sent: nothing is, until it is time to try again. */
  private next(): Unsent["state"] {
    return this.timer === undefined ? "sending" : "waiting";
  }

  /** What is kept for whoever is signed in now. What is under way here stays that. */
  private read() {
    const kept = readDraft<Unsent[]>(KEPT)?.value ?? [];
    const sending = new Set(this.list.filter((m) => m.state === "sending").map((m) => m.key));
    this.list = kept.map((m) => (sending.has(m.key) ? { ...m, state: "sending" } : m));
    this.tell();
    if (this.list.some((m) => m.state === "waiting")) this.later();
  }

  private show(list: Unsent[]) {
    this.list = list;
    if (list.length === 0) dropDraft(KEPT);
    else keepDraft(KEPT, list.map((m) => (m.state === "sending" ? { ...m, state: "waiting" } : m)));
    this.tell();
  }

  private tell() {
    this.heard.forEach((hear) => hear());
  }

  private change(key: string, next: Partial<Unsent>) {
    this.show(this.list.map((m) => (m.key === key ? { ...m, ...next } : m)));
  }

  private now() {
    clearTimeout(this.timer);
    this.timer = undefined;
    this.pump();
  }

  private later() {
    if (this.timer !== undefined || !this.setup) return;
    this.timer = setTimeout(() => this.now(), AGAIN_MS[Math.min(this.failures, AGAIN_MS.length - 1)]);
  }

  /** Sends the first message of every chat that has none under way. */
  private pump() {
    if (!this.setup || this.timer !== undefined) return;
    for (const m of this.list) {
      if (m.state !== "failed" && !this.going.has(m.chat)) void this.deliver(m, this.setup);
    }
  }

  private async deliver(m: Unsent, { send, onSent }: Setup) {
    this.going.add(m.chat);
    if (m.state === "waiting") this.change(m.key, { state: "sending", waited: true });
    try {
      const sent = await send(m);
      this.failures = 0;
      // Who signed out meanwhile has no page to show it on.
      if (!this.list.some((x) => x.key === m.key)) return;
      onSent(sent);
      this.show(this.list.filter((x) => x.key !== m.key));
    } catch (error) {
      this.going.delete(m.chat);
      if (comesLater(error)) this.wait();
      else this.change(m.key, { state: "failed", why: error instanceof Error ? error.message : undefined });
    } finally {
      this.going.delete(m.chat);
      this.pump();
    }
  }

  /** Whatever is not on its way waits. */
  private wait() {
    const waits = (m: Unsent) => m.state === "sending" && !this.going.has(m.chat);
    if (this.list.some(waits)) this.show(this.list.map((m) => (waits(m) ? { ...m, state: "waiting" } : m)));
    this.later();
    this.failures++;
  }
}

/** The one of this page. */
export const outbox = new Outbox();
