import { useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Copy, Download, Folder, FolderInput, FolderOpen, FolderPlus, Info, KeyRound, Link, Pencil, Share2, Tag, Trash2, Upload, X } from "lucide-react";

import { MOST, type LibraryScope } from "@/api/portal/hooks/fileActions";
import { againFiles, type FileRow } from "@/api/portal/hooks/resourceList";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { useDownload } from "@/components/download/useDownload";
import type { Action } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import type { ListRow, ListSelection } from "@/components/ui/list";
import { copyText } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import type { OpenRow } from "@/lib/useListAddress";
import { useSelection } from "@/lib/useSelection";
import { sayCount } from "@/lib/values";
import type { NameOf } from "@/pages/assets/list/columns";
import type { Partly } from "@/pages/assets/list/partly";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { PartlyDone } from "@/pages/assets/parts/PartlyDone";
import { useMayShare } from "../parts/useMayShare";
import { FileThumb } from "../parts/FileThumb";
import { downloadFile, downloadZip, isOneFile, whyNoZip, zipFolder, zipName, type ZipFrom } from "./downloads";
import { WhenAndWho } from "./columns";
import { Details } from "./Details";
import { FileWindow, type FileDoing } from "./FileWindow";
import { filesOf, Found, isKept, kindOfFile, nounOf, sizeOf, underName, type FileItem, type FolderItem, type Item, type Kept } from "./items";
import { libraryAbout, libraryIcon } from "./libraries";
import { parentOf, type FilePlace } from "./place";
import { useArrived } from "./uploading";

interface Rights {
  shares: boolean;
  admin: boolean;
  /** The rows are found by a search, so where each stands is not plain. */
  found: boolean;
}

export type Do = (what: FileDoing["what"], items: Kept[]) => void;

const mayChange = (i: Kept) => i.row.may_change;
const mayMove = (i: Kept) => (i.kind === "file" ? i.row.may_move : i.row.may_change);
const mayDelete = (i: Kept) => (i.kind === "file" ? i.row.may_delete : i.row.may_change);
const isLocked = (i: Kept) => i.kind === "file" && i.row.shared !== undefined;

const NEEDS_FOLDER = "Not available for files shared with you";

type Act = (what: FileDoing["what"], label: string, icon: Action["icon"], more?: Partial<Action>) => Action;

/** What changes one folder. */
function folderChanges({ row }: FolderItem, { admin }: Rights, act: Act): Action[][] {
  const change = row.may_change ? [
    act("edit", "Name and description…", Pencil),
    act("move", "Move to…", FolderInput),
    act("tags", "Add tags to all files…", Tag, row.files ? {} : { reason: "The folder is empty" }),
  ] : [];
  return [change, admin && row.library === "global" ? [act("rights", "Edit access…", KeyRound, { hint: "Choose who can add and edit files" })] : []];
}

/** What changes one file. */
function fileChanges({ row }: FileItem, { shares }: Rights, act: Act): Action[][] {
  const change = row.may_change ? [
    act("edit", "Name, description and tags…", Pencil),
    ...(row.may_move ? [act("move", "Move to…", FolderInput)] : []),
    act("version", "Upload a new version…", Upload),
  ] : [];
  return [change, [...(shares && row.may_move && !row.shared ? [act("share", "Share…", Share2)] : []), act("project", "Add to project…", FolderPlus)]];
}

function changesOf(i: Kept, rights: Rights, onDo: Do): Action[][] {
  const act: Act = (what, label, icon, more) => ({ id: what, label, icon, onSelect: () => onDo(what, [i]), ...more });
  return i.kind === "folder" ? folderChanges(i, rights, act) : fileChanges(i, rights, act);
}

function actionsOf(i: Kept, rights: Rights, on: { onDo: Do; onDetails: () => void; onPlace: () => void; onDownload: () => void }): Pick<ListRow, "actions" | "destructive"> {
  const folder = i.kind === "folder";
  const where: Action[] = rights.found && !(i.kind === "file" && i.row.library === "shared") ? [{ id: "where", label: "Show in folder", icon: FolderOpen, onSelect: on.onPlace }] : [];
  const files = folder ? i.row.files : 1;
  const none = files ? undefined : "The folder is empty";
  return {
    actions: [
      [...where, { id: "details", label: "Details", icon: Info, onSelect: on.onDetails }, { id: "download", label: folder ? "Download as ZIP" : "Download", icon: Download, reason: none, onSelect: on.onDownload }],
      [
        ...(folder ? [] : [{ id: "reference", label: "Copy reference", hint: "For assistants and automations", icon: Copy, onSelect: () => copyText(`mcp:resource:${i.id}`, "The reference") }]),
        { id: "dlink", label: "Copy download link…", hint: "No sign-in required", icon: Link, reason: none, onSelect: () => on.onDo("link", [i]) },
      ],
      ...changesOf(i, rights, on.onDo),
    ],
    destructive: mayDelete(i) ? [{ id: "trash", label: "Delete…", icon: Trash2, onSelect: () => on.onDo("trash", [i]) }] : [],
  };
}

