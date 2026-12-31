import { useEffect, useState, useSyncExternalStore } from "react";

import { addTo, isMoving, isShort, settle, sizeOf, willGo, type Picked, type Taken, type UploadFile, type UploadRules } from "./upload";

// Sending the files of a list, a few at a time (#3284). One that fails does not
// stop the others, and stopping cuts off what is under way.

export interface SendOptions {
  /** The name it gets, and whether that is a new version of the one there. */
  as: string;
  take?: Taken;
  /** How much has been sent, 0 to 1. */
  onProgress: (share: number) => void;
  /** Ends when the person stops it. */
  signal: AbortSignal;
}

/** May answer with what came of it, to be said in the list. */
export type SendFile = (file: UploadFile, options: SendOptions) => Promise<string | void>;

export interface UploadSetup {
  rules: UploadRules;
  send: SendFile;
  /** Files under way at the same time. */
  atOnce?: number;
  /** Every file has arrived, was stopped or has failed. */
  onEnd?: (files: UploadFile[]) => void;
}

export interface UploadShown {
  files: UploadFile[];
  /** How many did not fit in one go. */
  over: number;
  running: boolean;
  /** A run has ended, and nothing was added since. */
  ended: boolean;
  offline: boolean;
}

const EMPTY: UploadShown = { files: [], over: 0, running: false, ended: false, offline: false };
const AT_ONCE = 3;

const sayWhy = (err: unknown): string => {
  // What the browser says of a lost connection names no cause a person knows.
  if (err instanceof TypeError || !(err instanceof Error) || !err.message) return "The connection was lost";
  return err.message.replace(/\.$/, "");
};

export class UploadRun {
  private shown = EMPTY;
  private readonly heard = new Set<() => void>();
  private readonly stops = new Map<string, AbortController>();
  private last = 0;

  constructor(private setup: UploadSetup) {}

  readonly subscribe = (hear: () => void) => {
    this.heard.add(hear);
    return () => void this.heard.delete(hear);
  };

  readonly get = (): UploadShown => this.shown;

  private show(next: Partial<UploadShown>) {
    this.shown = { ...this.shown, ...next };
    this.heard.forEach((hear) => hear());
  }

  private change(id: string, next: Partial<UploadFile>) {
    this.show({ files: this.shown.files.map((f) => (f.id === id ? { ...f, ...next } : f)) });
  }

  /** The names that are there change while files arrive. */
  setUp(setup: UploadSetup) {
    const same = this.setup.rules === setup.rules;
    this.setup = setup;
    if (same) return;
    const was = this.shown.files;
    const files = settle(was, setup.rules);
    // A page may write its rules anew each time it is drawn: only a change is shown.
    if (files.some((f, i) => f.clash !== was[i]!.clash || f.twice !== was[i]!.twice || f.as !== was[i]!.as || f.take !== was[i]!.take)) this.show({ files });
  }

  /** Puts files on the list. Returns the ones that are to be sent: not those that are refused, on it already or too many. */
  add(picked: Picked[]): UploadFile[] {
    const { rules } = this.setup;
    const known = new Set(this.shown.files.map((f) => f.id));
    const one = rules.maxCount === 1;
    const { files, over } = addTo(one ? [] : this.shown.files, one ? picked.slice(0, 1) : picked, rules, () => `u${++this.last}`);
    this.show({ files, over: one ? Math.max(0, picked.length - 1) : over, ended: false });
    // Files added to a run join it, unless their name needs an answer.
    if (this.shown.running) this.queue((f) => willGo(f) && !f.clash);
    return files.filter((f) => !known.has(f.id) && f.state !== "refused");
  }

  remove(id: string) {
    const files = settle(this.shown.files.filter((f) => f.id !== id), this.setup.rules);
    this.show({ files, over: 0, ended: this.shown.ended && files.length > 0 });
  }

  /** Takes all off. Returns what puts them back. */
  clear(): () => void {
    const was = this.shown;
    this.show({ files: [], over: 0, ended: false });
    return () => this.show({ files: settle(was.files, this.setup.rules), over: was.over });
  }

  choose(ids: string[], take: Taken) {
    const files = this.shown.files.map((f) => (ids.includes(f.id) ? { ...f, take, chosen: true } : f));
    this.show({ files: settle(files, this.setup.rules) });
  }

