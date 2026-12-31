import { endingOf, numbered } from "./file";
import { formatBytes } from "./format";
import { plural } from "./values";

// What stands in the way of each file that is to be uploaded, and what is said
// about it (#3284). Sending them is lib/uploadRun.

/** What a name that is taken becomes. */
export type Taken = "new" | "both" | "skip";

export interface UploadRules {
  /** Bytes in one file. */
  maxSize: number;
  /** Files in one go. */
  maxCount: number;
  /** Endings that are taken, in small letters. Any, unless given. */
  endings?: string[];
  /** The endings in words: "photos and PDF files". */
  endingsSay?: string;
  /** Names that are there now. */
  there?: string[];
  /** The name a file gets, where names are tidied. */
  tidy?: (name: string) => string;
  /** How a second file of a name is numbered. " (2)", unless given. */
  sign?: (n: number) => string;
  /** What a name that is taken may become. A form has no names that are taken. */
  taken?: Taken[];
  /** Bytes that are free. */
  room?: number;
  /** Why this one is refused, or "". */
  refuse?: (file: Picked) => string;
  /** What a computer keeps in a folder for itself. It is not listed at all. */
  ignores?: (file: Picked) => boolean;
}

/** The part of a File this needs. */
export interface Picked {
  name: string;
  size: number;
  /** Its path in the folder it was picked with. */
  path?: string;
  /** What stands for it in a text until it is there. */
  held?: string;
  file?: File;
}

export type UploadState = "refused" | "ready" | "waiting" | "sending" | "done" | "failed" | "stopped";

export interface UploadFile extends Picked {
  id: string;
  state: UploadState;
  /** 0 to 1. */
  share: number;
  /** Why it was refused, or did not arrive. */
  why?: string;
  /** What becomes of it when its name is taken. */
  take?: Taken;
  /** A person chose that. */
  chosen?: boolean;
  /** Its name is taken. */
  clash: boolean;
  /** By another file in this list, not by one that is there. */
  twice: boolean;
  /** The name it gets. */
  as: string;
  /** What came of it, where the server says more than that it arrived. */
  said?: string;
}

export const pathOf = (f: Picked): string => f.path || f.name;
const key = (name: string) => name.toLowerCase();
const tidied = (f: Picked, rules: UploadRules) => (rules.tidy ?? String)(pathOf(f));

export function whyRefused(file: Picked, rules: UploadRules): string {
  if (rules.endings && !rules.endings.includes(endingOf(file.name))) return `Only ${rules.endingsSay ?? rules.endings.map((e) => `.${e}`).join(", ")} can be added here`;
  if (file.size > rules.maxSize) return `This file is larger than ${formatBytes(rules.maxSize)}`;
  return rules.refuse?.(file) ?? "";
}

/** The first number that makes the name free, there and in this list. */
function freeName(name: string, used: Set<string>, rules: UploadRules): string {
  for (let n = 2; ; n++) {
    const next = numbered(name, n, rules.sign);
    if (!used.has(key(next))) return next;
  }
}

/** What a taken name becomes until a person chooses. */
function firstTake(f: UploadFile, twice: boolean, rules: UploadRules): Taken {
  const kept = f.chosen && f.take;
  if (twice) return kept || (rules.taken?.includes("new") && !rules.taken.includes("both") ? "skip" : "both");
  return kept || (rules.taken?.includes("new") ? "new" : "both");
}

