import { Loader2 } from "lucide-react";
import { useFacets } from "@/api/resources/hooks";
import type { Folder } from "@/api/resources/types";
import { ListedAttributes } from "@/components/attributes/ListedAttributes";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { type Download, useDownload } from "@/components/download/useDownload";
import { InfiniteFooter } from "@/components/InfiniteFooter";
import { cn } from "@/lib/utils";
import { displayPath, folderItemID } from "../scopes";
import { downloadResource } from "./actions";
import { LoadFailed } from "@/components/patterns/LoadFailed";
import { EmptyFolder, SearchNote, SelectionBar, StatusLine } from "./Chrome";
import { FmDialogs } from "./FmDialogs";
import { FolderTree } from "./FolderTree";
import { Listing } from "./Listing";
import { nextSort } from "./model";
import { ContextMenu, Toast } from "./Overlays";
import { PathBar } from "./PathBar";
import { PreviewPane } from "./PreviewPane";
import { SharedWithMe } from "./SharedWithMe";
import { savedName } from "../shared";
import { useZipDownload, type ZipControls } from "./useZipDownload";
import { contextItems, projectItems, useFileManager, type FileManagerProps } from "./useFileManager";

type FM = ReturnType<typeof useFileManager>;

const NO_FOLDERS: Folder[] = [];
const STAY = () => undefined;

/**
 * useDialogFolders is every folder of the library in view a dialog offers (a
 * destination, a folder to upload into), the ones a grantee may write when
 * they write only by grant. The whole tree is read while a dialog is open,
 * not for every folder the page shows (#2837).
 */
function useDialogFolders(fm: FM): Folder[] {
  const tree = useFacets(fm.root.params, fm.dialog !== null && !fm.root.shared);
  const all = tree.data?.folders ?? NO_FOLDERS;
  return fm.grantOnly ? all.filter((f) => fm.granted(fm.root, f.path)) : all;
}

/** listedItems is the files and folders in view, as the items their attributes are asked by. */
function listedItems(fm: FM): { files: string[]; folders: string[] } {
  if (fm.root.shared && !fm.data.flat) return { files: [], folders: [] };
  return {
    files: fm.data.entries.flatMap((e) => (e.kind === "file" ? [e.resource.id] : [])),
    folders: fm.data.entries.flatMap((e) => (e.kind === "folder" ? [folderItemID(fm.root, e.path)] : [])),
  };
}

/**
 * The Resources page as a file manager (#1872): a folder tree on the left, one
 * listing of the folder in view, a preview pane on the right, and the
 * selection, drag, context-menu and keyboard model every file manager shares.
 * It follows the approved POC (build/1872/poc.html).
 */
export function FileManager(props: FileManagerProps) {
  const fm = useFileManager(props);
  const download = useDownload();
  const zip = useZipDownload(fm.root, fm.path, fm.picked, download, fm.show);
  const dialogFolders = useDialogFolders(fm);
  const { files, folders } = listedItems(fm);
  const onNavigate = props.onNavigate ?? STAY;
  return (
    <div
      data-testid="file-manager"
      className={cn(
        props.filtersAbove ? "h-[calc(100dvh-13.75rem)]" : "h-[calc(100dvh-11rem)]",
        "grid min-h-[520px] grid-cols-1 grid-rows-[auto_auto_minmax(0,1fr)_auto] overflow-hidden rounded-[10px] border bg-card text-sm",
        fm.confined
          ? "min-[761px]:grid-rows-[auto_minmax(0,1fr)_auto]"
          : "min-[761px]:grid-cols-[210px_minmax(0,1fr)] min-[761px]:grid-rows-[auto_minmax(0,1fr)_auto]",
        gridColumns(fm.confined, fm.prefs.preview),
      )}
    >
      <Bar fm={fm} />
      {!fm.confined && (
      <aside
        aria-label="Folders"
        className="flex max-h-[200px] min-h-0 flex-col overflow-hidden border-b min-[761px]:max-h-none min-[761px]:border-r min-[761px]:border-b-0"
      >
        <FolderTree
          roots={fm.roots}
          people={fm.admin}
          externalFiles={fm.externalLevel !== "none"}
          projects={fm.projectRoots}
          ownIDs={ownIDs(fm.user)}
          current={{ root: fm.root.key, path: fm.path, searching: fm.data.flat }}
          onOpen={(r, p) => fm.loc.go(r.key, p)}
          drop={{ accepts: (r, e) => fm.accepts(r, e), onDrop: fm.dropOn }}
        />
      </aside>
      )}
      <ListedAttributes kind="resource" ids={files} also={{ kind: "resource_folder", ids: folders }} onNavigate={onNavigate}>
        <Main fm={fm} zip={zip} />
      </ListedAttributes>
      <Pane fm={fm} download={download} zip={zip} onNavigate={onNavigate} />
      <StatusLine
        folders={fm.data.entries.filter((e) => e.kind === "folder").length}
        files={fm.data.fileTotal}
        picked={fm.picked}
      />
      {fm.menu && <ContextMenu x={fm.menu.x} y={fm.menu.y} items={contextItems(fm)} onClose={() => fm.setMenu(null)} />}
      <Toast toast={fm.toast} onDismiss={fm.dismiss} />
      <DownloadStatus download={download} />
      <FmDialogs
        dialog={fm.dialog}
        root={fm.root}
        path={fm.path}
        folders={dialogFolders}
        admin={fm.admin}
        personaNames={fm.personaNames}
        actions={fm.actions}
        moveLibraries={fm.moveLibraries}
        canFile={fm.canFile}
        onClose={() => fm.setDialog(null)}
        onShare={(id) => fm.setDialog({ kind: "share", resourceId: id })}
        onNewLink={fm.canWrite ? () => fm.uploadLink() : undefined}
        onDone={(message) => {
          fm.setDialog(null);
          fm.selection.clear();
          if (message) fm.show(message);
        }}
      />
    </div>
  );
}