  start() {
    this.queue(willGo);
  }

  retry(id?: string) {
    this.queue((f) => isShort(f) && (id === undefined || f.id === id));
  }

  stop(id: string) {
    this.halt((f) => f.id === id);
  }

  stopAll() {
    this.halt(() => true);
  }

  private queue(which: (f: UploadFile) => boolean) {
    const files = this.shown.files.map((f): UploadFile => (which(f) ? { ...f, state: "waiting", share: 0, why: undefined } : f));
    this.show({ files, running: true, ended: false });
    this.pump();
  }

  private halt(which: (f: UploadFile) => boolean) {
    const out = this.shown.files.filter((f) => isMoving(f) && which(f)).map((f) => f.id);
    this.show({ files: this.shown.files.map((f): UploadFile => (out.includes(f.id) ? { ...f, state: "stopped", share: 0 } : f)) });
    out.forEach((id) => this.stops.get(id)?.abort());
    this.pump();
  }

  /** Starts as many as may go, and says when all is over. */
  private pump() {
    if (!this.shown.running || this.shown.offline) return;
    const { files } = this.shown;
    const free = (this.setup.atOnce ?? AT_ONCE) - files.filter((f) => f.state === "sending").length;
    files.filter((f) => f.state === "waiting").slice(0, Math.max(0, free)).forEach((f) => void this.sendOne(f));
    if (this.shown.files.some(isMoving)) return;
    this.show({ running: false, ended: true });
    this.setup.onEnd?.(this.shown.files);
  }

  private async sendOne(file: UploadFile) {
    const stop = new AbortController();
    this.stops.set(file.id, stop);
    this.change(file.id, { state: "sending", share: 0 });
    const mine = () => this.stops.get(file.id) === stop && !stop.signal.aborted;
    try {
      const said = await this.setup.send(file, { as: file.as, take: file.take, signal: stop.signal, onProgress: (share) => mine() && this.change(file.id, { share: Math.min(1, share) }) });
      if (mine()) this.change(file.id, { state: "done", share: 1, said: said || undefined });
    } catch (err) {
      // With no connection it waits for it, and is sent again from the start.
      if (mine()) this.change(file.id, this.shown.offline ? { state: "waiting", share: 0 } : { state: "failed", why: sayWhy(err) });
    }
    if (this.stops.get(file.id) === stop) this.stops.delete(file.id);
    this.pump();
  }

  setOffline(offline: boolean) {
    if (offline === this.shown.offline) return;
    this.show({ offline });
    this.pump();
  }

  /** The page is left: nothing goes on behind it. */
  end() {
    if (!this.shown.running) return;
    this.stops.forEach((s) => s.abort());
    this.stops.clear();
    this.show({ running: false, files: this.shown.files.map((f): UploadFile => (isMoving(f) ? { ...f, state: "ready", share: 0 } : f)) });
  }
}

/** A list of files that are to be uploaded: what to show, and what to do with it. */
export interface Uploading {
  run: UploadRun;
  shown: UploadShown;
  rules: UploadRules;
}

/**
 * The files a person has picked, and the way to send them. A run of its own
 * ends with the page. One that is `kept` elsewhere goes on behind other pages.
 */
export function useUpload(setup: UploadSetup, kept?: UploadRun): Uploading {
  const [own] = useState(() => kept ?? new UploadRun(setup));
  const run = kept ?? own;
  const shown = useSyncExternalStore(run.subscribe, run.get);
  useEffect(() => run.setUp(setup));
  useEffect(() => {
    const look = () => run.setOffline(!navigator.onLine);
    look();
    window.addEventListener("online", look);
    window.addEventListener("offline", look);
    return () => {
      window.removeEventListener("online", look);
      window.removeEventListener("offline", look);
      if (!kept) run.end();
    };
  }, [run, kept]);
  return { run, shown, rules: setup.rules };
}

/** What the files that are ready need, and whether there is room for them. */
export function roomFor(files: UploadFile[], rules: UploadRules): { need: number; full: boolean } {
  const need = sizeOf(files.filter(willGo));
  return { need, full: rules.room !== undefined && need > rules.room };
}
