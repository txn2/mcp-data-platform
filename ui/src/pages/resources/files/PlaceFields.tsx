import { useState } from "react";
import { Folder, FolderPlus, Library, User } from "lucide-react";

import { apiFetch } from "@/api/portal/client";
import { useLibraries, type FolderRow, type LibraryRow } from "@/api/portal/hooks/resourceList";
import { PickOneField } from "@/components/ui/picker";
import type { PickItem, PickSource } from "@/lib/picker";
import { useAuthStore } from "@/stores/auth";
import { folderName } from "../parts/pathRules";
import { isPerson, libraryAbout, libraryIcon, libraryName, mayAddAt, NO_DEEPER, whoOpensLibrary } from "./libraries";
import { DEEPEST, depthOf, isGroup, joinPath, nameOf, parentOf, type FilePlace } from "./place";

// Where files go: a library, a folder in it, and the name of a new folder.

const NEW = "new:";

/** A place somebody chooses. `path` null: no folder is chosen yet. `made`: the name of a folder that is made there first. */
export interface Chosen {
  library: string;
  path: string | null;
  made?: string;
}

/** The folder it comes to, once a new one is made. */
export const goesTo = ({ library, path, made }: Chosen): FilePlace | null => {
  if (made) return { library, path: joinPath(path ?? "", made) };
  return path === null ? null : { library, path };
};

const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

function libraryItem(row: LibraryRow): PickItem {
  const { library } = row;
  const may = row.may_add || row.may_add_folders?.length;
  return { id: library, name: libraryName(library, row.name), detail: libraryAbout(library, row.name) || (library.startsWith("project:") ? "A project" : undefined), icon: libraryIcon(library), reason: may ? undefined : "You can read these files but not add to them" };
}

/** Which library. An administrator can also name a person. */
function useLibrarySource(libraries: LibraryRow[] = [], people: boolean): PickSource {
  const admin = useAuthStore((s) => s.isAdmin());
  return {
    word: ["library", "libraries"],
    placeholder: "Search libraries",
    items: libraries.filter((l) => l.library !== "shared" && !isGroup(l.library)).map(libraryItem),
    ...(admin && people && {
      hint: "To put files in somebody’s My Resources, type their full email address.",
      accept: (text: string) => (ADDRESS.test(text.trim()) ? { id: `user:${text.trim().toLowerCase()}`, name: text.trim(), detail: "My Resources of this person", icon: User } : null),
    }),
  };
}

const inWords = (f: Pick<FolderRow, "path">) => (parentOf(f.path) ? `In ${parentOf(f.path).split("/").join(" › ")}` : undefined);

/** The folders of one library, found by name. `why` says why one cannot be chosen. */
function folderSource(library: string, { top, make, why }: { top?: string; make?: (name: string) => string; why: (path: string) => string | undefined }): PickSource {
  const item = (f: FolderRow): PickItem => ({ id: f.path, name: f.name, detail: inWords(f), icon: Folder, reason: why(f.path) });
  return {
    word: ["folder", "folders"],
    placeholder: make ? "Search folders, or type the name of a new one" : "Search folders",
    search: async (text, signal) => {
      const { items, total } = await apiFetch<{ items: FolderRow[]; total: number }>(`/resources/folders?${new URLSearchParams({ library, ...(text.trim() && { q: text.trim() }) })}`, { signal });
      const first = top && !text.trim() ? [{ id: "", name: top, icon: Library, reason: why("") }] : [];
      return { items: [...first, ...items.map(item)], total: total + first.length };
    },
    ...(make && {
      create: {
        label: "Create the folder",
        make: (name: string) => {
          const tidy = folderName(name);
          return tidy ? { id: NEW + tidy, name: tidy, detail: make(tidy), icon: FolderPlus, fresh: "New" } : null;
        },
      },
    }),
  };
}

const known = (path: string, made = false): PickItem => ({ id: made ? NEW + path : path, name: nameOf(path), detail: made ? "A new folder" : inWords({ path }) });

interface Props {
  value: Chosen;
  onChange: (value: Chosen) => void;
  /** Folders can stand in a library itself, files cannot. */
  top?: boolean;
  /** Only this library. */
  library?: string;
  /** A person's own library can be chosen too. */
  people?: boolean;
  /** Why one of the folders cannot be chosen. */
  refuse?: (place: FilePlace) => string | undefined;
}

/** The library and the folder that something goes to, with who can open it there. */
export function PlaceFields({ value, onChange, top = false, library: only, people = false, refuse }: Props) {
  const libraries = useLibraries().data;
  const [typed, setTyped] = useState<PickItem[]>([]);
  const source = useLibrarySource(libraries, people);
  const { library } = value;
  const chosen = libraries?.find((l) => l.library === library);
  const name = libraryName(library, chosen?.name);
  const pick = (id: string | null, item: PickItem | null) => {
    setTyped(item ? [item] : []);
    onChange({ library: id ?? "", path: null });
  };
  return (
    <>
      {!only && <PickOneField label="Library" required missing="Choose a library." source={source} known={typed} value={library || null} onChange={pick} />}
      {library && <FolderField key={library} value={value} onChange={onChange} name={name} top={top} libraries={libraries} refuse={refuse} />}
      {library && <p className="text-muted-foreground">{whoOpensLibrary(library, name)}</p>}
    </>
  );
}

const pickedFolder = ({ made, path }: Chosen): string | null => (made ? NEW + made : path);
const knownFolder = ({ made, path }: Chosen): PickItem[] => {
  if (made) return [known(made, true)];
  return path ? [known(path)] : [];
};

/** The folder in the library, and where a new one is made. */
function FolderField({ value, onChange, name, top, libraries, refuse }: Pick<Props, "value" | "onChange" | "refuse"> & { name: string; top: boolean; libraries?: LibraryRow[] }) {
  const admin = useAuthStore((s) => s.isAdmin());
  const { library, path, made } = value;
  // A person's own files are not in a tree to look through: their folders are made there if they are missing.
  const free = isPerson(library);
  const atTop = `At the top of ${name}`;
  const why = (at: string) => {
    if (free) return undefined;
    return mayAddAt(libraries, { library, path: at }, admin) ? refuse?.({ library, path: at }) : "You can read this folder but not add files";
  };
  const deep = (at: string) => why(at) ?? (depthOf(at) >= DEEPEST ? NO_DEEPER : undefined);
  const pick = (id: string | null) => onChange(id?.startsWith(NEW) ? { library, path: "", made: id.slice(NEW.length) } : { library, path: id });
  return (
    <>
      <PickOneField label="Folder" required missing="Choose a folder, or type the name of a new one." source={folderSource(library, { top: top ? atTop : undefined, make: () => "A new folder", why })} known={knownFolder(value)} value={pickedFolder(value)} onChange={pick} />
      {made && !free && <PickOneField label="Make it in" required missing="Choose where to make it." source={folderSource(library, { top: atTop, why: deep })} known={[path ? known(path) : { id: "", name: atTop }]} value={path} onChange={(id) => onChange({ ...value, path: id ?? "" })} />}
    </>
  );
}