/** Looks again at every name: a file that is there, or one before it in the list, stands in its way. */
export function settle(files: UploadFile[], rules: UploadRules): UploadFile[] {
  const there = new Set((rules.there ?? []).map(key));
  const seen = new Set<string>();
  const names = new Set([...there, ...files.map((f) => key(tidied(f, rules)))]);
  return files.map((f) => {
    if (f.state === "refused") return f;
    const name = tidied(f, rules);
    if (f.state !== "ready") {
      seen.add(key(name));
      names.add(key(f.as));
      seen.add(key(f.as));
      return f;
    }
    const twice = seen.has(key(name));
    const clash = twice || there.has(key(name));
    if (!clash) {
      seen.add(key(name));
      return { ...f, clash, twice, take: undefined, chosen: false, as: name };
    }
    // A second one of a name that was the first is a new question.
    const take = firstTake(f.clash && f.twice !== twice ? { ...f, chosen: false } : f, twice, rules);
    const as = take === "both" ? freeName(name, names, rules) : name;
    if (take !== "skip") {
      seen.add(key(name));
      seen.add(key(as));
      names.add(key(as));
    }
    return { ...f, clash, twice, take, as };
  });
}

/** Puts what was picked on the list. `over` is how many were more than fit. */
export function addTo(files: UploadFile[], picked: Picked[], rules: UploadRules, id: () => string): { files: UploadFile[]; over: number } {
  const next = [...files];
  const same = (p: Picked) => next.some((f) => pathOf(f) === pathOf(p) && f.size === p.size && f.state !== "done");
  let over = 0;
  let held = next.filter((f) => f.state !== "refused").length;
  for (const p of picked) {
    if (rules.ignores?.(p) || same(p)) continue;
    const why = whyRefused(p, rules);
    if (!why && held >= rules.maxCount) {
      over++;
      continue;
    }
    if (!why) held++;
    next.push({ ...p, id: id(), state: why ? "refused" : "ready", share: 0, why, clash: false, twice: false, as: tidied(p, rules) });
  }
  return { files: settle(next, rules), over };
}

export const willGo = (f: UploadFile): boolean => f.state === "ready" && f.take !== "skip";
export const isMoving = (f: UploadFile): boolean => f.state === "waiting" || f.state === "sending";
export const isShort = (f: UploadFile): boolean => f.state === "failed" || f.state === "stopped";
export const sizeOf = (files: Picked[]): number => files.reduce((sum, f) => sum + f.size, 0);

/** "Up to 5,000 files, each at most 1 GB." said before a file is chosen. */
export function sayRules({ maxSize, maxCount, endingsSay }: UploadRules): string {
  const kinds = endingsSay ? `${endingsSay.charAt(0).toUpperCase()}${endingsSay.slice(1)}. ` : "";
  const each = formatBytes(maxSize);
  return maxCount === 1 ? `${kinds}At most ${each}.` : `${kinds}Up to ${plural(maxCount, "file")}, up to ${each} each.`;
}

const sizeSay = (f: Picked) => (f.size ? formatBytes(f.size) : "Empty, 0 bytes");

function sayReady(f: UploadFile): string {
  const size = sizeSay(f);
  if (f.take === "skip") return `${size}. ${f.twice ? "Skipped, because it is on the list twice" : "Skipped, the existing file is kept"}`;
  const twice = f.twice ? "This name is on the list twice. " : "";
  if (f.take === "both") return `${size}. ${twice}Will be named ${f.as}`;
  if (f.clash) return `${size}. ${twice}${f.as === pathOf(f) ? "A file with this name already exists" : `${f.as} already exists`}`;
  return f.as === pathOf(f) ? size : `${size}. Will be named ${f.as}`;
}

export interface UploadWords {
  /** The one that is there stays in a history, so nothing is replaced. */
  versions?: boolean;
  /** The files go with the answers of a form. */
  form?: boolean;
}

function sayDone(f: UploadFile, { versions, form }: UploadWords): string {
  if (f.said) return f.said;
  if (f.clash && f.take === "new") return versions ? "Added as the new version" : "Replaced";
  if (f.as !== pathOf(f)) return `${form ? "Sent" : "Added"} as ${f.as}`;
  return form ? "Sent" : "Added";
}

