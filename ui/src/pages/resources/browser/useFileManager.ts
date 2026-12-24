import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent, type MouseEvent } from "react";
import { useExternalFolders, usePeople } from "@/api/resources/hooks";
import { useMyFolderGrants } from "@/api/resources/folderGrants";
import { fetchDownloadLink, useUploadLinks, type DownloadExpiry } from "@/api/resources/links";
import type { ViewMode } from "@/components/listView";
import { useAuthStore, type UserProfile } from "@/stores/auth";
import { useProjects } from "@/api/portal/hooks/projects";
import { useIsMobile } from "@/hooks/useIsMobile";
import type { Resource } from "@/api/resources/types";
import {
  canWriteScope,
  isPlatformAdmin,
  EXTERNAL_PREFIX,
  externalFilesLevel,
  externalRoot,
  projectRoot,
  rootOfResource,
  rootsFor,
  type ResourceRoot,
} from "../scopes";
import { fromDrop } from "../bulk/collect";
import type { SourceFile } from "../bulk/plan";
import { isUnder, parentPath } from "../parts/tree";
import type { FmDialog } from "./FmDialogs";
import type { NameEdit, RowHandlers } from "./Listing";
import { freshFolderName, type Entry } from "./model";
import { useToast, type MenuItem } from "./Overlays";
import { useActions } from "./useActions";
import { useFmSelection } from "./useFmSelection";
import { useFolderData } from "./useFolderData";
import { useUnlinked } from "./useUnlinked";
import { useLocationState } from "./useLocationState";
import { listingKey } from "./keyboard";

/** The drag type a row carries: the keys of the rows being dragged. */
const DRAG_ROWS = "application/x-mcp-entries";

const PREVIEW_STORAGE_KEY = "resources.previewPane";

/**
 * Where the file manager keeps its layout. A key of its own, not the card
 * grid's: a file manager opens as a list (#1872), and a reader who chose tiles
 * for the old page chose them for a different page.
 */
const VIEW_STORAGE_KEY = "resources.fileManagerView";

function stored(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function store(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // the choice still holds for this visit
  }
}

export interface FileManagerProps {
  admin: boolean;
  user: UserProfile | null;
  personaNames: string[];
  basePath: string;
  location: string;
  onNavigate?: (path: string, opts?: { replace?: boolean }) => void;
  /** Lists only the files and folders that are in no project (#3157). */
  unlinkedOnly?: boolean;
  /** The page has its filters in a row above, so the browser is that much shorter. */
  filtersAbove?: boolean;
  /** The folder the browser opens on when the address names none (#2989). */
  defaultRoot?: string;
  /** Where a file opens, when not under basePath: a project's tab opens files on the Resources page. */
  filePath?: (id: string) => string;
  /** Kept to defaultRoot (#2996): no folder tree, and the path bar and search stop at it. */
  confined?: boolean;
}

/** True when the caller uploaded this file, which lets them change it anywhere. */
function ownFile(e: Entry, user: UserProfile | null): boolean {
  if (e.kind !== "file" || !user) return false;
  return e.resource.uploader_sub === user.user_id || e.resource.uploader_email === user.email;
}

/** The view preferences a reader keeps between visits: tiles or rows, and the pane. */
function useViewPrefs() {
  const [viewMode, setViewMode] = useState<ViewMode>(() => (stored(VIEW_STORAGE_KEY) === "grid" ? "grid" : "table"));
  const [preview, setPreview] = useState(() => stored(PREVIEW_STORAGE_KEY) !== "off");
  return {
    viewMode,
    setViewMode: (m: ViewMode) => {
      setViewMode(m);
      store(VIEW_STORAGE_KEY, m);
    },
    preview,
    togglePreview: () => {
      setPreview(!preview);
      store(PREVIEW_STORAGE_KEY, preview ? "off" : "on");
    },
  };
}

/**
 * useFileManager is the Resources file manager's state (#1872): where it is
 * standing, what that folder holds, what is selected, and every write, reached
 * through the handlers the layout hands its parts.
 */
export function useFileManager(props: FileManagerProps) {
  const base = useCore(props);
  const editing = useEditing(base);
  const drag = useDragDrop(base);
  return { ...base, ...editing, ...drag, onKey: keyHandler(base, editing.startRename) };
}