/** ownIDs is what the signed-in person's own library may be kept under. */
const ownIDs = (user: FM["user"]) => [user?.user_id, user?.email].filter((id): id is string => !!id);

/** gridColumns lays out the tree, the listing and the preview; a confined browser has no tree. */
function gridColumns(confined: boolean, preview: boolean): string {
  if (confined) return preview ? "xl:grid-cols-[minmax(0,1fr)_280px]" : "";
  return preview ? "xl:grid-cols-[240px_minmax(0,1fr)_280px]" : "xl:grid-cols-[240px_minmax(0,1fr)]";
}

function Bar({ fm }: { fm: FM }) {
  return (
    <PathBar
      confined={fm.confined}
      root={fm.root}
      path={fm.path}
      query={fm.loc.searchInput}
      within={fm.loc.within}
      onWithin={fm.loc.setWithin}
      canBack={fm.loc.canBack}
      canForward={fm.loc.canForward}
      onBack={fm.loc.back}
      onForward={fm.loc.forward}
      onOpen={(p) => fm.loc.go(fm.root.key, p)}
      onQuery={fm.loc.setSearchInput}
      viewMode={fm.prefs.viewMode}
      onViewMode={fm.prefs.setViewMode}
      preview={fm.prefs.preview}
      onPreview={fm.prefs.togglePreview}
      canWrite={fm.canWrite}
      onNewFolder={fm.startNewFolder}
      onUpload={() => fm.upload(false)}
      onUploadMany={() => fm.upload(true)}
      onUploadShare={fm.canShare ? fm.uploadAndShare : undefined}
      onUploadLink={() => fm.uploadLink()}
      onUploadLinks={fm.openLinks}
      openLinks={fm.openLinkCount}
      drop={{ accepts: (e) => fm.accepts(fm.root, e), onDrop: (p, e) => fm.dropOn(fm.root, p, e) }}
    />
  );
}

/** The listing column: the selection bar, the search note, and the rows. */
function Main({ fm, zip }: { fm: FM; zip: ZipControls }) {
  const flat = fm.data.flat
    ? {
        query: fm.loc.query,
        within: fm.loc.within,
        tag: fm.loc.tag,
        label: fm.root.label,
        where: displayPath(fm.root, fm.path),
      }
    : null;
  const files = (e: React.DragEvent) => e.dataTransfer.types.includes("Files") && fm.canWrite;
  return (
    <section className="relative flex min-h-0 min-w-0 flex-col">
      {fm.grantOnly && fm.granted(fm.root, fm.path) && (
        <div className="flex items-center gap-2 border-b px-3 py-1.5 text-xs" data-testid="grant-marker">
          <span className="rounded-full border border-emerald-600/60 bg-emerald-500/10 px-2 py-0.5 font-medium text-emerald-700 dark:text-emerald-300">
            You can edit
          </span>
          <span className="text-muted-foreground">An administrator lets you write this folder and everything inside it.</span>
        </div>
      )}
      <SelectionBar
        count={fm.selection.keys.length}
        zip={fm.root.shared ? undefined : zip}
        canAct={fm.canAct}
        canMove={fm.canMove}
        onMove={() => fm.act("move")}
        onTag={() => fm.act("tag")}
        onDelete={() => fm.act("delete")}
        onClear={fm.selection.clear}
        onProject={projectItems(fm)[0]?.run}
      />
      {flat && <SearchNote {...flat} onClearTag={() => fm.loc.setTag("")} />}
      <div
        data-listing
        tabIndex={-1}
        className="relative min-h-0 flex-1 overflow-auto outline-none"
        onKeyDown={fm.onKey}
        onClick={(e) => e.target === e.currentTarget && fm.selection.clear()}
        onContextMenu={(e) => fm.handlers.onContextMenu(null, e)}
        onDragOver={(e) => files(e) && e.preventDefault()}
        onDrop={(e) => {
          if (!files(e)) return;
          e.preventDefault();
          fm.dropOn(fm.root, fm.path, e);
        }}
      >
        <Body fm={fm} flat={flat} />
      </div>
    </section>
  );
}

