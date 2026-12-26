import { FolderPlus, KeyRound, Link, List, Share2 } from "lucide-react";

import type { termFilters } from "@/components/attributes/termList";
import { termFilters as filtersOfTerms } from "@/components/attributes/termList";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import type { Action } from "@/components/ui/action-menu";
import { formatBytes } from "@/lib/format";
import type { ListState, Nouns } from "@/lib/list";
import { fileColumns, fileFilters, libraryColumns, peopleColumns, peopleFilters } from "./columns";
import { isDeepest, isPerson, NO_DEEPER } from "./libraries";
import type { FilePlace, LookIn } from "./place";
import type { FileListing } from "./useFiles";
import type { Where } from "./where";

// What stands around the list of files: where a search looks, what can be done
// with the place, and what is said when there is nothing.

export const searchLabel = (look: LookIn, name: string, only: boolean) => `Search in ${look === "library" ? (only ? "these files" : name) : look === "all" ? "all of Resources" : "this folder"}`;

/** Which files the search goes through. */
export function LookSwitch({ look, place, name, only, onLook }: { look: LookIn; place: FilePlace; name: string; only: boolean; onLook: (look: LookIn) => void }) {
  const options: { value: LookIn; label: string; text: string }[] = [
    ...(only ? [] : [{ value: "all" as const, label: "All of Resources", text: "All of Resources" }]),
    { value: "library" as const, label: only ? "All files" : name, text: only ? "All files" : name },
    ...(place.path ? [{ value: "folder" as const, label: "This folder", text: "This folder" }] : []),
  ];
  if (!place.library || options.length < 2) return null;
  return (
    <>
      <span aria-hidden className="text-muted-foreground max-md:hidden">Look in</span>
      <SegmentedControl label="Look in" value={look} onChange={onLook} options={options} className="max-md:w-full max-md:*:grow max-md:*:px-2" />
    </>
  );
}

/** What a list of this place is counted in. */
export function nounsOf({ shows, rows }: FileListing, library: string): Nouns {
  if (shows === "libraries") return library === "projects" ? ["project", "projects"] : ["library", "libraries"];
  if (shows === "people") return ["person", "people"];
  return rows.some((r) => r.kind === "folder") ? ["item", "items"] : ["file", "files"];
}

export function emptyWords(where: Where, limit: number): { title: string; text: string } {
  const { place: { library, path }, mayAdd, name } = where;
  if (library === "shared") return { title: "Nothing is shared with you yet", text: "When somebody shares a file with you, it appears here." };
  if (library === "outside") return { title: "Nobody outside has sent a file yet", text: "When a supplier or a partner uploads a file, their folder appears here." };
  if (library === "colleagues") return { title: "Nobody else has files of their own", text: "Folders of colleagues appear here once they upload a file." };
  if (isPerson(library) && !path) return { title: "Nothing here yet", text: `Files that ${name} uploads appear here.` };
  if (path) return { title: "This folder is empty", text: mayAdd ? `Drop files here, or upload them. Up to ${formatBytes(limit)} each.` : "Files that somebody adds to it appear here." };
  return { title: "No files yet", text: mayAdd ? "Files are kept in folders, such as “contracts” or “photos”. Upload some, or make a folder first." : "Files that somebody adds appear here." };
}

export type Window = "folder" | "link" | "links" | null;

interface OfPlace {
  where: Where;
  phone: boolean;
  /** How many links for programs work now. */
  links?: number;
  onWindow: (w: Window) => void;
  onUpload: () => void;
  onRights?: () => void;
}

/** Links that programs upload with: who may add files makes them, and whoever has some sees them. */
function linkActions({ where: { mayAdd }, links = 0, onWindow }: OfPlace): Action[] {
  const make: Action = { id: "link-new", label: "New link for a program…", hint: "Lets a program upload files to this folder without signing in", icon: Link, onSelect: () => onWindow("link") };
  const all: Action = { id: "links", label: "Links for programs", hint: links ? `${links} working now` : "None working now", icon: List, onSelect: () => onWindow("links") };
  if (mayAdd) return [make, all];
  return links > 0 ? [all] : [];
}

/** What can be done with the place itself, in the menu of the list. */
export function placeActions(of: OfPlace): Action[][] {
  const { where: { place, mayAdd }, phone, onWindow, onUpload, onRights } = of;
  const reason = isDeepest(place.path) ? NO_DEEPER : undefined;
  return [
    [
      ...(mayAdd && phone ? [{ id: "folder", label: "New folder…", icon: FolderPlus, reason, onSelect: () => onWindow("folder") }] : []),
      ...(mayAdd ? [{ id: "share-upload", label: "Upload and share…", hint: "Choose people after the upload", icon: Share2, onSelect: onUpload }] : []),
      ...(onRights ? [{ id: "rights", label: "Who can change it…", hint: "People and personas, besides administrators", icon: KeyRound, onSelect: onRights }] : []),
    ],
    linkActions(of),
  ];
}

/** The rows, columns and filters that go with what the list shows. */
export function shownAs(list: FileListing, { state, groups, admin, shared, project }: { state: ListState; groups?: Parameters<typeof termFilters>[1]; admin: boolean; shared: boolean; project: boolean }) {
  if (list.shows === "libraries") return { columns: libraryColumns, filters: [], startSort: { key: "", dir: "asc" as const }, nameSorts: false, pictures: false };
  if (list.shows === "people") return { columns: peopleColumns, filters: peopleFilters(list.choices), startSort: { key: "newest", dir: "desc" as const }, nameSorts: true, pictures: false };
  return {
    columns: fileColumns({ nameOf: list.nameOf, shared, admin }),
    filters: [...fileFilters(list.choices, { known: !list.load, shared, admin, project }), ...filtersOfTerms(state.filters, groups)],
    startSort: shared ? { key: "shared", dir: "desc" as const } : { key: "name", dir: "asc" as const },
    nameSorts: true,
    pictures: true,
  };
}
