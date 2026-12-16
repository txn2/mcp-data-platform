import { fetchZipLink, type DownloadExpiry, type ZipLink, type ZipSelection } from "@/api/resources/links";
import type { DownloadJob } from "@/components/download/useDownload";
import { failureMessage, fetchWithProgress, saveBlob } from "@/lib/download";
import type { ResourceRoot } from "../scopes";
import type { Entry } from "./model";

// Download and Copy link for several selected items (#3089): one zip of the
// selected files and of everything in the selected folders.

/** The most files one download holds. */
export const MAX_ZIP_FILES = 1000;

/** How many files a selection holds: its files, and every file in its folders. */
export function selectionFileCount(picked: Entry[]): number {
  return picked.reduce((n, e) => n + (e.kind === "file" ? 1 : e.count), 0);
}

/** Why a selection cannot be downloaded as one zip, or null when it can. */
export function tooManyMessage(count: number): string | null {
  if (count <= MAX_ZIP_FILES) return null;
  return `A download holds up to ${MAX_ZIP_FILES.toLocaleString("en-US")} files. This selection has ${count.toLocaleString("en-US")}. Select fewer, or download a folder at a time.`;
}

/** The zip's name: the folder in view's, as the platform names it. */
export function zipFileName(path: string): string {
  return `${path.split("/").filter(Boolean).pop() ?? "files"}.zip`;
}

/** The request for a zip of the selection, in the folder in view. */
export function zipSelection(
  root: ResourceRoot,
  path: string,
  picked: Entry[],
  expires?: DownloadExpiry,
): ZipSelection {
  const selection: ZipSelection = {
    scope: root.params.scope,
    path,
    ids: picked.flatMap((e) => (e.kind === "file" ? [e.resource.id] : [])),
    folders: picked.flatMap((e) => (e.kind === "folder" ? [e.path] : [])),
  };
  if (root.params.scope_id) selection.scope_id = root.params.scope_id;
  if (expires) selection.expires = expires;
  return selection;
}

/** What the reader is told when selected files were left out of a zip. */
export interface ZipNotice {
  title: string;
  /** Said before the names of the files left out. */
  lead: string;
  names: string[];
  /** Said after them. */
  tail: string;
}

/** The notice for a zip that left selected files out, or null when it holds them all. */
export function leftOutNotice(link: ZipLink, picked: Entry[]): ZipNotice | null {
  if (link.left_out.length === 0) return null;
  const nameOf = new Map(picked.flatMap((e) => (e.kind === "file" ? [[e.resource.id, e.name] as const] : [])));
  const names = link.left_out.map((l) => nameOf.get(l.id) ?? l.id);
  const n = names.length;
  return {
    title: `${n} ${n === 1 ? "file was" : "files were"} left out of ${link.name}`,
    lead: `You can view ${n === 1 ? "it" : "them"} but not download ${n === 1 ? "it" : "them"}:`,
    names,
    tail: `The other ${link.files} ${link.files === 1 ? "is" : "are"} in it.`,
  };
}

/** The path of a link on the platform the page is served from. */
export function linkPath(url: string): string {
  try {
    const u = new URL(url);
    return u.pathname + u.search;
  } catch {
    return url;
  }
}

/**
 * The job of a Download of several items: a single-download link to their zip,
 * then the zip itself, with its progress, saved under the zip's name.
 */
export function downloadZip(
  selection: ZipSelection,
  picked: Entry[],
  onNotice: (n: ZipNotice | null) => void,
): DownloadJob {
  return async (report) => {
    report({ phase: "preparing" });
    let link: ZipLink;
    try {
      link = await fetchZipLink({ ...selection, expires: "single_download" });
    } catch (err) {
      return err instanceof Error ? err.message : failureMessage(null);
    }
    onNotice(leftOutNotice(link, picked));
    const got = await fetchWithProgress(() => fetch(linkPath(link.url), { credentials: "omit" }), report, true);
    if (!got.ok) return failureMessage(got.status);
    saveBlob(got.blob, link.name);
    return null;
  };
}

/** What Copy link says once the link is on the clipboard. */
export function copiedZipMessage(link: ZipLink): string {
  const kind = link.expires === "6h" ? "that works for 6 hours" : "for a single download";
  return `Copied a link to ${link.name} ${kind}`;
}