/** What is said under a file's name. */
export function sayFile(f: UploadFile, words: UploadWords = {}): { text: string; tone: "plain" | "bad" | "ok" } {
  switch (f.state) {
    case "refused": return { text: `${f.why}. This file will be skipped.`, tone: "bad" };
    case "failed": return { text: f.why || "Upload failed", tone: "bad" };
    case "stopped": return { text: "Canceled", tone: "plain" };
    case "waiting": return { text: `Waiting, ${sizeSay(f)}`, tone: "plain" };
    case "sending": return { text: f.size ? `${formatBytes(f.size * f.share)} of ${formatBytes(f.size)}` : sizeSay(f), tone: "plain" };
    case "done": return { text: sayDone(f, words), tone: "ok" };
    default: return { text: sayReady(f), tone: "plain" };
  }
}

export interface UploadGroup {
  id: "open" | "sending" | "next" | "done" | "stopped" | "out";
  title: string;
  files: UploadFile[];
  /** How many are shown before "Show all". */
  first: number;
}

/** The list in the order it matters: what needs a person first, then what moves, then the rest. */
export function groupsOf(files: UploadFile[], { form, over }: UploadWords & { /** The run has ended. */ over?: boolean }): UploadGroup[] {
  const moving = files.some(isMoving);
  const settled = moving || Boolean(over);
  const left = (f: UploadFile) => f.state === "ready" && f.take === "skip" && settled;
  const asks = (f: UploadFile) => f.state === "ready" && f.clash && !form && !left(f);
  const list = moving ? 3 : 8;
  const group = (id: UploadGroup["id"], title: string, first: number, is: (f: UploadFile) => boolean): UploadGroup => ({ id, title, first, files: files.filter(is) });
  return [
    group("open", "Not uploaded yet", 20, (f) => f.state === "refused" || f.state === "failed" || asks(f)),
    group("sending", "Uploading now", 9, (f) => f.state === "sending"),
    group("next", nextTitle(moving, form), list, (f) => f.state === "waiting" || (f.state === "ready" && !asks(f) && !left(f))),
    group("done", form ? "Sent" : "Added", list, (f) => f.state === "done"),
    group("stopped", "Stopped", list, (f) => f.state === "stopped"),
    group("out", "Skipped", list, left),
  ].filter((g) => g.files.length > 0);
}

function nextTitle(moving: boolean, form?: boolean): string {
  if (moving) return "Waiting";
  return form ? "Selected" : "Ready to upload";
}

/** How far all of it is. */
export function progressOf(files: UploadFile[]): { done: number; of: number; bytes: number; ofBytes: number } {
  const all = files.filter((f) => isMoving(f) || f.state === "done");
  const bytes = all.reduce((sum, f) => sum + (f.state === "done" ? f.size : f.size * f.share), 0);
  return { done: all.filter((f) => f.state === "done").length, of: all.length, bytes, ofBytes: sizeOf(all) };
}

/** "3 files added, 2 got a new version." and what did not arrive. */
export function sayResult(files: UploadFile[], words: UploadWords): { title: string; rest: string; bad: boolean } {
  const failed = files.filter((f) => f.state === "failed").length;
  const stopped = files.filter((f) => f.state === "stopped").length;
  if (words.form) return { title: "Your form has not been sent yet.", rest: `${plural(failed + stopped, "file is", "files are")} missing.`, bad: true };
  const done = files.filter((f) => f.state === "done");
  const fresh = done.filter((f) => f.clash && f.take === "new").length;
  const added = done.length - fresh;
  const parts = [
    added > 0 && `${plural(added, "file")} added`,
    fresh > 0 && `${fresh.toLocaleString("en-US")} ${words.versions ? "updated to a new version" : "replaced"}`,
    done.length === 0 && "No files uploaded",
  ].filter(Boolean);
  const rest = [
    failed > 0 && `${failed.toLocaleString("en-US")} could not be uploaded.`,
    stopped > 0 && `${stopped.toLocaleString("en-US")} canceled.`,
  ].filter(Boolean);
  return { title: `${parts.join(", ")}.`, rest: rest.join(" "), bad: failed > 0 };
}
