import { useState } from "react";
import { ChevronRight } from "lucide-react";

import { useFolders, useLibraries, type LibraryRow } from "@/api/portal/hooks/resourceList";
import { IconButton } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { isPerson, libraryIcon, libraryName, underProjects } from "./libraries";
import { isGroup, isUnder, type FilePlace } from "./place";

interface Side {
  now: FilePlace;
  hrefOf: (place: FilePlace) => string;
  onOpen: (place: FilePlace) => void;
  /** Files or folders that are dragged are let go on a place. */
  onDrop?: (place: FilePlace) => void;
}

const same = (a: FilePlace, b: FilePlace) => a.library === b.library && a.path === b.path;
/** Folders deeper than this stand under one another. */
const DEEP = 5;
const SHOWN = 60;

/** Lights up while something is dragged over it, and takes it. */
function useDrop(place: FilePlace, onDrop?: (place: FilePlace) => void) {
  const [over, setOver] = useState(false);
  if (!onDrop) return { over: false, drop: {} };
  const ours = (e: React.DragEvent) => Array.from(e.dataTransfer.types).includes(DRAGGED);
  return {
    over,
    drop: {
      onDragOver: (e: React.DragEvent) => { if (ours(e)) { e.preventDefault(); setOver(true); } },
      onDragLeave: () => setOver(false),
      onDrop: (e: React.DragEvent) => { if (ours(e)) { e.preventDefault(); setOver(false); onDrop(place); } },
    },
  };
}
export const DRAGGED = "application/x-portal-files";

interface RowProps extends Side {
  place: FilePlace;
  name: string;
  depth: number;
  icon?: LucideIconOf;
  /** Whether there is something to unfold. Null where the row is the heading of the list. */
  holds: boolean | null;
  open: boolean;
  onFold: () => void;
}
type LucideIconOf = ReturnType<typeof libraryIcon>;

function Row({ place, name, depth, icon: Icon, holds, open, onFold, now, hrefOf, onOpen, onDrop }: RowProps) {
  const here = same(place, now);
  const { over, drop } = useDrop(place, onDrop);
  return (
    <div {...drop} className={cn("flex min-w-0 items-center rounded-md", here && "bg-selected", over && "outline-2 outline-ring outline-solid")} style={{ paddingLeft: `${Math.min(depth, DEEP) * 0.875}rem` }}>
      {holds
        ? <IconButton size="icon-sm" variant="ghost" label={`${open ? "Hide" : "Show"} folders in ${name}`} aria-expanded={open} onClick={onFold}><ChevronRight aria-hidden className={cn("motion-safe:transition-transform", open && "rotate-90")} /></IconButton>
        : <span aria-hidden className={holds === null ? "w-2" : "w-7 shrink-0"} />}
      <a href={inBase(hrefOf(place))} onClick={openHere(() => onOpen(place))} aria-current={here ? "page" : undefined} title={name} className={cn("flex min-h-7 min-w-0 flex-1 items-center gap-1.5 rounded-sm pr-2 outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring", here && "font-semibold")}>
        {Icon && <Icon aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />}
        <bdi className="truncate">{name}</bdi>
      </a>
    </div>
  );
}

/** Open where a person is, and where they opened it. */
const useFold = (inside: boolean) => {
  const [chosen, setChosen] = useState<boolean | null>(null);
  const [was, setWas] = useState(inside);
  if (was !== inside) {
    setWas(inside);
    if (inside) setChosen(null);
  }
  const open = chosen ?? inside;
  return { open, onFold: () => setChosen(!open) };
};

/** The folders in one, read once it is unfolded. */
function Folders({ place, depth, ...side }: Side & { place: FilePlace; depth: number }) {
  const { data, isError, refetch } = useFolders(place);
  if (isError) return <div className="pl-7"><NotLoaded small what="The folders" onRetry={() => void refetch()} /></div>;
  if (!data) return <div className="pl-7"><LoadingRows rows={1} /></div>;
  return (
    <ul>
      {data.items.slice(0, SHOWN).map((f) => <Branch key={f.path} place={{ library: place.library, path: f.path }} name={f.name} depth={depth} {...side} />)}
      {data.total > SHOWN && <li className="py-1 pl-8 text-xs text-muted-foreground">And {sayCount(data.total - SHOWN)} more</li>}
    </ul>
  );
}

