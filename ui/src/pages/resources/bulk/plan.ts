/**
 * Turning what a person picked into the files a bulk upload sends (#1862).
 *
 * A picked folder, a dropped folder and an unpacked archive all arrive as
 * files with a relative path. The directories in that path become resource
 * folders beneath the base folder the dialog names, so a brand kit filed as
 * acme/logos/color arrives in the same shape.
 */

/** The most files one batch sends. Past it a file waits for another batch. */
export const MAX_BATCH_FILES = 5000;

/** The largest archive the browser unpacks (1 GiB). */
export const MAX_ZIP_BYTES = 1024 * 1024 * 1024;

/**
 * One file as it was picked: the bytes and where they sat relative to what was
 * picked. A source that could not be read (an archive that would not unpack)
 * carries the reason instead of being dropped, so it is listed rather than lost.
 */
export interface SourceFile {
  file: File;
  /** Slash-separated, the file name last, e.g. "logos/color/acme.png". */
  relPath: string;
  problem?: string;
}

/**
 * isIgnored reports a path the batch skips without listing: operating-system
 * litter a person never meant to upload. Any dotfile or dot-directory (.DS_Store,
 * .git), the __MACOSX folder an archive made on a Mac carries, and Thumbs.db.
 */
export function isIgnored(relPath: string): boolean {
  const parts = relPath.split("/").filter(Boolean);
  if (parts.some((p) => p.startsWith(".") || p === "__MACOSX")) return true;
  return (parts[parts.length - 1] ?? "").toLowerCase() === "thumbs.db";
}

/** targetPath is the folder one item is filed in, beneath the base folder. */
export function targetPath(base: string, relDir: string): string {
  if (relDir === "") return base;
  return base === "" ? relDir : `${base}/${relDir}`;
}
