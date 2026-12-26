import type { UploadedFile } from "@/api/sites/publish";
import { fflateUnzip, isZip, type Unzip } from "@/pages/resources/bulk/collect";
import type { Picked } from "@/lib/upload";

// Reads a folder or a .zip file a person chose, so that only what changed has
// to be sent (#3383).

export interface LocalFile extends UploadedFile {
  file: Blob;
}
export interface LocalFiles {
  /** The folder or the .zip file, as the person knows it. */
  name: string;
  zip: boolean;
  files: LocalFile[];
}

/** What a computer adds to folders by itself. */
const JUNK = /(^|\/)(\.DS_Store|Thumbs\.db|desktop\.ini|\.git\/.*|__MACOSX\/.*)$/;
const AT_ONCE = 8;

const hex = (bytes: ArrayBuffer) => Array.from(new Uint8Array(bytes), (b) => b.toString(16).padStart(2, "0")).join("");

/** The folder everything is in, which visitors never see in an address. */
export function topFolder(paths: string[]): string {
  const first = paths[0]?.split("/")[0] ?? "";
  return first && paths.every((p) => p.startsWith(`${first}/`)) ? `${first}/` : "";
}

async function unpacked(zip: File, unzip: Unzip): Promise<{ path: string; file: Blob }[]> {
  const entries = await unzip(new Uint8Array(await zip.arrayBuffer())).catch(() => {
    throw new Error("This .zip file could not be opened. It may be damaged, or it needs a password.");
  });
  return Object.entries(entries).filter(([path]) => !path.endsWith("/")).map(([path, data]) => ({ path, file: new Blob([data as BlobPart]) }));
}

async function signed(files: { path: string; file: Blob }[]): Promise<LocalFile[]> {
  const out: LocalFile[] = [];
  for (let at = 0; at < files.length; at += AT_ONCE) {
    out.push(...(await Promise.all(files.slice(at, at + AT_ONCE).map(async ({ path, file }) => ({ path, file, size: file.size, sha256: hex(await crypto.subtle.digest("SHA-256", await file.arrayBuffer())) })))));
  }
  return out;
}

export interface Limits {
  max_release_files: number;
  max_file_bytes: number;
  max_release_bytes: number;
}

/** Whether reading them would be in vain: the server refuses them for their size or their number. */
const tooMuch = (files: { file: Blob }[], l?: Limits) =>
  l !== undefined && (files.length > l.max_release_files || files.some((f) => f.file.size > l.max_file_bytes) || files.reduce((n, f) => n + f.file.size, 0) > l.max_release_bytes);

/** Files that are too large are not read: a digest that is not one says so to the server, which names the limit. */
const unsigned = (files: { path: string; file: Blob }[]): LocalFile[] => files.map(({ path, file }) => ({ path, file, size: file.size, sha256: "0".repeat(64) }));

type Found = { path: string; file: Blob }[];

const theZip = (picked: Picked[]): File | undefined => (picked.length === 1 && picked[0]?.file && isZip(picked[0].file) ? picked[0].file : undefined);
const plain = (picked: Picked[]): Found => picked.map((p) => ({ path: p.path || p.name, file: p.file as Blob }));

export async function readPicked(picked: Picked[], limits?: Limits, unzip: Unzip = fflateUnzip): Promise<LocalFiles> {
  const zip = theZip(picked);
  const all = (zip ? await unpacked(zip, unzip) : plain(picked)).filter((f) => !JUNK.test(f.path));
  const [first] = all;
  if (!first) throw new Error(zip ? "This .zip file is empty." : "This folder is empty.");
  const top = topFolder(all.map((f) => f.path));
  const files = all.map((f) => ({ ...f, path: f.path.slice(top.length) }));
  const folder = top.slice(0, -1) || (all.length === 1 ? first.path : "Files you chose");
  return { name: zip?.name ?? folder, zip: zip !== undefined, files: tooMuch(files, limits) ? unsigned(files) : await signed(files) };
}
