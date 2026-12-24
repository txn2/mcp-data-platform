import { useRef, useState, type KeyboardEvent, type MouseEvent } from "react";
import { Search, type LucideIcon } from "lucide-react";

import { Marked } from "@/components/patterns/Marked";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { GateTitle } from "./Frame";

/** Somewhere the reader can go: a section, or something the search found. */
export interface Place {
  /** In the portal, without its base. */
  path: string;
  name: string;
  /** What kind of thing it is, where the name does not say. */
  kind?: string;
  icon: LucideIcon;
}

export interface NotHereProps {
  /** The address as it stands in the browser. */
  address: string;
  /** For an address of one thing that is not there: "asset", and where to look for it. */
  thing?: { noun: string; section: Place; trash?: string };
  /** Sections whose name the address nearly spells. */
  near?: Place[];
  query: string;
  onQuery: (query: string) => void;
  found: Place[];
  search: "ready" | "busy" | "failed";
  onSearchAgain: () => void;
  /** The page of all results, where there is one. */
  allResults?: string;
  onOpen: (path: string) => void;
  /** The address of a place, for a new tab. */
  href?: (path: string) => string;
}

type Go = Pick<NotHereProps, "onOpen" | "href">;

/** Opens in the portal, and leaves a new tab or window to the browser. */
function linkTo(path: string, { onOpen, href = (p) => p }: Go) {
  return {
    href: href(path),
    onClick: (e: MouseEvent) => {
      if (e.metaKey || e.ctrlKey || e.shiftKey) return;
      e.preventDefault();
      onOpen(path);
    },
  };
}

function PlaceRow({ place, looked = "", ...go }: Go & { place: Place; looked?: string }) {
  const Icon = place.icon;
  return (
    <a {...linkTo(place.path, go)} className="-mx-1.5 flex min-h-control items-center gap-2 rounded-sm px-1.5 py-1.5 outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring">
      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span className="font-medium"><Marked text={place.name} find={looked} /></span>
        {place.kind && <span className="block text-xs text-muted-foreground">{place.kind}</span>}
      </span>
    </a>
  );
}

function Part({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div role="group" aria-label={title} className="grid grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-card px-3.5 py-3">
      <b aria-hidden>{title}</b>
      {children}
    </div>
  );
}

const FOLDED = 140;

/** The address that failed, so the reader sees which one it was. A long one is folded. */
function Address({ address }: { address: string }) {
  const [all, setAll] = useState(false);
  const long = address.length > FOLDED;
  return (
    <div>
      <code className={cn("block font-mono text-code wrap-anywhere text-soft-foreground", long && !all && "line-clamp-3")}>{address}</code>
      {long && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all of it"}</Button>}
    </div>
  );
}

const LEAST = 2;
const QUOTED = 40;
const short = (s: string) => (s.length > QUOTED ? `${s.slice(0, QUOTED)}…` : s);

function Found({ query, found, search, onSearchAgain, allResults, ...go }: Go & Pick<NotHereProps, "query" | "found" | "search" | "onSearchAgain" | "allResults">) {
  const looked = query.trim();
  if (looked.length < LEAST) return <p className="text-xs text-muted-foreground">Type two letters or more.</p>;
  if (search === "failed") return <p role="alert">The search does not answer just now. <Button type="button" variant="link" className="px-1" onClick={onSearchAgain}>Try again</Button></p>;
  if (search === "busy") return <p role="status" className="text-xs text-muted-foreground">Searching…</p>;
  if (found.length === 0) return <p role="status">Nothing you can open matches “{short(looked)}”. Try other words.</p>;
  return (
    <>
      <div role="group" aria-label="Found" className="grid grid-cols-[minmax(0,1fr)]">
        {found.map((place) => <PlaceRow key={place.path} place={place} looked={looked} {...go} />)}
      </div>
      {allResults && <Button asChild variant="link" className="justify-self-start px-0"><a {...linkTo(allResults, go)}>All results</a></Button>}
    </>
  );
}

function LookForIt({ query, onQuery, ...rest }: Parameters<typeof Found>[0] & Pick<NotHereProps, "onQuery">) {
  const box = useRef<HTMLInputElement>(null);
  const empty = (e: KeyboardEvent) => {
    if (e.key !== "Escape" || !query) return;
    e.preventDefault();
    onQuery("");
  };
  const again = () => {
    rest.onSearchAgain();
    // The button goes away with the message.
    box.current?.focus();
  };
  return (
    <Part title="Look for it">
      <div className="relative">
        <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input ref={box} type="search" aria-label="Look for it" placeholder="A name, or a few words" value={query} onChange={(e) => onQuery(e.target.value)} onKeyDown={empty} className="pl-8" />
      </div>
      <Found query={query} {...rest} onSearchAgain={again} />
    </Part>
  );
}

/**
 * The page for an address with nothing behind it (#1359, #3294). An empty
 * section would read as "you have none of these", so it says what is so, and
 * looks at once for what the link was meant to open.
 */
export function NotHere({ address, thing, near = [], onOpen, href, ...search }: NotHereProps) {
  const go = { onOpen, href };
  const places = thing ? [thing.section] : near;
  return (
    <div className="grid w-full max-w-160 grid-cols-[minmax(0,1fr)] gap-3.5">
      <div>
        <GateTitle>{thing ? `This ${thing.noun} is not here` : "There is no page at this address"}</GateTitle>
        <p>{thing ? "It may have been deleted, or the link has a mistake in it." : "The link may be old, or it has a mistake in it. This does not mean that anything was deleted."}</p>
      </div>
      <Address address={address} />
      {places.length > 0 && <Part title={thing ? "Look in" : "Did you mean"}>{places.map((p) => <PlaceRow key={p.path} place={p} {...go} />)}</Part>}
      <LookForIt {...search} {...go} />
      <div className="flex flex-wrap gap-2">
        <Button asChild variant="outline"><a {...linkTo("/", go)}>Go to Home</a></Button>
        {thing?.trash && <Button asChild variant="outline"><a {...linkTo(thing.trash, go)}>Look in Trash</a></Button>}
      </div>
    </div>
  );
}