function Branch({ place, name, depth, icon, ...side }: Side & { place: FilePlace; name: string; depth: number; icon?: LucideIconOf }) {
  const { now } = side;
  const { open, onFold } = useFold(now.library === place.library && now.path !== place.path && isUnder(now.path, place.path));
  return (
    <li>
      <Row {...side} place={place} name={name} depth={depth} icon={icon} holds open={open} onFold={onFold} />
      {open && <Folders {...side} place={place} depth={depth + 1} />}
    </li>
  );
}

/** Libraries that hold no folders of their own: what was shared, and people, who are a list. */
const isLeaf = (library: string) => library === "shared" || library === "outside" || library === "colleagues";

function Library({ row, depth = 0, ...side }: Side & { row: LibraryRow; depth?: number }) {
  const { library } = row;
  const place = { library, path: "" };
  const shared = { ...side, place, depth, name: libraryName(library, row.name), icon: libraryIcon(library) };
  if (isLeaf(library)) return <li><Row {...shared} holds={false} open={false} onFold={() => {}} onDrop={undefined} /></li>;
  return <Branch {...shared} />;
}

function Projects({ rows, ...side }: Side & { rows: LibraryRow[] }) {
  const { open, onFold } = useFold(rows.some((r) => r.library === side.now.library));
  if (rows.length === 0) return null;
  return (
    <li>
      <Row {...side} place={{ library: "projects", path: "" }} name={libraryName("projects")} depth={0} icon={libraryIcon("projects")} holds open={open} onFold={onFold} onDrop={undefined} />
      {open && <ul>{rows.slice(0, SHOWN).map((r) => <Library key={r.library} row={r} depth={1} {...side} />)}</ul>}
    </li>
  );
}

const BOX = "sticky top-3 max-h-[calc(100dvh-7rem)] overflow-y-auto rounded-lg border bg-card p-2";

/** Every library with its folders, beside the list. Inside a project, only the folders of its own files. */
export function FolderSide({ only, ...side }: Side & { only?: string }) {
  return only === undefined ? <Libraries {...side} /> : <OneLibrary {...side} place={{ library: only, path: "" }} />;
}

function OneLibrary({ place, ...side }: Side & { place: FilePlace }) {
  return (
    <nav aria-label="Folders" className={BOX}>
      <Row {...side} place={place} name="Files of this project" depth={0} holds={null} open onFold={() => {}} />
      <Folders {...side} place={place} depth={0} />
    </nav>
  );
}

function Libraries(props: Side) {
  const { data, isError, refetch } = useLibraries();
  const { now } = props;
  const nowInside = isPerson(now.library) ? { library: "outside", path: "" } : now;
  const side = { ...props, now: nowInside };
  const [first, last] = [(data ?? []).filter((l) => !underProjects(l) && !isGroup(l.library)), (data ?? []).filter((l) => l.library === "outside" || l.library === "colleagues")];
  return (
    <nav aria-label="Folders" className={BOX}>
      {isError && <NotLoaded small what="The folders" onRetry={() => void refetch()} />}
      {!data && !isError && <Loading label="Loading the folders"><LoadingRows rows={5} /></Loading>}
      {data && (
        <ul>
          <li><Row {...side} place={{ library: "", path: "" }} name="Resources" depth={0} holds={false} open={false} onFold={() => {}} onDrop={undefined} /></li>
          {first.map((l) => <Library key={l.library} row={l} {...side} />)}
          <Projects rows={data.filter(underProjects)} {...side} />
          {last.map((l) => <Library key={l.library} row={l} {...side} />)}
        </ul>
      )}
    </nav>
  );
}
