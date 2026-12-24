import { useCallback, useEffect, useRef, useState } from "react";
import { failureMessage, fetchWithProgress, saveBlob, secondsToWait, type DownloadKind, type DownloadProgress, type Fetched } from "@/lib/download";

/** A part that could not be put in the offline copy, and why. */
export interface MissingPart {
  url: string;
  reason: string;
}

/** What a download came to, when it is more than saved or not. */
export type DownloadEnd =
  /** Saved, without these. */
  | { missing: MissingPart[] }
  /** Not saved. `wait` is the seconds to wait after too many at once. */
  | { why: string; lost?: boolean; wait?: number | null }
  /** The page asks what to do instead. */
  | { asked: true };

/**
 * A download's work (#2614): given where to report progress, it saves the file
 * and returns null, or returns what to tell the reader about why it did not.
 * Reporting throws once the download is stopped, and `signal` ends a request
 * that has no answer yet.
 */
export type DownloadJob = (report: (p: DownloadProgress) => void, signal?: AbortSignal) => Promise<string | null | DownloadEnd>;

/** One page's download: at most one runs at a time. */
export interface Download {
  /** The file the running or finished download saves. */
  name: string;
  /** What the running download is for, the name unless the caller says otherwise. */
  key: string;
  kind: DownloadKind;
  /** How far the running download has got, null when none runs. */
  progress: DownloadProgress | null;
  busy: boolean;
  /** Why the last download failed, null when it did not. */
  failure: string | null;
  /** It failed because there was no connection. */
  lost: boolean;
  /** When it can be tried again after too many at once, null when that is not what was wrong. */
  waitUntil: number | null;
  /** The file that was saved, until its card is closed. */
  saved: { bytes: number; missing: MissingPart[] } | null;
  /** Starts a download, unless one is running: a second click starts nothing. */
  run: (name: string, job: DownloadJob, key?: string, kind?: DownloadKind) => Promise<void>;
  /** Starts the failed download over. */
  retry: () => void;
  /** Stops the running download. Nothing is saved. */
  cancel: () => void;
  /** Closes its card. */
  dismiss: () => void;
}

type Result = Pick<Download, "failure" | "lost" | "waitUntil" | "saved">;
const NONE: Result = { failure: null, lost: false, waitUntil: null, saved: null };

function resultOf(end: string | null | DownloadEnd, bytes: number): Result {
  if (end === null) return { ...NONE, saved: { bytes, missing: [] } };
  if (typeof end === "string") return { ...NONE, failure: end };
  if ("missing" in end) return { ...NONE, saved: { bytes, missing: end.missing } };
  if ("asked" in end) return NONE;
  return { ...NONE, failure: end.why, lost: Boolean(end.lost), waitUntil: end.wait ? Date.now() + end.wait * 1000 : null };
}

/** Closing or reloading the tab would lose what has been read. The browser asks. */
function useAskBeforeClosing(busy: boolean) {
  useEffect(() => {
    if (!busy) return;
    const ask = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", ask);
    return () => window.removeEventListener("beforeunload", ask);
  }, [busy]);
}

/** The download state of one page (#2614). */
export function useDownload(): Download {
  const [progress, setProgress] = useState<DownloadProgress | null>(null);
  const [result, setResult] = useState(NONE);
  const [what, setWhat] = useState<{ name: string; key: string; kind: DownloadKind }>({ name: "", key: "", kind: "file" });
  // A ref, not the state: a second click lands before the first one's state
  // has rendered.
  const running = useRef<AbortController | null>(null);
  const last = useRef<{ name: string; job: DownloadJob; key: string; kind: DownloadKind } | null>(null);

  const run = useCallback(async (name: string, job: DownloadJob, key: string = name, kind: DownloadKind = "file") => {
    if (running.current) return;
    const stop = new AbortController();
    running.current = stop;
    last.current = { name, job, key, kind };
    setWhat({ name, key, kind });
    setResult(NONE);
    let bytes = 0;
    const report = (p: DownloadProgress) => {
      stop.signal.throwIfAborted();
      if (p.phase === "downloading") bytes = p.received;
      setProgress(p);
    };
    let end: string | null | DownloadEnd;
    try {
      end = await job(report, stop.signal);
    } catch {
      end = { why: failureMessage(null), lost: true };
    }
    // Stopped, and perhaps another has started since.
    if (running.current !== stop) return;
    running.current = null;
    setProgress(null);
    setResult(resultOf(end, bytes));
  }, []);

  const retry = useCallback(() => {
    const l = last.current;
    if (l) void run(l.name, l.job, l.key, l.kind);
  }, [run]);
  const cancel = useCallback(() => {
    running.current?.abort();
    running.current = null;
    setProgress(null);
  }, []);
  const dismiss = useCallback(() => setResult(NONE), []);
  const busy = progress !== null;
  useAskBeforeClosing(busy);

  return { ...what, ...result, progress, busy, run, retry, cancel, dismiss };
}

/** What is said of an answer that was not a file. */
export const failedWith = (got: Extract<Fetched, { ok: false }>): DownloadEnd => ({ why: failureMessage(got.status), lost: got.status === null, wait: secondsToWait(got) });

/** The job of a plain download: read what open answers, with its progress, and save it under name. */
export function saveDownload(open: (signal?: AbortSignal) => Promise<Response>, name: string): DownloadJob {
  return async (report, signal) => {
    const got = await fetchWithProgress(() => open(signal), report);
    if (!got.ok) return failedWith(got);
    signal?.throwIfAborted();
    saveBlob(got.blob, name);
    return null;
  };
}
