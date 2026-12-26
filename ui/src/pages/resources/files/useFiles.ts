import { allFilesThatMatch, useFileList, useFilePeople, useFolders, useLibraries, type FilePerson, type FilesIn, type FolderRow, type LibraryRow } from "@/api/portal/hooks/resourceList";
import { isNarrowed, type ListState, type SortDir } from "@/lib/list";
import { byName, compareNames } from "@/lib/sortByName";
import { fileItem, folderItem, libraryItem, personItem, type Item } from "./items";
import { underProjects } from "./libraries";
import { isGroup, type FilePlace, type LookIn } from "./place";

// What a place in Resources holds, as one list: the libraries, the people whose
// files stand under their names, or the folders and files of a folder. Once
// somebody looks for something, it is the files found, with the folders before them.

/** Filters of the list of people. Any other one is of files. */
const OF_PEOPLE = ["persona", "new"];

export type Shows = "libraries" | "people" | "folder" | "found";

function showsAt({ library }: FilePlace, state: ListState): Shows {
  const people = library === "outside" || library === "colleagues";
  if (people && !state.q.trim() && Object.keys(state.filters).filter((f) => state.filters[f]!.length).every((f) => OF_PEOPLE.includes(f))) return "people";
  if (isNarrowed(state)) return "found";
  return library === "" || library === "projects" ? "libraries" : "folder";
}

const amountOf = (key: string): ((f: FolderRow) => number) | null => {
  if (key === "size") return (f) => f.files;
  return key === "changed" ? (f) => Date.parse(f.newest_at ?? "") || 0 : null;
};

/** Folders come before the files in every order. By their names, unless by date or size. */
function inOrder(folders: FolderRow[], sort: { key: string; dir: SortDir } | null): FolderRow[] {
  const amount = sort && amountOf(sort.key);
  const turn = sort?.dir === "desc" ? -1 : 1;
  if (amount) return [...folders].sort((a, b) => turn * (amount(a) - amount(b)) || compareNames(a.name, b.name));
  const names = [...folders].sort(byName((f) => f.path));
  return sort?.key === "name" && turn < 0 ? names.reverse() : names;
}

/** Which files a search goes through. */
function lookedIn(place: FilePlace, look: LookIn): { library?: string; path?: string } {
  if (look === "all") return {};
  return look === "folder" ? place : { library: place.library };
}

const topRows = (libraries: LibraryRow[]): LibraryRow[] => {
  const projects = libraries.filter(underProjects);
  const row = (library: string, name: string): LibraryRow[] => (projects.length === 0 || libraries.some((l) => l.library === library) ? [] : [{
    library,
    name,
    files: projects.reduce((n, p) => n + p.files, 0),
    size_bytes: projects.reduce((n, p) => n + p.size_bytes, 0),
    newest_at: projects.reduce<string | null>((at, p) => (p.newest_at && p.newest_at > (at ?? "") ? p.newest_at : at), null),
    new: projects.reduce((n, p) => n + p.new, 0),
    may_add: false,
  }]);
  const last = (l: LibraryRow) => l.library === "outside" || l.library === "colleagues";
  return [...libraries.filter((l) => !underProjects(l) && !last(l)), ...row("projects", "Projects"), ...libraries.filter(last)];
};

const NOTHING = { fresh: undefined, pageFailed: false, choices: () => [], nameOf: (email: string) => email };

/** The libraries that stand at the top, or the projects under their one name. */
function useTop(place: FilePlace) {
  const { data, isError, refetch } = useLibraries();
  const rows = data ? (place.library === "projects" ? data.filter(underProjects) : topRows(data)) : [];
  return { ...NOTHING, rows: rows.map(libraryItem), total: rows.length, all: rows.length, load: data ? undefined : isError ? ("failed" as const) : ("loading" as const), onAgain: () => void refetch() };
}

const asItems = <R,>(list: { rows: R[] }, itemOf: (row: R) => Item) => list.rows.map(itemOf);

const PER_PAGE = 50;
/** More folders than this take pages of their own, since drawing thousands at once stops the browser. */
const FEW = 200;

export interface Part {
  /** The folders on this page, from and to. */
  folders: [from: number, to: number];
  /** The page of files to ask the server for, and how many of its rows were on the page before. */
  files: { page: number; skip: number; most: number };
}

