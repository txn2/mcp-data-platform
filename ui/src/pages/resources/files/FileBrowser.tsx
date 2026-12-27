import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Folder, FolderOpen, FolderPlus, Upload } from "lucide-react";

import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { useUploadLimit } from "@/api/portal/hooks/uploadLimit";
import { useUploadLinks } from "@/api/resources/links";
import { AttributeTermButton } from "@/components/attributes/AttributeTermButton";
import { useTermAddress } from "@/components/attributes/termList";
import { Button } from "@/components/ui/button";
import { ListPage } from "@/components/ui/list";
import { Say } from "@/components/ui/say";
import { useFileDrop } from "@/components/ui/upload-area";
import { useIsMobile } from "@/hooks/useIsMobile";
import type { Picked } from "@/lib/upload";
import type { Uploading } from "@/lib/uploadRun";
import { useLatest } from "@/lib/useLatest";
import { soon } from "@/lib/soon";
import { cn } from "@/lib/utils";
import { RemovedFilters, withoutLost } from "@/pages/assets/list/AssetsPage";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { emptyWords, LookSwitch, nounsOf, placeActions, searchLabel, shownAs, type Window } from "./chrome";
import { Crumbs } from "./Crumbs";
import { useDragging } from "./dragging";
import { NewFolderSheet } from "./FileForms";
import { ShareFiles } from "./FileWindow";
import { FolderSide } from "./FolderSide";
import { folderItem, isKept, type FolderItem, type Kept } from "./items";
import { isDeepest, libraryName, mayAddSomewhere, NO_DEEPER } from "./libraries";
import { keepLookedFor, useLookedFor } from "./lookedFor";
import { keptLook, nameOf, parentOf, placeHref, readLook, readQuery, TOP, withLook, type FilePlace, type Home } from "./place";
import { NewProgramLink, ProgramLinks } from "./ProgramLinks";
import { UploadNote, UploadSheet } from "./UploadSheet";
import { setToShare, startJob, useArrived, useFileUpload, type Into } from "./uploading";
import { useFileRows } from "./useFileRows";
import { useFiles } from "./useFiles";
import { About, crumbsOf, usePlace, type Where } from "./where";

export interface BrowserProps {
  home: Home;
  currentPath: string;
  onNavigate: Navigate;
  /** The page of a file. */
  fileHref: (id: string) => string;
  /** The page around it asks for an upload. */
  uploading?: boolean;
  onUploading?: () => void;
}

const onRow = (e: KeyboardEvent, kept: Kept[]) => {
  const at = e.target as HTMLElement;
  if (at.closest("input, textarea, select, [role=menu], [role=dialog]")) return undefined;
  const id = at.closest<HTMLElement>("[data-row]")?.dataset.row;
  return { item: kept.find((i) => i.id === id) };
};

/** Files let go over the page: into the folder under them, else into the place that is shown. */
function useDrops(start: (into: FilePlace | null, files: Picked[]) => void, off: boolean) {
  const over = useRef<FilePlace | null>(null);
  const [name, setName] = useState("");
  const files = useFileDrop((picked) => start(over.current, picked), off);
  const onOver = (folder: FolderItem | null) => {
    over.current = folder && { library: folder.row.library, path: folder.row.path };
    setName(folder?.name ?? "");
  };
  return { files, name, onOver };
}

/** Where files that are held over the page go. */
function DropNote({ over, where: { mayAdd, place, name } }: { over: string; where: Where }) {
  const to = over || (mayAdd && (nameOf(place.path) || name));
  return <p role="status" className="fixed bottom-6 left-1/2 z-40 flex max-w-[calc(100vw-2rem)] -translate-x-1/2 items-center gap-2 rounded-md bg-primary px-4 py-2.5 font-semibold text-primary-foreground shadow-lg"><Upload aria-hidden className="size-4 shrink-0" /><span className="wrap-anywhere">{to ? `Drop to upload to “${to}”` : "Drop to choose a folder"}</span></p>;
}

/** Whether this is a library where the reader may add to some folders only. */
const inPart = ({ place: { library, path }, mayAdd, libraries }: Where) => !mayAdd && path === "" && Boolean(libraries?.find((l) => l.library === library)?.may_add_folders?.length);

/** Opens the upload for the place that is shown, or for the folder that files were dropped on. */
function useStart(where: Where) {
  const { place, libraries, name, scope, mayAdd } = where;
  const homeOf = (library: string) => (library === place.library ? name : libraryName(library, libraries?.find((l) => l.library === library)?.name));
  const into = (to: FilePlace): Into => ({ ...to, scope: scope(to.library), home: homeOf(to.library), name: nameOf(to.path) || homeOf(to.library) });
  return {
    start: (files: Picked[] = [], share = false) => startJob(mayAdd ? into(place) : null, { files, share, within: inPart(where) ? place.library : undefined }),
    startAt: (to: FilePlace, files: Picked[]) => startJob(into(to), { files }),
  };
}