const NONE = "You have read-only access";

/** Why each of these cannot be done with all that is chosen. */
function whyNotAll(items: Kept[]) {
  const files = filesOf(items);
  const folders = items.length > files.length && "Available only for files";
  const read = !items.some(mayChange) && NONE;
  const move = !items.some(mayMove) && (items.every(isLocked) ? NEEDS_FOLDER : NONE);
  const remove = !items.some(mayDelete) && move;
  const zip = whyNoZip(items);
  return { read, move, remove, zip, project: folders, share: folders || (!files.some((f) => f.may_move) && move), untag: read || (!files.some((f) => f.tags.length) && "The selected files have no tags") };
}

/** What can be done with all that is chosen. */
function chosenActions(items: Kept[], { shares }: Rights, onDo: Do, onDownload: () => void): Pick<ListSelection, "actions" | "destructive"> {
  const act = (what: FileDoing["what"], label: string, icon: Action["icon"], reason: string | false): Action => ({ id: what, label, icon, reason: reason || undefined, onSelect: () => onDo(what, items) });
  const why = whyNotAll(items);
  return {
    actions: [
      [act("move", "Move…", FolderInput, why.move), act("tags", "Add tags…", Tag, why.read), { id: "download", label: "Download", icon: Download, reason: why.zip || undefined, onSelect: onDownload }],
      [act("untag", "Remove tags…", X, why.untag), ...(shares ? [act("share", "Share…", Share2, why.share)] : []), act("project", "Add to project…", FolderPlus, why.project), act("link", "Copy download link…", Link, why.zip)],
    ],
    destructive: [act("trash", "Delete…", Trash2, why.remove)],
  };
}

/** "New", or how many new files are in it. A file of the last upload is new to who uploaded it as well. */
function Marks({ item, arrived }: { item: Item; arrived: boolean }): ReactNode {
  const n = arrived || item.row.new;
  const many = typeof n === "number" ? n : 0;
  return (
    <>
      {n === true && <Badge variant="secondary">New</Badge>}
      {many > 0 && <Badge variant="secondary">{sayCount(many)} new</Badge>}
    </>
  );
}

const sayMay = ({ shared }: FileRow) => (shared?.may === "change" ? "Can edit" : `Can view${shared?.persona ? `, through your persona ${shared.persona}` : ""}`);

const lineOf = (item: Item, nameOf: NameOf, shared: boolean): ReactNode[] => [
  ...(item.kind === "file" ? [kindOfFile(item.row)] : []),
  sizeOf(item),
  <WhenAndWho key="when" item={item} nameOf={nameOf} shared={shared} />,
];

function Tile({ item, small }: { item: Item; small?: boolean }) {
  if (item.kind === "file") return <FileThumb file={item.row} small={small} />;
  const Icon = item.kind === "folder" ? Folder : libraryIcon(item.row.library);
  return <span className={small ? "grid size-9 place-items-center rounded-sm bg-selected text-link" : "grid aspect-4/3 w-full place-items-center bg-selected text-link"}><Icon aria-hidden className={small ? "size-4.5" : "size-8"} /></span>;
}

export interface RowsOf {
  rows: Item[];
  total: number;
  nameOf: NameOf;
  place: FilePlace;
  find: string;
  shared: boolean;
  found: boolean;
  /** Reads what is listed on every page, to choose all of it. */
  every?: () => Promise<Item[]>;
  hrefOf: (place: FilePlace) => string;
  /** The page of a file, with the list it was opened from. */
  toFile: (file: Pick<FileRow, "id">) => string;
  onTag: (tag: string) => void;
  open: OpenRow;
  scope: (library: string) => LibraryScope;
  mine: string;
  admin: boolean;
  /** Files stay within this library, such as a project's. */
  only?: string;
  onNavigate: Navigate;
}

const placeOfItem = (item: Item): FilePlace => ({ library: item.row.library, path: item.kind === "folder" ? item.row.path : "" });
const above = (i: Kept): FilePlace => ({ library: i.row.library, path: i.kind === "folder" ? parentOf(i.row.path) : (i.row.path ?? "") });

/** What a file or folder of the list is, beside it. */
function Opened({ kept, item: id, open, hrefOf, toFile, onTag, onDo, onDownload, onNavigate }: RowsOf & { item: string; kept: Kept[]; onDo: Do; onDownload: (items: Kept[]) => void }) {
  const item = kept.find((i) => i.id === id);
  if (!item) return null;
  const href = item.kind === "file" ? toFile(item.row) : hrefOf(placeOfItem(item));
  return (
    <Details
      item={item}
      onClose={open.onClose}
      onOpen={() => onNavigate(href)}
      onChange={mayChange(item) ? () => onDo("edit", [item]) : undefined}
      onDownload={() => onDownload([item])}
      onTag={onTag}
      onNavigate={onNavigate}
    />
  );
}

