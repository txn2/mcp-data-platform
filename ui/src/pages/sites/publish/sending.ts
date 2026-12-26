import { create } from "zustand";

import { ApiError } from "@/api/portal/client";
import { compareFiles, publishUploads, sendFile } from "@/api/sites/publish";
import { wordsOf } from "../words";
import type { LocalFile, LocalFiles } from "./localFiles";

// Files on their way to the server. They go on when the window over the page is
// closed, so they are kept outside of it; closing the browser tab ends them.

export interface Sending {
  from: LocalFiles;
  note: string;
  sent: number;
  total: number;
  /** `refused`: the server does not take them. `lost`: the connection dropped, and the rest can follow. */
  state: "sending" | "lost" | "refused" | "stopped";
  why?: string;
}

interface Store {
  /** By the name of the site. */
  sendings: Record<string, Sending | undefined>;
  /** The publish that follows, by the name of the site. */
  jobs: Record<string, string | undefined>;
  set: (site: string, sending: Sending | undefined) => void;
  /** The files have arrived, and the server goes on. */
  follow: (site: string, job: string | undefined) => void;
}

export const useSendings = create<Store>((set) => ({
  sendings: {},
  jobs: {},
  set: (site, sending) => set((s) => ({ sendings: { ...s.sendings, [site]: sending } })),
  follow: (site, job) => set((s) => ({ jobs: { ...s.jobs, [site]: job }, sendings: { ...s.sendings, [site]: undefined } })),
}));

const AT_ONCE = 4;
const stops = new Map<string, AbortController>();
const now = (site: string) => useSendings.getState().sendings[site];
const change = (site: string, next: Partial<Sending>) => {
  const was = now(site);
  if (was) useSendings.getState().set(site, { ...was, ...next });
};

/** A dropped connection has no status, and a server that is starting again answers in the 500s. */
const dropped = (e: unknown) => !(e instanceof ApiError) || e.status >= 500;

const askBefore = (e: BeforeUnloadEvent) => e.preventDefault();

async function sendAll(site: string, files: LocalFile[], signal: AbortSignal) {
  const left = [...files];
  const one = async () => {
    for (let f = left.pop(); f; f = left.pop()) {
      await sendFile(site, f.sha256, f.file, signal);
      change(site, { sent: now(site)!.sent + 1 });
    }
  };
  await Promise.all(Array.from({ length: AT_ONCE }, one));
}

/** Sends what the server does not have yet, and starts the publish. Also after a dropped connection. */
export async function send(site: string, from: LocalFiles, note: string) {
  const stop = new AbortController();
  stops.set(site, stop);
  useSendings.getState().set(site, { from, note, sent: 0, total: from.files.length, state: "sending" });
  window.addEventListener("beforeunload", askBefore);
  const files = from.files.map(({ path, sha256, size }) => ({ path, sha256, size }));
  try {
    const wanted = new Set((await compareFiles(site, files)).send);
    // Two files with the same content are sent once.
    const toSend = [...new Map(from.files.filter((f) => wanted.has(f.sha256)).map((f) => [f.sha256, f])).values()];
    change(site, { sent: from.files.length - toSend.length });
    await sendAll(site, toSend, stop.signal);
    if (stop.signal.aborted) return;
    const job = await publishUploads(site, files, note, from.name);
    useSendings.getState().follow(site, job.id);
  } catch (e) {
    const cut = stop.signal.aborted;
    stop.abort();
    if (!cut) change(site, dropped(e) ? { state: "lost" } : { state: "refused", why: wordsOf(e) });
  } finally {
    if (stops.get(site) === stop) window.removeEventListener("beforeunload", askBefore);
  }
}

export function stopSending(site: string) {
  stops.get(site)?.abort();
  change(site, { state: "stopped" });
}