/** fileAddress is where a file opens: the host's choice, else beneath its section. */
function fileAddress({ filePath, basePath }: FileManagerProps): (id: string) => string {
  return filePath ?? ((id: string) => `${basePath}/${id}`);
}

/**
 * useProjectRoots is the folder of each project the reader is on (#2989),
 * and whether they add to one: a project's Leads and Members do, a Viewer
 * reads it. The server decides each write by the same roles.
 */
function useProjectRoots() {
  const list = useProjects("active").data?.projects;
  const projectRoots = useMemo(() => (list ?? []).map((p) => projectRoot(p.id, p.name)), [list]);
  const writesProject = useCallback(
    (r: ResourceRoot) => !!r.project && (list ?? []).some((p) => p.id === r.target.scope_id && (p.role === "lead" || p.role === "member")),
    [list],
  );
  return { projectRoots, writesProject };
}

/** Where the page stands, what it holds, and the state its controls share. */
function useCore(props: FileManagerProps) {
  const { admin, user, personaNames, basePath, location, onNavigate, defaultRoot } = props;
  const fileAt = fileAddress(props);
  const roots = useMemo(() => rootsFor(user, personaNames), [user, personaNames]);
  // The address may carry the folder key encoded (person%3A...), as a pasted
  // link does.
  const place = safeDecode(location);
  const people = usePeople(admin && place.includes("/lib/person:"));
  const emailOf = useCallback(
    (id: string) => people.data?.people.find((p) => p.scope_id === id)?.email ?? "",
    [people.data],
  );
  const externalLevel = externalFilesLevel(user);
  const external = useExternalFolders(externalLevel !== "none" && place.includes("/lib/" + EXTERNAL_PREFIX));
  const externalOf = useCallback(
    (id: string) => {
      const f = external.data?.folders.find((x) => x.scope_id === id);
      return f ? externalRoot(f) : undefined;
    },
    [external.data],
  );
  const { projectRoots, writesProject } = useProjectRoots();
  // Every folder an address or a search hit can name, projects included.
  const known = useMemo(() => [...roots, ...projectRoots], [roots, projectRoots]);
  const loc = useLocationState({ basePath, location, onNavigate, defaultRoot, confined: props.confined }, known, emailOf, externalOf);
  const { root, path } = loc;
  const held = useFolderData(root, path, { query: loc.query, within: loc.within, tag: loc.tag }, loc.sort);
  const data = useUnlinked(held, root, !!props.unlinkedOnly);
  // Where a hit is filed: a search spans every library, so a file's own
  // library, not the one in view (#2293).
  const rootOf = useCallback(
    (r: Resource) => rootOfResource(r, user, known, emailOf, externalOf),
    [user, known, emailOf, externalOf],
  );
  const selection = useFmSelection();
  const { toast, show, dismiss } = useToast();
  const [dialog, setDialog] = useState<FmDialog>(null);
  const confirmMove = useCallback((folder: string, to: string) => setDialog({ kind: "moveFolder", folder, to }), []);
  const actions = useActions(root, data.entries, show, confirmMove);
  const prefs = useViewPrefs();
  const [edit, setEdit] = useState<NameEdit | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; key: string | null } | null>(null);
  const pending = useRef<string[] | null>(null);

  // External files at manage writes an external person's folder (#2290).
  const writable = useCallback(
    (r: ResourceRoot) =>
      !r.shared && (writesProject(r) || canWriteScope(user, r.target) || (!!r.external && externalLevel === "manage")),
    [user, externalLevel, writesProject],
  );
  // A write grant on a Global folder writes it and everything beneath it
  // (#2684); the grant's own folder is written from the folder holding it.
  const grants = useMyFolderGrants(!!user && !isPlatformAdmin(user));
  const granted = useCallback(
    (r: ResourceRoot, p: string) => r.key === "global" && (grants.data ?? []).some((f) => isUnder(p, f)),
    [grants.data],
  );
  const canWrite = writable(root) || granted(root, path);
  const canFile = useCallback((r: ResourceRoot, p: string) => writable(r) || granted(r, p), [writable, granted]);
  // The libraries a folder moves to (#3570): the one in view, then each other
  // one the caller writes, Global for a grantee included.
  const moveLibraries = useMemo(
    () => [root, ...known.filter((r) => r.key !== root.key && (writable(r) || (r.key === "global" && (grants.data ?? []).length > 0)))],
    [root, known, writable, grants.data],
  );
  // A grantee who writes only by grant moves into the folders their grants
  // cover, and nowhere else in Global.
  const grantOnly = !writable(root) && root.key === "global";
  const picked = useMemo(() => data.entries.filter((e) => selection.has(e.key)), [data.entries, selection]);
  // A search hit is acted on as a file of its own library (#2293).
  const canAct =
    picked.length === 0
      ? canWrite
      : picked.every(
          (e) =>
            ownFile(e, user) ||
            (e.kind === "file" ? writable(rootOf(e.resource)) || granted(rootOf(e.resource), e.resource.path) : canWrite),
        );
  // A move names a folder of the library in view, so it carries only that
  // library's files.
  const canMove = canAct && picked.every((e) => e.kind !== "file" || rootOf(e.resource).key === root.key);

  // A new place starts with nothing selected, except the row a "Show in
  // folder" or a create asked to land on.
  useEffect(() => {
    selection.only(pending.current ?? []);
    pending.current = null;
    setEdit(null);
    // The row that had the keyboard is gone; the listing takes it, so the
    // keys keep working in the folder just opened (Backspace goes up).
    const listing = document.querySelector<HTMLElement>("[data-listing]");
    const active = document.activeElement;
    if (listing && (active === document.body || listing.contains(active))) listing.focus();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [root.key, path, loc.query, loc.tag]);

  const openEntry = useCallback(
    (e: Entry) => {
      if (e.kind === "folder") return loc.go(root.key, e.path);
      onNavigate?.(loc.address, { replace: true });
      onNavigate?.(fileAt(e.resource.id));
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [loc, root.key, onNavigate, basePath],
  );

  // A file shared with the caller opens at its own page, as any file does.
  const openFile = useCallback(
    (id: string) => {
      onNavigate?.(loc.address, { replace: true });
      onNavigate?.(fileAt(id));
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [loc, onNavigate, basePath],
  );

  // A dialog already open keeps its selection: a second Delete while the
  // first is still counting would otherwise start a second count (#1887).
  const act = (kind: "move" | "tag" | "delete") => {
    if (selection.keys.length === 0 || (kind === "move" && !canMove)) return;
    const picked = actions.pick(selection.keys);
    const [folder] = picked.folders;
    const alone = kind === "move" && picked.files.length === 0 && picked.folders.length === 1 && folder !== undefined;
    setDialog((open) => open ?? (alone ? { kind: "moveFolder", folder } : { kind, picked }));
  };

  const upload = (many: boolean, folder = path, files?: SourceFile[], target: ResourceRoot = root) =>
    setDialog({ kind: many ? "uploadMany" : "upload", folder, files, root: target });
  // Upload and share puts one file in the caller's own folder and opens the
  // share dialog on it (#2258): the folder in view when it is theirs.
  const own = roots.find((r) => r.key === "user") ?? root;
  const uploadAndShare = () =>
    setDialog({ kind: "upload", folder: root.key === own.key ? path : "", root: own, share: true });
  const canShare = useAuthStore((s) => s.canShare()) && canWriteScope(user, own.target);

  const copyURI = (r: Resource) => {
    void navigator.clipboard?.writeText(r.uri).catch(() => undefined);
    show(`Copied ${r.uri}`);
  };

  const links = useLinks(root, path, setDialog, show);

  return {
    confined: !!props.confined,
    admin,
    user,
    personaNames,
    externalLevel,
    roots,
    projectRoots,
    loc,
    root,
    path,
    data,
    selection,
    actions,
    prefs,
    toast,
    show,
    dismiss,
    edit,
    setEdit,
    menu,
    setMenu,
    dialog,
    setDialog,
    pending,
    canWrite,
    canAct,
    canMove,
    canFile,
    moveLibraries,
    granted,
    grantOnly,
    rootOf,
    picked,
    openEntry,
    openFile,
    act,
    upload,
    uploadAndShare,
    canShare,
    copyURI,
    ...links,
  };
}

/**
 * Links to and from the library: Copy link, a download link anybody holding it
 * fetches the file by, a single download or for six hours (#2847); and upload
 * links for a service, one for the folder in view and the caller's open ones
 * (#2844).
 */
function useLinks(root: ResourceRoot, path: string, setDialog: (d: FmDialog) => void, show: (message: string) => void) {
  const open = useUploadLinks();
  const copyLink = (r: Resource, expires: DownloadExpiry = "single_download") => {
    fetchDownloadLink(r.id, expires)
      .then((link) => {
        void navigator.clipboard?.writeText(link.url).catch(() => undefined);
        show(expires === "6h" ? "Copied a link that works for 6 hours" : "Copied a link for a single download");
      })
      .catch((err: Error) => show(`The link couldn't be made: ${err.message}`));
  };
  return {
    copyLink,
    uploadLink: (folder = path) => setDialog({ kind: "newLink", folder, root }),
    openLinks: () => setDialog({ kind: "links" }),
    openLinkCount: open.data?.length ?? 0,
  };
}

type Base = ReturnType<typeof useCore>;

/** Inline naming: a rename (F2, the menu, the pane) and New folder. */
function useEditing(fm: Base) {
  const startRename = (key: string) => {
    const entry = fm.data.entries.find((e) => e.key === key);
    if (!entry || !fm.canAct) return;
    fm.setEdit({
      key,
      initial: entry.name,
      folder: entry.kind === "folder",
      onCancel: () => fm.setEdit(null),
      onCommit: (value) => {
        fm.setEdit(null);
        void fm.actions.rename(entry, value).then((k) => k && fm.selection.only([k]));
      },
    });
  };
  const startNewFolder = () => {
    if (fm.loc.query || fm.loc.tag) return;
    const names = fm.data.entries.filter((e) => e.kind === "folder").map((e) => e.name);
    fm.setEdit({
      key: "new",
      initial: freshFolderName(names),
      folder: true,
      onCancel: () => fm.setEdit(null),
      onCommit: (value) => {
        fm.setEdit(null);
        void fm.actions.create(fm.path, value).then((k) => k && fm.selection.only([k]));
      },
    });
  };
  return { startRename, startNewFolder };
}

/** Rows dragged onto a folder move there; files dropped from the desktop upload there. */
function useDragDrop(fm: Base) {
  const phone = useIsMobile();
  const dragKeys = useRef<string[]>([]);
  const { selection, root } = fm;

  const accepts = (target: ResourceRoot, e: DragEvent, into?: Entry) => {
    if (e.dataTransfer.types.includes(DRAG_ROWS)) {
      return target.key === root.key && fm.canMove && !(into && dragKeys.current.includes(into.key));
    }
    return (
      e.dataTransfer.types.includes("Files") &&
      (canWriteScope(fm.user, target.target) || (!!target.external && fm.externalLevel === "manage"))
    );
  };

  const dropOn = (target: ResourceRoot, to: string, e: DragEvent) => {
    if (e.dataTransfer.types.includes(DRAG_ROWS)) {
      const keys = dragKeys.current;
      dragKeys.current = [];
      selection.clear();
      void fm.actions.move(fm.actions.pick(keys), to);
      return;
    }
    void fromDrop(e.dataTransfer).then((files) => fm.upload(true, to, files, target));
  };

  const handlers: RowHandlers = {
    onClick: (entry, e) => {
      // A folder opens on click; a file is selected and previewed, and opens
      // on double-click or Enter. Resources is the stated exception to the
      // portal's row-click rule (#1872). On a phone there is no preview pane
      // and no double-click, so a tap opens a file, as it opens a folder, and
      // the row's checkbox selects; once something is selected a tap adds to
      // the selection, as a phone's own file manager does (#2463).
      const mod = e.shiftKey || e.metaKey || e.ctrlKey;
      if (entry.kind === "folder" && !mod) return fm.loc.go(root.key, entry.path);
      if (phone && !mod && selection.keys.length === 0) return fm.openEntry(entry);
      selection.click(entry.key, e, fm.data.entries.map((x) => x.key));
    },
    onOpen: fm.openEntry,
    onContextMenu: (key, e: MouseEvent) => {
      e.preventDefault();
      e.stopPropagation();
      if (key && !selection.has(key)) selection.only([key]);
      if (key || fm.canWrite) fm.setMenu({ x: e.clientX, y: e.clientY, key });
    },
    onDragStart: (key, e) => {
      const keys = selection.has(key) ? selection.keys : [key];
      if (!selection.has(key)) selection.only([key]);
      dragKeys.current = keys;
      e.dataTransfer.setData(DRAG_ROWS, keys.join("\n"));
      e.dataTransfer.effectAllowed = "move";
    },
    accepts: (e, entry) => accepts(root, e, entry),
    onDrop: (to, e) => dropOn(root, to, e),
    onReveal: (entry) => {
      if (entry.kind !== "file") return;
      fm.pending.current = [entry.key];
      fm.loc.go(fm.rootOf(entry.resource).key, entry.resource.path);
    },
  };
  return { accepts, dropOn, handlers };
}

/** The listing's keyboard, over the rows on screen. */
function keyHandler(fm: Base, startRename: (key: string) => void) {
  return listingKey({
    order: fm.data.entries.map((e) => e.key),
    selection: fm.selection,
    editing: fm.edit !== null,
    onOpen: (key) => {
      const e = fm.data.entries.find((x) => x.key === key);
      if (e) fm.openEntry(e);
    },
    onUp: () => {
      if (fm.path && !fm.loc.query) fm.loc.go(fm.root.key, parentPath(fm.path));
    },
    onRename: () => {
      if (fm.selection.keys.length === 1) startRename(fm.selection.keys[0]!);
    },
    onDelete: () => {
      if (fm.canAct) fm.act("delete");
    },
  });
}

/** The context menu's items on empty space: New folder and Upload here. */
function spaceItems(fm: ReturnType<typeof useFileManager>): MenuItem[] {
  if (!fm.canWrite) return [];
  return [
    { id: "new", label: "New folder", run: fm.startNewFolder },
    { id: "upload", label: "Upload here", run: () => fm.upload(true) },
    { id: "uploadLink", label: "Upload link here...", run: () => fm.uploadLink() },
  ];
}

/** The items only one row has: a file's URI, a folder's description (#2111), a Global folder's Permissions (#2684). */
function singleItems(fm: ReturnType<typeof useFileManager>, first: Entry): MenuItem[] {
  if (first.kind === "file") {
    return [
      { id: "copy", label: "Copy URI", run: () => fm.copyURI(first.resource) },
      { id: "copyLink", label: "Copy link", run: () => fm.copyLink(first.resource) },
    ];
  }
  const items: MenuItem[] = [];
  if (fm.canWrite || fm.granted(fm.root, first.path)) {
    items.push({ id: "describe", label: "Describe...", run: () => fm.setDialog({ kind: "describe", folder: first.path }) });
  }
  if (fm.root.key === "global" && isPlatformAdmin(fm.user)) {
    items.push({ id: "permissions", label: "Permissions...", run: () => fm.setDialog({ kind: "permissions", folder: first.path }) });
  }
  return items;
}

/**
 * projectItems offers Add to project for the picked files (#2989): each is
 * linked where it lives, with its own access, from any library the reader
 * can open it in. A file already in a project's folder is the project's own.
 */
export function projectItems(fm: ReturnType<typeof useFileManager>): MenuItem[] {
  const files = fm.picked.flatMap((e) => (e.kind === "file" && e.resource.scope !== "project" ? [{ id: e.resource.id, name: e.resource.display_name || e.resource.filename }] : []));
  if (files.length === 0) return [];
  return [{ id: "project", label: "Add to project...", run: () => fm.setDialog({ kind: "project", files }) }];
}

/** The context menu's items for a row, or for empty space. */
export function contextItems(fm: ReturnType<typeof useFileManager>): MenuItem[] {
  if (!fm.menu?.key) return spaceItems(fm);
  const first = fm.picked[0];
  const one = fm.picked.length === 1;
  const items: MenuItem[] = [{ id: "open", label: "Open", shortcut: "Enter", run: () => first && fm.openEntry(first) }];
  if (fm.canAct && one) items.push({ id: "rename", label: "Rename", shortcut: "F2", run: () => first && fm.startRename(first.key) });
  if (fm.canMove) items.push({ id: "move", label: "Move to...", run: () => fm.act("move") });
  if (fm.canAct) items.push({ id: "tag", label: "Tag...", run: () => fm.act("tag") });
  items.push(...projectItems(fm));
  if (one && first) items.push(...singleItems(fm, first));
  if (fm.canAct) {
    items.push({ id: "delete", label: "Delete", shortcut: "\u2318\u232B", danger: true, separated: true, run: () => fm.act("delete") });
  }
  return items;
}

function safeDecode(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}