/** The list and what is chosen in it. */
function useBrowser({ home, currentPath, onNavigate, fileHref }: BrowserProps) {
  const where = usePlace(currentPath, home);
  const { place, admin, mine, scope } = where;
  const only = home.library !== undefined;
  const [asked, onState, open] = useTermAddress(readQuery(currentPath), onNavigate);
  const look = readLook(currentPath, place, only);
  const list = useFiles(place, asked, look);
  const state = withoutLost(asked, list.removed);
  const search = currentPath.split("#")[0]!.split("?")[1] ?? "";
  const hrefOf = (to: FilePlace) => `${placeHref(to, home)}${keptLook(search)}`;
  const shared = place.library === "shared" && (list.shows === "folder" || look !== "all");
  const rows = useFileRows({
    ...list, place, find: state.q.trim(), shared, found: list.shows === "found", hrefOf, open, scope, mine, admin,
    only: home.library,
    toFile: (f) => fileHref(f.id),
    onTag: (tag) => onNavigate(`${placeHref(place, home)}?${new URLSearchParams({ "f.tag": tag })}`),
    onNavigate: (to, opts) => { keepLookedFor(state.q); onNavigate(to, opts); },
  });
  return { where, only, state, onState, open, look, list, shared, rows, hrefOf, goTo: (to: FilePlace) => onNavigate(hrefOf(to)) };
}

type Browser = ReturnType<typeof useBrowser>;

/** F2 renames, Delete deletes, and Backspace goes to the folder above. */
function keysOf({ where: { place }, goTo, rows }: Browser, kept: Kept[]) {
  return (e: KeyboardEvent) => {
    const row = onRow(e, kept);
    if (!row) return;
    const { item } = row;
    if (e.key === "Backspace" && place.path) return goTo({ library: place.library, path: parentOf(place.path) });
    if (!item?.row.may_change) return;
    if (e.key === "F2") rows.onDo("edit", [item]);
    if (e.key === "Delete") rows.onDo("trash", rows.chosen.includes(item) ? rows.chosen : [item]);
  };
}

function Missing({ onTop }: { onTop: () => void }) {
  return <Say icon={FolderOpen} title="Folder not found" actions={<Button type="button" onClick={onTop}>Go to top level</Button>}>This folder was moved, renamed or deleted.</Say>;
}

/** The libraries, folders and files of Resources, or the files of one library alone. */
export function FileBrowser(props: BrowserProps) {
  const browser = useBrowser(props);
  const { where, only, list, rows, hrefOf, goTo } = browser;
  const { place, scope } = where;
  const upload = useFileUpload(place, goTo);
  const [win, setWin] = useState<Window>(null);
  const toShare = useArrived((a) => a.toShare);
  const phone = useIsMobile();
  const kept = list.rows.filter(isKept);
  const { drag, folderAt, onto } = useDragging({ kept, chosen: rows.chosen, onMove: rows.onDrop });
  const { start, startAt } = useStart(where);
  const { files, name: over, onOver } = useDrops((to, picked) => (to ? startAt(to, picked) : start(picked)), !where.mayAdd && !mayAddSomewhere(where.libraries));
  if (list.missing) return <Missing onTop={() => goTo(only ? { library: place.library, path: "" } : TOP)} />;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4 lg:grid-cols-[14rem_minmax(0,1fr)]">
      {!phone && <div className="max-lg:hidden"><FolderSide only={props.home.library} now={place} hrefOf={hrefOf} onOpen={goTo} onDrop={onto} /></div>}
      <div {...files.drop} {...drag} onDragOverCapture={(e) => { onOver(folderAt(e)); drag.onDragOverCapture(e); }} onDropCapture={(e) => { onOver(folderAt(e)); drag.onDropCapture(e); }} onKeyDown={keysOf(browser, kept)} className={cn("min-w-0 rounded-lg [&_[data-over]]:bg-selected", files.over && "outline-2 outline-dashed outline-offset-4 outline-ring")}>
        {files.over && <DropNote over={over} where={where} />}
        <Listing {...props} browser={browser} upload={upload} phone={phone} onWindow={setWin} onUpload={(share) => start([], share)} />
      </div>
      {rows.windows}
      <UploadSheet upload={upload} scope={scope} only={props.home.library} />
      {props.uploading && <AskedFor onStart={() => { start(); props.onUploading?.(); }} />}
      <Windows open={win} where={where} only={props.home.library} onOpen={setWin} />
      {toShare.length > 0 && <ShareFiles files={toShare} onClose={() => setToShare([])} onDone={() => setToShare([])} />}
    </div>
  );
}

