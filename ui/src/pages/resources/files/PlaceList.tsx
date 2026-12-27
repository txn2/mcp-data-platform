import { useId, useState, type ComponentProps, type ReactNode } from "react";
import { ChevronRight, Folder, User, type LucideIcon } from "lucide-react";

import { useFolders, useLibraries, type FolderRow, type LibraryRow } from "@/api/portal/hooks/resourceList";
import { IconButton } from "@/components/ui/button";
import { ChoiceRow } from "@/components/ui/choice-row";
import { Input } from "@/components/ui/input";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { useDebounced } from "@/lib/useDebounced";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { libraryIcon, libraryName, sayPlace } from "./libraries";
import { isGroup, isUnder, parentOf, type FilePlace } from "./place";

// The places that files can be put in: the libraries and folders the reader may
// add to, the top level of a library included. Nothing is made here.

interface Choosing {
  value: FilePlace | null;
  onChange: (place: FilePlace) => void;
}

interface Props extends Choosing {
  /** Only in this library, such as a project's. */
  only?: string;
  /** A library that is not in the list of libraries, such as another person's, with its name. */
  also?: { library: string; name: string };
}

const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const SHOWN = 60;
/** Up to this many libraries show their folders at once. */
const FEW = 4;
const DEEP = 5;
const WAIT_MS = 200;

const same = (a: FilePlace | null, b: FilePlace) => a?.library === b.library && a.path === b.path;
const mayAdd = (l: LibraryRow) => l.library !== "shared" && !isGroup(l.library) && (l.may_add || (l.may_add_folders?.length ?? 0) > 0);
const nameOfRow = (l: LibraryRow) => libraryName(l.library, l.name);

/** The libraries the reader may add to, all of them or some of their folders. */
export function usePlacesToAdd({ only, also }: Pick<Props, "only" | "also">) {
  const { data, isError, refetch } = useLibraries();
  const more = also && !data?.some((l) => l.library === also.library) ? [{ ...also, may_add: true } as LibraryRow] : [];
  const rows = data && [...data.filter(mayAdd), ...more].filter((l) => !only || l.library === only);
  const [one, second] = (rows ?? []).flatMap((l) => (l.may_add ? [null] : l.may_add_folders!.map((path) => ({ library: l.library, path }))));
  return { rows, isError, onAgain: () => void refetch(), /** The one folder there is to choose. */ single: one && second === undefined ? one : null };
}

type ChoiceProps = Choosing & { group: string; place: FilePlace } & Omit<ComponentProps<typeof ChoiceRow>, "group" | "checked" | "onPick">;

const Choice = ({ place, value, onChange, ...row }: ChoiceProps) => <ChoiceRow {...row} checked={same(value, place)} onPick={() => onChange(place)} />;

type Inside = Choosing & { group: string; place: FilePlace; depth: number };

/** The folders in one, read once it is unfolded. */
function Folders({ place, depth, ...rest }: Inside) {
  const { data, isError, refetch } = useFolders(place);
  const note = (said: ReactNode) => <li className="border-b py-1.5 pr-3 text-muted-foreground" style={{ paddingLeft: `${2.25 + Math.min(depth, DEEP) * 1.125}rem` }}>{said}</li>;
  return (
    <ul>
      {isError && note(<NotLoaded small what="The folders" onRetry={() => void refetch()} />)}
      {!data && !isError && note(<LoadingRows rows={1} />)}
      {data?.items.length === 0 && note("No folders")}
      {data?.items.slice(0, SHOWN).map((f) => <Branch key={f.path} {...rest} place={{ library: place.library, path: f.path }} name={f.name} icon={Folder} depth={depth} />)}
      {data && data.total > SHOWN && note(`And ${sayCount(data.total - SHOWN)} more. Use the search to find them.`)}
    </ul>
  );
}

function Branch({ start = false, name, icon, ...inside }: Inside & { name: string; icon: LucideIcon; /** Shows what is in it from the start. */ start?: boolean }) {
  const { place, depth, value } = inside;
  const [open, setOpen] = useState(() => start || (value?.library === place.library && value.path !== place.path && isUnder(value.path, place.path)));
  const fold = (
    <IconButton type="button" size="icon-sm" variant="ghost" label={`${open ? "Hide" : "Show"} folders in ${name}`} aria-expanded={open} onClick={() => setOpen(!open)}>
      <ChevronRight aria-hidden className={cn("motion-safe:transition-transform", open && "rotate-90")} />
    </IconButton>
  );
  return (
    <li>
      <Choice {...inside} name={name} icon={icon} fold={fold} />
      {open && <Folders {...inside} depth={depth + 1} />}
    </li>
  );
}