function Body({ fm, flat }: { fm: FM; flat: { query: string; within: boolean; tag: string } | null }) {
  // A search of every library lists its hits here too (#2293).
  if (fm.root.shared && !(flat?.query && !flat.within)) {
    return <SharedWithMe onOpen={fm.openFile} />;
  }
  if (fm.data.isLoading) {
    return (
      <div className="flex items-center justify-center py-12 text-muted-foreground">
        <Loader2 className="mr-2 size-5 animate-spin" />
        Loading...
      </div>
    );
  }
  if (fm.data.failed) return <FolderFailed searched={flat !== null} onRetry={fm.data.retry} />;
  if (fm.data.entries.length === 0 && fm.edit === null) {
    return (
      <EmptyFolder root={fm.root} path={fm.path} flat={flat} canWrite={fm.canWrite} onUpload={() => fm.upload(true)} />
    );
  }
  return (
    <>
      <Listing
        entries={fm.data.entries}
        viewMode={fm.prefs.viewMode}
        flat={fm.data.flat}
        root={fm.root}
        rootOf={fm.rootOf}
        admin={fm.admin}
        selection={fm.selection}
        sort={fm.loc.sort}
        onSort={(c) => fm.loc.setSort(nextSort(c, fm.loc.sort))}
        edit={fm.edit}
        handlers={fm.handlers}
      />
      <InfiniteFooter
        hasMore={fm.data.hasNextPage}
        isLoadingMore={fm.data.isFetchingNextPage}
        onLoadMore={fm.data.fetchNextPage}
      />
    </>
  );
}

function FolderFailed({ searched, onRetry }: { searched: boolean; onRetry: () => void }) {
  return (
    <LoadFailed
      className="m-4"
      title={searched ? "The search could not be run" : "This folder could not be loaded"}
      onRetry={onRetry}
    >
      {searched ? "Try again in a moment." : "Its files are not lost. Try again in a moment."}
    </LoadFailed>
  );
}

function Pane({ fm, download, zip, onNavigate }: { fm: FM; download: Download; zip: ZipControls; onNavigate: (path: string) => void }) {
  const first = fm.picked[0];
  // The files shared with the caller open at their own page; there is no
  // folder to summarize beside them.
  if (fm.root.shared) {
    return (
      <aside aria-label="Preview" data-testid="preview-pane" className={cn("hidden min-h-0 flex-col border-l p-4 text-xs text-muted-foreground", fm.prefs.preview && "xl:flex")}>
        Open a file to see it.
      </aside>
    );
  }
  return (
    <aside
      aria-label="Preview"
      data-testid="preview-pane"
      className={cn("hidden min-h-0 flex-col overflow-auto border-l", fm.prefs.preview && "xl:flex")}
    >
      <PreviewPane
        picked={fm.picked}
        root={fm.root}
        path={fm.path}
        here={fm.data.here}
        canWrite={fm.canAct}
        download={download}
        actions={{
          onOpen: fm.openEntry,
          onDownload: (r) => void download.run(savedName(r), downloadResource(r), r.id),
          onCopyURI: fm.copyURI,
          onCopyLink: fm.copyLink,
          onRename: () => first && fm.startRename(first.key),
          onMove: () => fm.act("move"),
          onTag: () => fm.act("tag"),
          onDelete: () => fm.act("delete"),
          onTagFilter: fm.loc.setTag,
          zip,
          onNavigate,
        }}
      />
    </aside>
  );
}
