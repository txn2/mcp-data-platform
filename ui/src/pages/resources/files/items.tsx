import type { ReactNode } from "react";

import type { FilePerson, FileRow, FolderRow, FoundPart, LibraryRow } from "@/api/portal/hooks/resourceList";
import { Marked } from "@/components/patterns/Marked";
import { KIND_WORD } from "@/pages/assets/parts/words";
import { fileKindName } from "@/lib/fileKindName";
import { formatBytes } from "@/lib/format";
import { plural, sayWhen } from "@/lib/values";
import { libraryName, sayPlace } from "./libraries";

/** What a list in Resources holds: libraries at its top, then folders and files, and people whose files stand under their names. */
export type Item =
  | { kind: "library"; id: string; name: string; row: LibraryRow }
  | { kind: "person"; id: string; name: string; row: FilePerson }
  | { kind: "folder"; id: string; name: string; row: FolderRow }
  | { kind: "file"; id: string; name: string; row: FileRow };

export type FileItem = Extract<Item, { kind: "file" }>;
export type FolderItem = Extract<Item, { kind: "folder" }>;
/** What can be moved, tagged and deleted. */
export type Kept = FileItem | FolderItem;

export const folderId = (library: string, path: string) => `folder:${library}/${path}`;

export const libraryItem = (row: LibraryRow): Item => ({ kind: "library", id: `library:${row.library}`, name: libraryName(row.library, row.name), row });
export const personItem = (row: FilePerson): Item => ({ kind: "person", id: `person:${row.library}`, name: personName(row), row });
export const folderItem = (row: FolderRow): FolderItem => ({ kind: "folder", id: folderId(row.library, row.path), name: row.name, row });
export const fileItem = (row: FileRow): FileItem => ({ kind: "file", id: row.id, name: row.name, row });

export const isKept = (item: Item): item is Kept => item.kind === "file" || item.kind === "folder";
export const filesOf = (items: Item[]): FileRow[] => items.flatMap((i) => (i.kind === "file" ? [i.row] : []));
export const foldersIn = (items: Item[]): FolderRow[] => items.flatMap((i) => (i.kind === "folder" ? [i.row] : []));
/** How many files a change to these reaches. */
export const reached = (items: Item[]) => items.reduce((n, i) => n + (i.kind === "file" ? 1 : i.row.files), 0);

export const personName = ({ name, email }: Pick<FilePerson, "name" | "email">) => name || email || "Someone without a name";

/** What a list of files and folders is counted in. */
export const nounOf = (items: Item[]): [string, string] => {
  if (items.every((i) => i.kind === "file")) return ["file", "files"];
  return items.every((i) => i.kind === "folder") ? ["folder", "folders"] : ["item", "items"];
};
export const sayItems = (items: Item[]) => (items.length === 1 ? `“${items[0]!.name}”` : plural(items.length, ...nounOf(items)));

/** "Table", "PDF": what a file is, in a word. */
export const kindOfFile = (f: Pick<FileRow, "kind" | "content_type" | "filename">) => KIND_WORD[f.kind] ?? fileKindName({ contentType: f.content_type, fileName: f.filename });

export const changedAt = (item: Item): string | null | undefined => (item.kind === "file" ? item.row.updated_at : item.row.newest_at);
export const sizeOf = (item: Item): string => {
  if (item.kind === "file") return formatBytes(item.row.size_bytes);
  return item.row.files ? plural(item.row.files, "file") : "Empty";
};
export const day = (at?: string | null) => (at ? sayWhen(new Date(at)) : "");

const NEAR = 60;

/** The words around what was found in a file, with the ones looked for marked. */
export function Around({ parts }: { parts: FoundPart[] }) {
  return <>{parts.map((p, i) => (p.match ? <mark key={i} className="rounded-xs bg-warn-surface text-inherit">{p.text}</mark> : <span key={i}>{p.text}</span>))}</>;
}

const has = (text: string, find: string) => text.toLowerCase().includes(find.toLowerCase());

/** Why a file is among those found, where its name does not say it. */
function why({ row }: FileItem, find: string): ReactNode {
  if (row.found) return <Around parts={row.found.parts} />;
  if (!find || has(row.name, find)) return null;
  const tag = row.tags.find((t) => has(t, find));
  if (row.description && has(row.description, find)) return <Marked text={near(row.description, find)} find={find} />;
  return tag ? <>Tag: <Marked text={tag} find={find} /></> : null;
}

/** The part of a long text that holds the word. */
function near(text: string, find: string): string {
  const at = text.toLowerCase().indexOf(find.toLowerCase());
  const [from, to] = [Math.max(0, at - NEAR), at + find.length + NEAR];
  return `${from > 0 ? "…" : ""}${text.slice(from, to).trim()}${to < text.length ? "…" : ""}`;
}

export const placeOfFile = (row: FileRow) => (row.library === "shared" ? "" : sayPlace(row.library, row.path, row.library_name));

/** Where something that was found stands, and why it was found. */
export function Found({ item, find }: { item: Kept; find: string }) {
  const place = item.kind === "file" ? placeOfFile(item.row) || "Shared with you" : sayPlace(item.row.library, item.row.path.split("/").slice(0, -1).join("/"), item.row.library_name);
  const reason = item.kind === "file" ? why(item, find) : null;
  return (
    <>
      <span className="block">{place}</span>
      {reason && <span className="line-clamp-2">{reason}</span>}
    </>
  );
}

const firstLine = (text = "") => text.split("\n")[0]!.slice(0, 140);

/** What stands under a name in a folder: what it is for, or its tags. */
export function underName(item: Item): string {
  if (item.kind === "person") return [item.row.email && item.row.name ? item.row.email : "", item.row.persona_name, item.row.id && `ID ${item.row.id}`].filter(Boolean).join(" · ");
  if (item.kind === "library") return "";
  if (item.row.description && item.row.description !== item.name) return firstLine(item.row.description);
  return item.kind === "file" && item.row.tags.length ? `Tags: ${item.row.tags.join(", ")}` : "";
}