/** Every library with its folders. Of one the reader may add to in part, only those folders. */
function Tree({ rows, ...rest }: Choosing & { rows: LibraryRow[]; group: string }) {
  return (
    <ul>
      {rows.flatMap((l) => l.may_add
        ? [<Branch key={l.library} {...rest} place={{ library: l.library, path: "" }} name={nameOfRow(l)} icon={libraryIcon(l.library)} depth={0} start={rows.length <= FEW} />]
        : l.may_add_folders!.map((path) => <Branch key={`${l.library} ${path}`} {...rest} place={{ library: l.library, path }} name={sayPlace(l.library, path, l.name)} icon={Folder} depth={0} />))}
    </ul>
  );
}

const foundIn = (f: FolderRow, name?: string) => `In ${sayPlace(f.library, parentOf(f.path), name)}`;

type FoundProps = Choosing & { rows: LibraryRow[]; only?: string; text: string; group: string };

/** The places whose name has the words. */
function useFound({ rows, only, text }: Pick<FoundProps, "rows" | "only" | "text">) {
  const admin = useAuthStore((s) => s.isAdmin());
  const { data, isError, refetch } = useFolders({ library: only ?? "", q: text });
  const words = text.toLowerCase().split(/\s+/);
  const libraries = rows.filter((l) => l.may_add && words.every((w) => nameOfRow(l).toLowerCase().includes(w)));
  const folders = (data?.items ?? []).filter((f) => f.may_change && rows.some((l) => l.library === f.library));
  // An administrator can name a person who has no files yet.
  const person = admin && !only && ADDRESS.test(text) ? text.toLowerCase() : "";
  return { libraries, folders, person, isError, waits: !data && !isError, none: Boolean(data) && libraries.length + folders.length === 0 && !person, onAgain: () => void refetch() };
}

function Found({ rows, only, text, ...rest }: FoundProps) {
  const { libraries, folders, person, isError, waits, none, onAgain } = useFound({ rows, only, text });
  return (
    <>
      {person && <Choice {...rest} place={{ library: `user:${person}`, path: "" }} name={person} detail="This person’s library" icon={User} />}
      {libraries.map((l) => <Choice key={l.library} {...rest} place={{ library: l.library, path: "" }} name={nameOfRow(l)} icon={libraryIcon(l.library)} />)}
      {folders.slice(0, SHOWN).map((f) => <Choice key={`${f.library} ${f.path}`} {...rest} place={{ library: f.library, path: f.path }} name={f.name} detail={foundIn(f, rows.find((l) => l.library === f.library)?.name)} icon={Folder} />)}
      <div role="status">
        {isError && <div className="p-3"><NotLoaded small what="The folders" onRetry={onAgain} /></div>}
        {waits && <div className="p-3"><LoadingRows rows={2} /></div>}
        {none && <p className="border-b p-3 text-muted-foreground">No folder with this name.</p>}
        {folders.length > SHOWN && <p className="border-b p-3 text-muted-foreground">Showing {SHOWN} of {sayCount(folders.length)}. Keep typing to narrow the results.</p>}
      </div>
    </>
  );
}

/** Chooses one place to add files to. */
export function PlaceList({ only, also, ...choosing }: Props) {
  const { rows, isError, onAgain, single } = usePlacesToAdd({ only, also });
  const [typed, setTyped] = useState("");
  const text = useDebounced(typed.trim(), WAIT_MS);
  const group = useId();
  if (isError && !rows) return <NotLoaded what="The folders" onRetry={onAgain} />;
  if (!rows) return <Loading label="Loading the folders"><LoadingRows rows={4} /></Loading>;
  const rest = { ...choosing, rows, group };
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {single
        ? <p className="text-muted-foreground">You can add files to this folder.</p>
        : <Input type="search" aria-label="Search folders" placeholder="Search folders" value={typed} onChange={(e) => setTyped(e.target.value)} />}
      <div role="radiogroup" aria-label="Folders" className="max-h-[min(24rem,55dvh)] overflow-y-auto rounded-md border [&>ul]:-mb-px">
        {typed.trim() && text ? <Found {...rest} only={only} text={text} /> : <Tree {...rest} />}
      </div>
    </div>
  );
}
