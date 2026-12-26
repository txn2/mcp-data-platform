import { Folder, FolderKanban, Globe, IdCard, User, Users, type LucideIcon } from "lucide-react";

import type { LibraryRow } from "@/api/portal/hooks/resourceList";
import { DEEPEST, depthOf, isGroup, isUnder, type FilePlace } from "./place";

// What the libraries of Resources are called, who can open what is in them,
// and where the reader may add to them.

const FIXED: Record<string, { name: string; icon: LucideIcon; about: string }> = {
  "": { name: "Resources", icon: Folder, about: "" },
  mine: { name: "My Resources", icon: User, about: "Your own files" },
  shared: { name: "Shared with me", icon: Users, about: "Files that others have shared with you" },
  global: { name: "Global", icon: Globe, about: "For everyone in the company" },
  projects: { name: "Projects", icon: FolderKanban, about: "The files of each project you are on" },
  outside: { name: "From people outside", icon: IdCard, about: "Files uploaded by suppliers and partners, in one folder per person" },
  colleagues: { name: "Files of colleagues", icon: Users, about: "Files in each colleague’s My Resources. Only administrators see this" },
};

const restOf = (library: string) => library.slice(library.indexOf(":") + 1);
export const isPerson = (library: string) => library.startsWith("user:");
export const isPersona = (library: string) => library.startsWith("persona:");
export const isProject = (library: string) => library.startsWith("project:");
export const personOf = (library: string) => (isPerson(library) ? restOf(library) : "");

/** The words for a library, with the name the server has for it, once that is known. */
export function libraryName(library: string, known?: string): string {
  return FIXED[library]?.name ?? (known || (isProject(library) ? "Project" : restOf(library)));
}

export function libraryIcon(library: string): LucideIcon {
  if (FIXED[library]) return FIXED[library].icon;
  if (isPersona(library)) return IdCard;
  return isProject(library) ? FolderKanban : User;
}

export function libraryAbout(library: string, name = ""): string {
  if (FIXED[library]) return FIXED[library].about;
  if (isPersona(library)) return `For people with the persona ${libraryName(library, name)}`;
  return "";
}

const ADMINS_TOO = "People here who may see files from outside, and administrators, can open them too.";

const OPENS: Record<string, string> = {
  "": "",
  mine: "Only you and administrators can open these files. Share a file to let others open it.",
  shared: "You, the person who shared the file, and everyone else it is shared with can open them.",
  global: "Everyone in the company can open them.",
};

/** Who can open the files of a library, in a sentence about "them". */
export function whoOpensLibrary(library: string, name: string, { outside = false }: { /** The reader is from another company. */ outside?: boolean } = {}): string {
  const fixed = OPENS[library];
  if (fixed !== undefined) return library === "mine" && outside ? "You, administrators, and people here who may see files from outside can open them." : fixed;
  if (isProject(library)) return "The team of this project can open them.";
  if (isPersona(library)) return `People with the persona ${name} can open them.`;
  return isPerson(library) ? `${name} can open these files. ${ADMINS_TOO}` : "";
}

/** The part of a library's list that the top of the tree shows: the projects stand under one name. */
export const underProjects = ({ library }: LibraryRow) => isProject(library);

/** Whether the reader may add files, and folders, here. */
export function mayAddAt(libraries: LibraryRow[] | undefined, { library, path }: FilePlace, admin = false): boolean {
  if (!library || library === "shared" || isGroup(library)) return false;
  if (isPerson(library)) return admin;
  const { may_add, may_add_folders = [] } = libraries?.find((l) => l.library === library) ?? {};
  return Boolean(may_add) || may_add_folders.some((f) => isUnder(path, f));
}

/** Whether there is any place the reader may add files to. */
export const mayAddSomewhere = (libraries: LibraryRow[] = []) => libraries.some((l) => l.may_add || l.may_add_folders?.length);

export const NO_DEEPER = "Folders go 8 deep at most";
export const isDeepest = (path: string) => depthOf(path) >= DEEPEST;

/** "Global › stores › maps" */
export const sayPlace = (library: string, path = "", name?: string) => [libraryName(library, name), ...path.split("/").filter(Boolean)].join(" › ");
