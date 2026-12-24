import { useState, type DragEvent } from "react";
import {
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ChevronDown,
  FolderPlus,
  Info,
  LayoutGrid,
  List,
  PanelRight,
  Search,
  Upload,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { ViewMode } from "@/components/listView";
import { cn } from "@/lib/utils";
import { groupHead, ownFolderReadOnly, UPLOADS_OFF, type ResourceRoot } from "../scopes";

/** What a breadcrumb segment does with something dropped on it. */
export interface CrumbDrop {
  accepts: (e: DragEvent) => boolean;
  onDrop: (path: string, e: DragEvent) => void;
}

const iconButton =
  "grid size-control place-items-center md:h-7 md:w-auto md:min-w-7 rounded-md px-1.5 text-muted-foreground hover:bg-accent hover:text-foreground disabled:pointer-events-none disabled:opacity-35";

/**
 * The bar across the top of the file manager (#1872): Back, Forward and Up, the
 * location as a clickable path that is also a drop target, the search, the view
 * toggles, and New folder and Upload.
 */
export function PathBar({
  root,
  path,
  query,
  within,
  onWithin,
  canBack,
  canForward,
  onBack,
  onForward,
  onOpen,
  onQuery,
  viewMode,
  onViewMode,
  preview,
  onPreview,
  canWrite,
  onNewFolder,
  onUpload,
  onUploadMany,
  onUploadShare,
  onUploadLink,
  onUploadLinks,
  openLinks,
  drop,
  confined,
}: {
  root: ResourceRoot;
  path: string;
  query: string;
  /** Whether the search stays in the open folder (#2293); off, it spans every library. */
  within: boolean;
  /** Absent when the search cannot leave the folder (#2996). */
  onWithin?: (within: boolean) => void;
  canBack: boolean;
  canForward: boolean;
  onBack: () => void;
  onForward: () => void;
  onOpen: (path: string) => void;
  onQuery: (q: string) => void;
  viewMode: ViewMode;
  onViewMode: (mode: ViewMode) => void;
  preview: boolean;
  onPreview: () => void;
  canWrite: boolean;
  onNewFolder: () => void;
  onUpload: () => void;
  onUploadMany: () => void;
  /** Uploads to the caller's own folder and shares the file; absent when they cannot share (#2258). */
  onUploadShare?: () => void;
  /** Opens New upload link for the folder in view (#2844). */
  onUploadLink?: () => void;
  /** Opens the caller's open upload links. */
  onUploadLinks?: () => void;
  /** How many upload links the caller has open. */
  openLinks?: number;
  drop: CrumbDrop;
  /** Kept to one folder (#2996): no library group in the path, and the search never leaves it. */
  confined?: boolean;
}) {
  const parts = path ? path.split("/") : [];
  const up = parts.length > 0 ? parts.slice(0, -1).join("/") : null;
  return (
    <div className="col-span-full flex flex-wrap items-center gap-2 border-b bg-card px-2.5 py-2 sm:flex-nowrap">
      <div className="flex gap-0.5">
        <button type="button" className={iconButton} onClick={onBack} disabled={!canBack} aria-label="Back" title="Back">
          <ArrowLeft className="size-4" />
        </button>
        <button
          type="button"
          className={iconButton}
          onClick={onForward}
          disabled={!canForward}
          aria-label="Forward"
          title="Forward"
        >
          <ArrowRight className="size-4" />
        </button>
        <button
          type="button"
          className={iconButton}
          onClick={() => up !== null && onOpen(up)}
          disabled={up === null || query !== ""}
          aria-label="Enclosing folder"
          title="Enclosing folder"
        >
          <ArrowUp className="size-4" />
        </button>
      </div>
      <nav
        aria-label="Location"
        data-testid="path-bar"
        className="order-last flex h-[30px] w-full min-w-0 items-center gap-0.5 overflow-hidden rounded-md border bg-muted/50 px-1.5 whitespace-nowrap sm:order-none sm:w-auto sm:flex-1"
      >
        <GroupHead root={root} confined={confined} />
        <Crumb label={root.label} path="" onOpen={onOpen} drop={drop} muted />
        {parts.map((seg, i) => {
          const at = parts.slice(0, i + 1).join("/");
          return (
            <span key={at} className="flex min-w-0 items-center gap-0.5">
              <span className="text-muted-foreground">/</span>
              <Crumb label={seg} path={at} onOpen={onOpen} drop={drop} />
            </span>
          );
        })}
        {query && (
          <>
            <span className="text-muted-foreground">/</span>
            <span className="truncate px-1 text-muted-foreground">Search: &ldquo;{query}&rdquo;</span>
          </>
        )}
      </nav>
      <SearchBox query={query} onQuery={onQuery} within={within} onWithin={withinToggle(confined, onWithin)} />
      <ViewToggles viewMode={viewMode} onViewMode={onViewMode} preview={preview} onPreview={onPreview} />
      {ownFolderReadOnly(root, canWrite) && (
        <span
          role="note"
          data-testid="resources-uploads-off-note"
          className="inline-flex max-w-md items-center gap-1.5 rounded-md border px-2.5 py-1 text-xs text-muted-foreground"
        >
          <Info className="size-3.5 shrink-0" aria-hidden="true" />
          {UPLOADS_OFF}
        </span>
      )}
      {canWrite && (
        <>
          <Button variant="outline" size="sm" className="hidden sm:inline-flex" onClick={onNewFolder}>
            <FolderPlus />
            New folder
          </Button>
          <UploadMenu
            onUpload={onUpload}
            onUploadMany={onUploadMany}
            onUploadShare={onUploadShare}
            onUploadLink={onUploadLink}
            onUploadLinks={onUploadLinks}
            openLinks={openLinks}
          />
        </>
      )}
    </div>
  );
}

/**
 * SearchBox is the search, and beside it while there is one the choice to
 * keep it in the open folder (#2293); off, it spans every folder the caller
 * can open.
 */
/** GroupHead names the group a library sits in; a confined browser names none (#2996). */
function GroupHead({ root, confined }: { root: ResourceRoot; confined?: boolean }) {
  if (confined || !groupHead(root)) return null;
  return (
    <>
      <span className="px-1 text-muted-foreground">{groupHead(root).slice(1)}</span>
      <span className="text-muted-foreground">/</span>
    </>
  );
}

/** withinToggle is the search's This folder only switch, absent when the search cannot leave the folder. */
function withinToggle(confined: boolean | undefined, onWithin?: (within: boolean) => void) {
  return confined ? undefined : onWithin;
}

function SearchBox({
  query,
  onQuery,
  within,
  onWithin,
}: {
  query: string;
  onQuery: (q: string) => void;
  within: boolean;
  /** Absent when the search cannot leave the folder (#2996). */
  onWithin?: (within: boolean) => void;
}) {
  return (
    <>
      <label className="relative w-36 sm:w-56">
        <Search className="pointer-events-none absolute top-2 left-2 size-3.5 text-muted-foreground" />
        <input
          type="search"
          value={query}
          onChange={(e) => onQuery(e.target.value)}
          placeholder="Search"
          aria-label="Search"
          className="h-[30px] w-full rounded-md border bg-muted/50 pr-2 pl-7 text-sm outline-none focus:ring-2 focus:ring-ring"
        />
      </label>
      {onWithin && (query !== "" || within) && (
        <label className="flex items-center gap-1.5 text-xs whitespace-nowrap text-muted-foreground">
          <input type="checkbox" checked={within} onChange={(e) => onWithin(e.target.checked)} data-testid="search-within" />
          This folder only
        </label>
      )}
    </>
  );
}

function ViewToggles({
  viewMode,
  onViewMode,
  preview,
  onPreview,
}: {
  viewMode: ViewMode;
  onViewMode: (mode: ViewMode) => void;
  preview: boolean;
  onPreview: () => void;
}) {
  const on = "border bg-muted text-foreground";
  return (
    <div className="flex gap-0.5">
      <button
        type="button"
        className={cn(iconButton, viewMode === "table" && on)}
        onClick={() => onViewMode("table")}
        aria-label="List view"
        aria-pressed={viewMode === "table"}
        title="List"
      >
        <List className="size-4" />
      </button>
      <button
        type="button"
        className={cn(iconButton, viewMode === "grid" && on)}
        onClick={() => onViewMode("grid")}
        aria-label="Tile view"
        aria-pressed={viewMode === "grid"}
        title="Tiles"
      >
        <LayoutGrid className="size-4" />
      </button>
      <button
        type="button"
        className={cn(iconButton, "hidden xl:grid", preview && on)}
        onClick={onPreview}
        aria-label="Toggle preview pane"
        aria-pressed={preview}
        title="Preview pane"
      >
        <PanelRight className="size-4" />
      </button>
    </div>
  );
}

function UploadMenu({
  onUpload,
  onUploadMany,
  onUploadShare,
  onUploadLink,
  onUploadLinks,
  openLinks,
}: {
  onUpload: () => void;
  onUploadMany: () => void;
  onUploadShare?: () => void;
  onUploadLink?: () => void;
  onUploadLinks?: () => void;
  openLinks?: number;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="sm">
          <Upload />
          Upload
          <ChevronDown className="opacity-70" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={onUpload}>A file...</DropdownMenuItem>
        <DropdownMenuItem onSelect={onUploadMany}>Many files or a folder...</DropdownMenuItem>
        {onUploadShare && <DropdownMenuItem onSelect={onUploadShare}>Upload and share...</DropdownMenuItem>}
        {(onUploadLink || onUploadLinks) && <DropdownMenuSeparator />}
        {onUploadLink && <DropdownMenuItem onSelect={onUploadLink}>Upload link...</DropdownMenuItem>}
        {onUploadLinks && (
          <DropdownMenuItem onSelect={onUploadLinks} className="justify-between">
            <span>Upload links</span>
            {openLinks ? <span className="text-xs text-muted-foreground">{openLinks} open</span> : null}
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** One segment of the location: opens its folder, and takes a drop. */
function Crumb({
  label,
  path,
  onOpen,
  drop,
  muted,
}: {
  label: string;
  path: string;
  onOpen: (path: string) => void;
  drop: CrumbDrop;
  muted?: boolean;
}) {
  const [over, setOver] = useState(false);
  return (
    <button
      type="button"
      data-testid={`crumb-${path || "root"}`}
      className={cn(
        "truncate rounded px-1.5 py-0.5 hover:bg-accent",
        muted ? "text-muted-foreground" : "text-foreground",
        over && "bg-primary/20",
      )}
      onClick={() => onOpen(path)}
      onDragOver={(e) => {
        if (!drop.accepts(e)) return;
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={(e) => {
        setOver(false);
        if (!drop.accepts(e)) return;
        e.preventDefault();
        drop.onDrop(path, e);
      }}
    >
      {label}
    </button>
  );
}