/** What one page of the list holds: few folders all stand on the first page, many are counted with the files. */
export function partOf(folders: number, page: number): Part {
  if (folders <= FEW) return { folders: page > 1 ? [0, 0] : [0, folders], files: { page, skip: 0, most: PER_PAGE } };
  const from = (page - 1) * PER_PAGE;
  const [first, last] = [Math.min(from, folders), Math.min(from + PER_PAGE, folders)];
  const before = Math.max(0, from - folders);
  return { folders: [first, last], files: { page: Math.floor(before / PER_PAGE) + 1, skip: before % PER_PAGE, most: PER_PAGE - (last - first) } };
}

type Shown = { rows: Item[]; total: number };

/** Folders have a name alone, so a filter leaves them out. */
const looksByName = ({ q, filters }: ListState) => q.trim() !== "" && !Object.values(filters).some((v) => v.length);
const hasFolders = (library: string) => library !== "" && library !== "shared" && !isGroup(library);

/** The folders that stand first: those of the folder that is shown, or those whose names hold the words. */
function useFirst(place: FilePlace, state: ListState, shows: Shows, where: { library?: string; path?: string }) {
  const byWords = shows === "found" && looksByName(state);
  // The folder itself is told with those inside it, also while something is looked for.
  const inside = useFolders({ library: place.library, path: place.path }, hasFolders(place.library));
  const named = useFolders({ library: where.library ?? "", path: where.path, q: state.q.trim() }, byWords);
  const inFolder = shows === "folder";
  const listed = inFolder ? inside : named;
  return {
    folder: inside.data?.folder,
    missing: isMissing(inside.error),
    folders: inFolder || byWords ? inOrder(listed.data?.items ?? [], state.sort) : [],
    waits: listed.isLoading,
    failed: inFolder && listed.isError,
    onAgain: () => void listed.refetch(),
  };
}

type First = ReturnType<typeof useFirst>;

/** The files of one page, which lie on two pages of the server when many folders stand before them. */
function useFilesOf(state: ListState, where: FilesIn, { files: { page, skip, most } }: Part, enabled: boolean) {
  const files = useFileList({ ...state, page }, where, enabled);
  const next = useFileList({ ...state, page: page + 1 }, where, enabled && skip > 0 && files.total > page * PER_PAGE);
  const rows = skip > 0 ? [...files.rows.slice(skip), ...(files.total > page * PER_PAGE ? next.rows : [])] : files.rows;
  return { ...files, rows: rows.slice(0, most), load: files.load ?? (skip > 0 && next.query.isLoading ? ("loading" as const) : undefined) };
}

/** The files with the folders before them, as one list. */
function withFirst(files: ReturnType<typeof useFilesOf>, first: First, part: Part) {
  const n = first.folders.length;
  const load = first.failed ? ("failed" as const) : (files.load ?? (first.waits ? ("loading" as const) : undefined));
  return {
    ...files,
    rows: [...first.folders.slice(...part.folders).map(folderItem), ...asItems(files, fileItem)],
    total: files.total + n,
    all: files.all === undefined ? undefined : files.all + n,
    unpaged: n > FEW ? 0 : n,
    load,
    onAgain: () => {
      files.onAgain();
      first.onAgain();
    },
  };
}

/** What the files are asked for: a folder, all that was shared, or what a search goes through. */
function askedFor(place: FilePlace, shows: Shows, look: LookIn) {
  if (shows === "found") return lookedIn(place, look);
  return place.library === "shared" ? { library: "shared" } : { library: place.library, path: place.path, direct: true };
}

export function useFiles(place: FilePlace, state: ListState, look: LookIn) {
  const shows = showsAt(place, state);
  const where = askedFor(place, shows, look);
  const top = useTop(place);
  const people = useFilePeople(place.library === "colleagues" ? "colleagues" : "outside", state, shows === "people");
  const first = useFirst(place, state, shows, where);
  const part = partOf(first.folders.length, state.page);
  const files = useFilesOf(state, where, part, shows === "found" || shows === "folder");
  const base = { shows, where, folder: first.folder, missing: first.missing, removed: files.query.data?.removed_filters ?? [] };
  if (shows === "libraries") return { ...base, ...top };
  if (shows === "people") return { ...base, ...people, rows: asItems<FilePerson>(people, personItem) };
  /** Everything that is listed, on every page. */
  const every = async () => [...first.folders.map(folderItem), ...(await allFilesThatMatch(state, where, files.total)).map(fileItem)];
  // Until it is known how many there are, all of them cannot be selected.
  return { ...base, ...withFirst(files, first, part), every: files.atLeast ? undefined : every };
}

const isMissing = (e: unknown) => (e as { status?: number } | null)?.status === 404;
export type FileListing = ReturnType<typeof useFiles> & Shown;
