import { zipLink } from "@/api/portal/hooks/fileActions";
import type { FileRow } from "@/api/portal/hooks/resourceList";
import { resourceFetch, resourceFetchRaw } from "@/api/resources/client";
import { fetchDownloadLink, type DownloadExpiry, type ZipLink } from "@/api/resources/links";
import type { LibraryScope } from "@/api/portal/hooks/fileActions";
import type { Resource } from "@/api/resources/types";
import { failedWith, saveDownload, type DownloadJob } from "@/components/download/useDownload";
import { fetchWithProgress, saveBlob } from "@/lib/download";
import { formatBytes } from "@/lib/format";
import { sayCount } from "@/lib/values";
import { filesOf, foldersIn, type Kept } from "./items";
import { nameOf } from "./place";

// Files as they are downloaded: one by itself, and several or a folder as one
// ZIP file.

/** The most files chosen one by one that one ZIP file holds. */
const MOST_FILES = 1000;
const MOST_BYTES = 10 * 1024 ** 3;

/** A file goes out under the name it came with, where that differs in its capitals. */
export const downloadFile = (file: Pick<FileRow, "id" | "filename">): DownloadJob => async (report, signal) => {
  const known = await resourceFetch<Resource>(`/${encodeURIComponent(file.id)}`, { signal }).catch(() => null);
  return saveDownload((stop) => resourceFetchRaw(`/${encodeURIComponent(file.id)}/content`, { signal: stop }), known?.original_filename || file.filename)(report, signal);
};

const sizeOf = (items: Kept[]) => items.reduce((n, i) => n + i.row.size_bytes, 0);

/** Why these cannot come as one ZIP file, or "". */
export function whyNoZip(items: Kept[]): string {
  const [files, folders] = [filesOf(items), foldersIn(items)];
  if (files.length > MOST_FILES) return `At most ${sayCount(MOST_FILES)} files at once. Choose fewer, or download their folder.`;
  if (sizeOf(items) > MOST_BYTES) return `They are ${formatBytes(sizeOf(items))} together. At most ${formatBytes(MOST_BYTES)} can be downloaded at once.`;
  if (new Set(folders.map((f) => f.library)).size > 1) return "Download folders of one library at a time.";
  return files.length + folders.reduce((n, f) => n + f.files, 0) === 0 ? "There are no files in it." : "";
}

/** Whether these are one file, which goes out as it is. */
export const isOneFile = (items: Kept[]) => items.length === 1 && items[0]!.kind === "file";

/** The folder that a ZIP file is named after. */
export function zipFolder(items: Kept[], here: string): string {
  const folders = foldersIn(items);
  return items.length === 1 && folders[0] ? folders[0].path : here;
}
export const zipName = (path: string) => `${nameOf(path) || "files"}.zip`;

export interface ZipFrom {
  scope: (library: string) => LibraryScope;
  /** The library and folder they are chosen in. */
  library: string;
  path: string;
}

function askZip(items: Kept[], { scope, library, path }: ZipFrom, expires: DownloadExpiry): Promise<ZipLink> {
  const folders = foldersIn(items);
  return zipLink({ ...scope(folders[0]?.library ?? library), path: zipFolder(items, path), ids: filesOf(items).map((f) => f.id), folders: folders.map((f) => f.path), expires });
}

/** The address of a link on the platform that this page came from. */
function here(url: string): string {
  const u = new URL(url, window.location.href);
  return u.pathname + u.search;
}

/** Downloads several files, and says which of them were left out. */
export const downloadZip = (items: Kept[], from: ZipFrom, onLeftOut: (names: string[]) => void): DownloadJob => async (report, signal) => {
  report({ phase: "preparing" });
  let link: ZipLink;
  try {
    link = await askZip(items, from, "single_download");
  } catch (e) {
    return { why: (e as Error).message };
  }
  const got = await fetchWithProgress(() => fetch(here(link.url), { credentials: "omit", signal }), report, true);
  if (!got.ok) return failedWith(got);
  signal?.throwIfAborted();
  saveBlob(got.blob, link.name);
  onLeftOut(link.left_out.map((l) => filesOf(items).find((f) => f.id === l.id)?.name ?? "one that is not there any more"));
  return null;
};

/** A link that downloads them without signing in. */
export async function downloadLink(items: Kept[], from: ZipFrom, expires: DownloadExpiry): Promise<{ url: string; leftOut: number }> {
  if (isOneFile(items)) return { url: (await fetchDownloadLink(items[0]!.id, expires)).url, leftOut: 0 };
  const link = await askZip(items, from, expires);
  return { url: link.url, leftOut: link.left_out.length };
}