/** Chooses all that is listed, while that is not more than can be changed at once. */
const allOf = ({ every, total }: RowsOf, onItems: (items: Kept[]) => void) =>
  (every && total <= MOST ? () => { every().then((all) => onItems(all.filter(isKept)), (e: Error) => toast({ text: `Not all files could be selected. ${e.message}` })); } : undefined);

/** The rows of a place in Resources and all that is done from them. The windows this opens are `windows`. */
export function useFileRows(list: RowsOf) {
  const { rows, nameOf, place, find, shared, found, hrefOf, toFile, open, scope, mine, admin, only, onNavigate } = list;
  const qc = useQueryClient();
  const arrived = useArrived((a) => a.ids);
  const rights: Rights = { shares: useMayShare(), admin, found };
  const kept = rows.filter(isKept);
  const chosen = useSelection<Kept>(kept, (i) => i.id);
  const [showOnly, setOnly] = useState(false);
  const [doing, setDoing] = useState<FileDoing | null>(null);
  const [left, setLeft] = useState<Partly<Kept> | null>(null);
  const download = useDownload();
  const from: ZipFrom = { scope, ...place };
  const onlyChosen = showOnly && chosen.items.length > 0;
  const shown: Item[] = onlyChosen ? chosen.items : rows;
  const onDo: Do = (what, items) => setDoing({ what, items });

  const onDownload = (items: Kept[]) => {
    const [first] = items;
    if (isOneFile(items)) return void download.run(first!.name, downloadFile((first as { row: FileRow }).row), first!.id, "original");
    const said = whyNoZip(items);
    if (said) return toast({ text: said });
    const out = (names: string[]) => { if (names.length) toast({ text: `Not included in the ZIP file, because you do not have access: ${names.join(", ")}` }); };
    void download.run(zipName(zipFolder(items, place.path)), downloadZip(items, from, out), "zip", "file");
  };

  const hrefAt = (item: Item) => (item.kind === "file" ? toFile(item.row) : hrefOf(placeOfItem(item)));
  const rowOf = (item: Item): ListRow => {
    const href = hrefAt(item);
    const fresh = item.kind === "file" && arrived.has(item.id);
    const base: ListRow = {
      id: item.id,
      name: item.name,
      href: inBase(href),
      onOpen: () => onNavigate(href),
      tile: <Tile item={item} small />,
      picture: <Tile item={item} />,
      after: <Marks item={item} arrived={fresh} />,
      fresh,
      line: lineOf(item, nameOf, shared),
      card: { line: sizeOf(item) },
    };
    if (!isKept(item)) return { ...base, under: item.kind === "library" ? libraryAbout(item.row.library, item.row.name) : underName(item) };
    const about = found ? <Found item={item} find={find} /> : null;
    const may = shared && item.kind === "file" ? sayMay(item.row) : "";
    const under = found ? may : [may, underName(item)].filter(Boolean).join(" · ");
    return {
      ...base,
      under: under || undefined,
      below: about ?? undefined,
      ...actionsOf(item, rights, { onDo, onDetails: () => open.onOpen(item.id), onPlace: () => onNavigate(hrefOf(above(item))), onDownload: () => onDownload([item]) }),
    };
  };

  const selection: ListSelection = {
    ids: chosen.ids,
    onChange: (ids) => { chosen.onChange(ids); if (ids.size === 0) setOnly(false); },
    max: MOST,
    ...chosenActions(chosen.items, rights, onDo, () => onDownload(chosen.items)),
    only: onlyChosen,
    onOnly: setOnly,
    onAll: allOf(list, chosen.onItems),
  };

  const done = (applied: string[], part: Partly<Kept> | null) => {
    if (doing?.what === "trash" || doing?.what === "move") chosen.drop(applied);
    setDoing(null);
    setLeft(part);
  };
  const windows = (
    <>
      {open.id && <Opened {...list} item={open.id} kept={kept} onDo={onDo} onDownload={onDownload} />}
      {doing && <FileWindow doing={doing} place={place} from={from} mine={mine} scope={scope} only={only} onClose={() => { setDoing(null); againFiles(qc); }} onDone={done} onNavigate={onNavigate} />}
      <DownloadStatus download={download} />
    </>
  );
  return {
    rows: shown,
    total: onlyChosen ? shown.length : list.total,
    rowOf,
    selection: kept.length || chosen.ids.size ? selection : undefined,
    chosen: chosen.items,
    onDo,
    onDrop: (items: Kept[], onto: FilePlace) => setDoing({ what: "move", items, onto }),
    windows,
    left: left && <PartlyDone left={left} nouns={nounOf(left.reasons.flatMap((r) => r.items))} onShow={(items) => { chosen.onItems(items); setOnly(true); setLeft(null); }} onHide={() => setLeft(null)} />,
  };
}
