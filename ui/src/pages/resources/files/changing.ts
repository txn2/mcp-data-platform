import { useQueryClient } from "@tanstack/react-query";

import { againFiles, changeFiles, takeBackFiles, type FileBulk, type FileRow } from "@/api/portal/hooks/resourceList";
import { filesUnder, moveFolder, planOf, scopeOf, tooLargeOf, trashFolder, type LibraryScope } from "@/api/portal/hooks/fileActions";
import type { FolderMoveRequest } from "@/api/resources/types";
import { useChangeMany, type Answer, type Partly } from "@/pages/assets/list/partly";
import { fileItem, filesOf, nounOf, type FileItem, type FolderItem, type Kept } from "./items";
import { joinPath, type FilePlace } from "./place";

// What is done with files and folders together. A folder is changed as one
// where the server can, and otherwise through every file in it.

export interface MoveTo extends FilePlace {
  /** The sites that will stop showing the folder were read, and that is fine. */
  confirm?: string;
}

export type Change = { does: "move"; to: MoveTo } | { does: "files"; bulk: FileBulk } | { does: "trash" };

const targetOf = ({ scope, scope_id }: LibraryScope) => ({ to_scope: scope, ...(scope_id && { to_scope_id: scope_id }) });

/** The question to the server for a folder that goes into another, or gets another name. */
export function folderMove(folder: Pick<FolderItem["row"], "library" | "path">, to: FilePlace, mine: string): FolderMoveRequest {
  const from = { ...scopeOf(folder.library, mine), from: folder.path, to: to.path };
  return to.library === folder.library ? from : { ...from, ...targetOf(scopeOf(to.library, mine)) };
}

/** The way back of a move, which the server names in the same words. */
const wayBack = ({ scope, scope_id, from, to, to_scope, to_scope_id }: FolderMoveRequest): FolderMoveRequest =>
  (to_scope ? { scope: to_scope, scope_id: to_scope_id, from: to, to: from, to_scope: scope, to_scope_id: scope_id } : { scope, scope_id, from: to, to: from });

function whyNot(e: Error): string {
  if (tooLargeOf(e)) return "it has more files than one move takes. Move it individually to see details";
  const plan = planOf(e);
  if (!plan) return e.message;
  if (plan.conflict_count > 0) return "some of its file names already exist there";
  return plan.confirm ? "it is used on a site. Move it individually to see details" : e.message;
}

const EMPTY: Answer = { applied: [], skipped: [] };

/** The answers of several changes as one. Taking it back takes back each, the last one first. */
function together(answers: Answer[]): Answer {
  const back = answers.flatMap((a) => (a.undo ? [a.undo] : []));
  return {
    applied: answers.flatMap((a) => a.applied),
    skipped: answers.flatMap((a) => a.skipped),
    undo: back.length ? async () => { for (const undo of [...back].reverse()) await undo(); } : undefined,
  };
}

async function onFiles(files: FileRow[], bulk: FileBulk): Promise<Answer> {
  if (files.length === 0) return EMPTY;
  const done = await changeFiles(files.map((f) => f.id), bulk);
  return { applied: done.applied, skipped: done.skipped, undo: done.applied.length ? takeBackFiles(done, bulk) : undefined };
}

/** One folder after the other. One that is refused leaves the rest to go on. */
async function onFolders(folders: FolderItem[], act: (folder: FolderItem) => Promise<Answer["undo"]>): Promise<Answer> {
  const out: Answer[] = [];
  for (const folder of folders) {
    try {
      out.push({ applied: [folder.id], skipped: [], undo: await act(folder) });
    } catch (e) {
      out.push({ applied: [], skipped: [{ id: folder.id, reason: whyNot(e as Error) }] });
    }
  }
  return together(out);
}

async function moveAll(items: Kept[], to: MoveTo, mine: string): Promise<Answer> {
  const folders = items.filter((i): i is FolderItem => i.kind === "folder");
  const files = await onFiles(filesOf(items), { action: "move", library: to.library, path: to.path });
  const moved = await onFolders(folders, async ({ row }) => {
    const move = folderMove(row, { library: to.library, path: joinPath(to.path, row.name) }, mine);
    await moveFolder({ ...move, ...(to.confirm && { confirm: to.confirm }) });
    return () => moveFolder(wayBack(move));
  });
  return together([files, moved]);
}

const insideOf = (folder: FolderItem) => filesUnder(folder.row.library, folder.row.path);

/** Every file that a change to these reaches, those inside the folders too. */
export async function allFiles(items: Kept[]): Promise<FileRow[]> {
  const inside = await Promise.all(items.filter((i): i is FolderItem => i.kind === "folder").map(insideOf));
  return [...new Map([...filesOf(items), ...inside.flat()].map((f) => [f.id, f])).values()];
}

async function trashAll(items: Kept[], scope: (library: string) => LibraryScope): Promise<Answer> {
  const files = await onFiles(filesOf(items), { action: "trash" });
  const folders = await onFolders(items.filter((i): i is FolderItem => i.kind === "folder"), async ({ row }) => {
    const ids = await trashFolder(row.library, scope(row.library), row.path);
    return ids.length ? takeBackFiles({ action: "trash", requested: ids.length, applied: ids, skipped: [] }, { action: "trash" }) : undefined;
  });
  return together([files, folders]);
}

/** Changes the files themselves and every file in the folders. What was left out in a folder is said of the folder. */
async function filesInside(items: Kept[], bulk: FileBulk): Promise<Answer> {
  const reach = await Promise.all(items.map(async (item) => ({ item, files: item.kind === "file" ? [item.row] : await insideOf(item) })));
  const done = await onFiles([...new Map(reach.flatMap((r) => r.files).map((f) => [f.id, f])).values()], bulk);
  const left = new Map(done.skipped.map((s) => [s.id, s.reason]));
  const skipped = reach.flatMap(({ item, files }) => {
    const not = files.filter((f) => left.has(f.id));
    if (not.length === 0) return [];
    const reason = left.get(not[0]!.id)!;
    return [{ id: item.id, reason: item.kind === "file" ? reason : `${not.length} of its files: ${reason}` }];
  });
  return { ...done, applied: items.filter((i) => !skipped.some((s) => s.id === i.id)).map((i) => i.id), skipped };
}

/** Changes files and folders, and says what came of it. */
export function useApplyFiles(items: Kept[], { mine, scope = (l) => scopeOf(l, mine), onDone }: {
  /** Under what id the reader's own library is kept. */
  mine: string;
  scope?: (library: string) => LibraryScope;
  onDone: (applied: string[], left: Partly<Kept> | null) => void;
}) {
  const qc = useQueryClient();
  return useChangeMany<Kept, Change>(items, {
    nouns: nounOf(items),
    after: () => againFiles(qc),
    onDone,
    send: (_, change) => {
      if (change.does === "move") return moveAll(items, change.to, mine);
      return change.does === "trash" ? trashAll(items, scope) : filesInside(items, change.bulk);
    },
  });
}

export const asItems = (files: FileRow[]): FileItem[] => files.map(fileItem);
