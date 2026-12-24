import { formatBytes } from "@/lib/format";

/**
 * Downloads the portal saves itself (#2614): an asset, a managed resource and
 * an HTML or JSX asset's standalone file are read here with their progress
 * reported, then handed to the browser. The browser's own download bar
 * appears only once the whole file is handed to it, so until then the control
 * that started the download and its card are the only things that say it runs.
 */

/**
 * How far a download has got: preparing until the platform answers (an HTML or
 * JSX asset's standalone file is built first), then the bytes read so far out
 * of the size the answer declares, null when it declares none.
 */
export type DownloadProgress = { phase: "preparing" } | { phase: "downloading"; received: number; total: number | null };

/**
 * The size an answer declares for its body, null when it declares none or the
 * bytes read will not add up to it: a compressed body is declared at its
 * compressed size and read decompressed.
 */
export function declaredSize(res: Response): number | null {
  if (res.headers.get("Content-Encoding")) return null;
  const n = Number(res.headers.get("Content-Length"));
  return Number.isFinite(n) && n > 0 ? n : null;
}

/** Reads an answer's body to a blob, reporting the bytes read after each piece. */
export async function readBody(res: Response, onBytes: (received: number) => void): Promise<Blob> {
  const type = res.headers.get("Content-Type") ?? "";
  if (!res.body) {
    const blob = await res.blob();
    onBytes(blob.size);
    return blob;
  }
  const reader = res.body.getReader();
  const parts: BlobPart[] = [];
  let received = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      parts.push(value as BlobPart);
      received += value.byteLength;
      onBytes(received);
    }
  } catch (err) {
    // Nobody wants the rest: a stopped download no longer uses the connection.
    void reader.cancel().catch(() => {});
    throw err;
  }
  return new Blob(parts, { type });
}

/** What opening a download came to: the body read, or the status it was refused with (null: the platform was not reached). */
export type Fetched = { ok: true; res: Response; blob: Blob } | { ok: false; status: number | null; res?: Response };

/**
 * How often, at most, the bytes read are reported for a body of no declared
 * size. A body of a known size is reported once per whole percent, so a
 * control re-renders at most a hundred times however large the file.
 */
export const PROGRESS_INTERVAL_MS = 100;

/**
 * Opens a download and reads its body, reporting progress: preparing until the
 * platform answers when preparing is set, downloading from the start
 * otherwise. A refused answer is returned unread, so the caller can read why
 * from it. A report that throws ends the download, which is how one is stopped.
 */
export async function fetchWithProgress(open: () => Promise<Response>, report: (p: DownloadProgress) => void, preparing = false): Promise<Fetched> {
  report(preparing ? { phase: "preparing" } : { phase: "downloading", received: 0, total: null });
  let res: Response;
  try {
    res = await open();
  } catch {
    return { ok: false, status: null };
  }
  if (!res.ok) return { ok: false, status: res.status, res };
  const total = declaredSize(res);
  report({ phase: "downloading", received: 0, total });
  let lastShare = 0;
  let lastAt = 0;
  try {
    const blob = await readBody(res, (received) => {
      const p: DownloadProgress = { phase: "downloading", received, total };
      if (total) {
        const share = percent(p) ?? 0;
        if (share === lastShare) return;
        lastShare = share;
      } else {
        const now = Date.now();
        if (now - lastAt < PROGRESS_INTERVAL_MS) return;
        lastAt = now;
      }
      report(p);
    });
    report({ phase: "downloading", received: blob.size, total });
    return { ok: true, res, blob };
  } catch {
    return { ok: false, status: null };
  }
}

const LOST = "Your connection dropped. Check that you are online, then try again.";
const REFUSED: Record<number, string> = {
  401: "You are signed out. Sign in again, then try again.",
  403: "Downloading is turned off for your account. Ask an administrator if you need a copy.",
  404: "It is no longer here. Reload the page to see what is.",
  410: "It is no longer here. Reload the page to see what is.",
};

/** Why a download did not finish, and what to do: the status it was refused with, or null when there was no answer. */
export function failureMessage(status: number | null): string {
  if (status === null) return LOST;
  return REFUSED[status] ?? "Something went wrong on our side. Try again in a minute. If it keeps happening, tell an administrator.";
}

const SOON = 30;

/** The seconds to wait after too many downloads at once, null when that is not what was wrong. */
export function secondsToWait(got: Fetched): number | null {
  if (got.ok || got.status !== 429) return null;
  const n = Number(got.res?.headers.get("Retry-After"));
  return Number.isFinite(n) && n > 0 ? Math.ceil(n) : SOON;
}

/** The share read, 0 to 100, null while preparing or when the size is not known. */
export function percent(p: DownloadProgress): number | null {
  if (p.phase !== "downloading" || !p.total) return null;
  return Math.min(100, Math.floor((p.received / p.total) * 100));
}

/** Which of an asset's two files is downloaded, or any other file. */
export type DownloadKind = "offline" | "original" | "file";

/** What a running download's card says: "Preparing the file…", "Downloading, 42%" or "Downloading…". */
export function progressTitle(p: DownloadProgress): string {
  if (p.phase === "preparing") return "Preparing the file…";
  const share = percent(p);
  return share === null ? "Downloading…" : `Downloading, ${share}%`;
}

/** What is under it: the bytes so far, or what takes the time. */
export function progressDetail(p: DownloadProgress, kind: DownloadKind = "file"): string {
  if (p.phase === "preparing") return kind === "offline" ? "Putting the pictures and other parts into one file. This usually takes under a minute. You can keep reading." : "You can keep reading.";
  if (p.total) return `${formatBytes(p.received)} of ${formatBytes(p.total)}`;
  return p.received > 0 ? `${formatBytes(p.received)} so far. Full size unknown.` : "You can keep reading.";
}

/** What is said of a file that was saved whole. */
export function savedDetail(bytes: number, kind: DownloadKind): string {
  if (kind === "original") return "This is the original file. Its pictures and data may need the internet.";
  if (bytes === 0) return "It is empty, so the file is too.";
  return kind === "offline" ? `${formatBytes(bytes)}. It opens in any browser, without the internet.` : `${formatBytes(bytes)}.`;
}

/** Saves a blob under a file name through a temporary link. */
export function saveBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}
