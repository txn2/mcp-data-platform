import { Lock, Users } from "lucide-react";

import { scopeOf, usePersonScope } from "@/api/portal/hooks/fileActions";
import { useName } from "@/api/portal/hooks/names";
import { useFilePerson, useLibraries, type FolderRow } from "@/api/portal/hooks/resourceList";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { useAuthStore } from "@/stores/auth";
import type { Crumb } from "./Crumbs";
import { personName } from "./items";
import { isPerson, isProject, libraryAbout, libraryName, mayAddAt, personOf, whoOpensLibrary } from "./libraries";
import { readPlace, TOP, type FilePlace, type Home } from "./place";

/** Where the list is, by name, and what the reader may do there. */
export function usePlace(currentPath: string, home: Home) {
  const admin = useAuthStore((s) => s.isAdmin());
  const mine = useAuthStore((s) => s.user?.user_id ?? "");
  const place = readPlace(currentPath, home);
  const libraries = useLibraries().data;
  const { person, of, under } = useWhose(place.library, admin);
  const scope = (library: string) => (under && library === place.library ? { scope: "user" as const, scope_id: under } : scopeOf(library, mine));
  const known = useName(personOf(place.library) || undefined);
  const name = person ? personName(person) : known || libraryName(place.library, libraries?.find((l) => l.library === place.library)?.name);
  const mayAdd = mayAddAt(libraries, place, admin) || person?.may_change === true;
  return { admin, mine, place, libraries, scope, name, mayAdd, group: groupOf(place.library, of) };
}

/** Whose library it is, and the id that files are kept under there. */
function useWhose(library: string, admin: boolean) {
  const { person, of } = useFilePerson(library, admin).data ?? {};
  const under = usePersonScope(person?.email || personOf(library), admin);
  return { person, of, under };
}

/** The group that a library stands in, where it does. */
function groupOf(library: string, people: "outside" | "colleagues" = "outside"): string {
  if (isPerson(library)) return people;
  return isProject(library) ? "projects" : "";
}

export type Where = ReturnType<typeof usePlace>;

/** The libraries and folders above the one that is shown. */
export function crumbsOf({ place, name, group }: Where, home: Home, hrefOf: (p: FilePlace) => string): { above: Crumb[]; here: string } {
  if (!place.library) return { above: [], here: "Resources" };
  const folders = place.path.split("/").filter(Boolean);
  const alone = home.library !== undefined;
  const over: Crumb[] = [{ name: "Resources", href: hrefOf(TOP) }, ...(group ? [{ name: libraryName(group), href: hrefOf({ library: group, path: "" }) }] : [])];
  const all: Crumb[] = [
    ...(alone ? [] : over),
    { name: alone ? "Files" : name, href: hrefOf({ library: place.library, path: "" }) },
    ...folders.map((f, i) => ({ name: f, href: hrefOf({ library: place.library, path: folders.slice(0, i + 1).join("/") }) })),
  ];
  return { above: all.slice(0, -1), here: all[all.length - 1]!.name };
}

const READS: Record<string, string> = { global: "Administrators add and change them.", persona: "You can read these files but not change them." };

/** What the reader may do here, where the library does not say it already. */
function sayMay({ place: { library }, mayAdd, admin, libraries }: Where): string {
  if (mayAdd) return library === "global" && !admin ? "You can add and change files in this folder." : "";
  return (libraries && READS[library.split(":")[0]!]) ?? "";
}

/** What the folder is for, and who can open what is in it. */
export function About({ where, folder }: { where: Where; folder?: FolderRow }) {
  const { place: { library, path }, name } = where;
  const { external } = usePortalAccess();
  if (!library) return null;
  const purpose = path ? folder?.description : libraryAbout(library, name);
  const opens = [whoOpensLibrary(library, name, { outside: external }), sayMay(where)].filter(Boolean).join(" ");
  const Icon = library === "mine" ? Lock : Users;
  return (
    <div className="grid gap-1">
      {purpose && <p className="whitespace-pre-line wrap-anywhere">{purpose}</p>}
      {opens && <p className="flex gap-1.5 text-muted-foreground"><Icon aria-hidden className="mt-0.5 size-3.5 shrink-0" />{opens}</p>}
      {library === "shared" && <p className="text-muted-foreground">The person who shared a file can stop sharing it at any time. You get a message when something is shared with you.</p>}
    </div>
  );
}