function Windows({ open, where: { place, scope, name, mayAdd }, only, onOpen }: { open: Window; where: Where; only?: string; onOpen: (w: Window) => void }) {
  const close = () => onOpen(null);
  switch (open) {
    case "folder": return <NewFolderSheet library={place.library} path={place.path} inside={nameOf(place.path) || name} scope={scope} onClose={close} onMade={close} />;
    case "link": return <NewProgramLink start={place} only={only} scope={scope} onClose={close} />;
    case "links": return <ProgramLinks onNew={mayAdd ? () => onOpen("link") : undefined} onClose={close} />;
    default: return null;
  }
}

/** Upload and New folder. A phone has the second in the menu. */
function Adding({ where, soon: waits, phone, onUpload, onFolder }: { where: Where; /** Whether this reader may add here is not known yet. */ soon?: string; phone: boolean; onUpload: () => void; onFolder: () => void }) {
  return (
    <>
      <Button type="button" className={waits} onClick={onUpload}><Upload />Upload</Button>
      {(where.mayAdd || waits) && !phone && <Button type="button" variant="outline" className={waits} reason={isDeepest(where.place.path) ? NO_DEEPER : undefined} onClick={onFolder}><FolderPlus />New folder</Button>}
    </>
  );
}

/** Lists that are no place to add to: which one is asked then. */
const NO_PLACE = ["", "shared", "projects"];
const mayUpload = (where: Where) => where.mayAdd || inPart(where) || (NO_PLACE.includes(where.place.library) && mayAddSomewhere(where.libraries));

interface ListingProps extends BrowserProps {
  browser: Browser;
  upload: Uploading;
  phone: boolean;
  onWindow: (w: Window) => void;
  onUpload: (share: boolean) => void;
}

/** The list with its search, its filters and what can be done with the place. */
function Listing({ home, currentPath, onNavigate, browser, upload, phone, onWindow, onUpload }: ListingProps) {
  const { where, only, state, onState, open, look, list, shared, rows, hrefOf } = browser;
  const { place, admin } = where;
  const groups = useFilterGroups("resource").data;
  const links = useUploadLinks(where.mayAdd).data?.length;
  const words = useLookedFor();
  const { above, here } = crumbsOf(where, home, hrefOf);
  const { title, text } = emptyWords(where, useUploadLimit());
  const ofFiles = list.shows === "folder" || list.shows === "found";
  const rights = admin && place.library === "global" && list.folder ? () => rows.onDo("rights", [folderItem(list.folder!)]) : undefined;
  const again = (q: string) => onState({ ...state, q, page: 1 });
  return (
    <ListPage
      {...list}
      {...shownAs(list, { state, groups, admin, shared, project: only })}
      rows={rows.rows}
      total={rows.total}
      title={here}
      holds="The files"
      within="bar"
      folds
      parts={<Crumbs above={above} name={here} onNavigate={onNavigate} />}
      intro={<About where={where} folder={list.folder} />}
      nouns={nounsOf(list, place.library)}
      icon={Folder}
      state={state}
      onState={onState}
      rowOf={rows.rowOf}
      open={open.id}
      searchLabel={searchLabel(look, where.name, only)}
      tools={
        <>
          <LookSwitch look={look} place={place} name={where.name} only={only} onLook={(to) => onNavigate(withLook(currentPath, to), { replace: true })} />
          {ofFiles && <AttributeTermButton kind="resource" filters={state.filters} onFilters={(filters) => onState({ ...state, page: 1, filters })} nouns={["file", "files"]} total={list.total} />}
        </>
      }
      action={mayUpload(where) || !where.libraries ? <Adding soon={soon(where.libraries)} where={where} phone={phone} onUpload={() => onUpload(false)} onFolder={() => onWindow("folder")} /> : undefined}
      more={placeActions({ where, phone, links, onWindow, onUpload: () => onUpload(true), onRights: rights })}
      selection={rows.selection}
      notes={
        <>
          <UploadNote upload={upload} />
          {rows.left}
          <RemovedFilters removed={list.removed} onHide={() => onState(state)} />
          {list.shows === "libraries" && <LookedFor words={words} onLook={again} />}
        </>
      }
      emptyTitle={title}
      empty={text}
    />
  );
}

/** Opens the upload that the page around the browser asked for. */
function AskedFor({ onStart }: { onStart: () => void }) {
  const start = useLatest(onStart);
  useEffect(() => start.current(), [start]);
  return null;
}

function LookedFor({ words, onLook }: { words: string[]; onLook: (word: string) => void }) {
  if (words.length === 0) return null;
  return <p className="flex flex-wrap items-center gap-x-3 text-muted-foreground">Search: {words.map((w) => <Button key={w} type="button" variant="link" className="px-0" onClick={() => onLook(w)}>{w}</Button>)}</p>;
}
