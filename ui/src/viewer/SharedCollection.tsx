import { useEffect, useMemo, useRef, useState } from "react";
import { AppWindow, ChartColumn, ChevronDown, FileCode, FileText, Film, FolderOpen, Globe, Image, List, Music, PencilRuler, Search, Table, Trash2, Workflow, type LucideIcon } from "lucide-react";

import { SearchInput } from "@/components/patterns/SearchInput";
import { resolveRenderer, type RendererKind } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Say } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { HeaderEnd, SharedNotes, SharedTitle, useFold } from "./SharedHeader";
import { Words } from "./SharedContent";
import { cut, kindOf, matches, useLinkEnd, type SharedCard, type SharedPage, type SharedSection } from "./shared";

type Size = NonNullable<SharedPage["collection"]>["cardSize"];

/** How many of a section are shown before "Show all". */
const FIRST = 12;
/** How many more found items one press shows. */
const FOUND = 24;

const GRID: Record<Size, string> = {
  large: "grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] max-md:grid-cols-1",
  medium: "grid-cols-[repeat(auto-fill,minmax(13rem,1fr))] max-md:grid-cols-2",
  small: "grid-cols-[repeat(auto-fill,minmax(9.375rem,1fr))] max-md:grid-cols-2",
  none: "grid-cols-[repeat(auto-fill,minmax(18.75rem,1fr))] gap-2 max-md:grid-cols-1",
};

/** What stands for an item that has no picture. */
const SIGNS: Partial<Record<RendererKind, LucideIcon>> = {
  image: Image, svg: Image, video: Film, audio: Music, table: Table, parquet: Table, workbook: Table, html: Globe, jsx: AppWindow, vegalite: ChartColumn,
  graphviz: Workflow, d2: Workflow, excalidraw: PencilRuler, json: FileCode, ndjson: FileCode, code: FileCode,
};

function useWide(): boolean {
  const [wide, setWide] = useState(() => window.matchMedia("(min-width: 1000px)").matches);
  useEffect(() => {
    const query = window.matchMedia("(min-width: 1000px)");
    const look = () => setWide(query.matches);
    query.addEventListener("change", look);
    return () => query.removeEventListener("change", look);
  }, []);
  return wide;
}

const sectionId = (i: number) => `section-${i}`;

function goTo(i: number) {
  const heading = document.getElementById(sectionId(i));
  heading?.scrollIntoView({ block: "start" });
  heading?.focus({ preventScroll: true });
}

/** The page of a shared collection (#3530). */
export function SharedCollection({ page }: { page: SharedPage }) {
  const { sections } = page.collection!;
  const end = useLinkEnd(page.until);
  const wide = useWide();
  const [query, setQuery] = useState("");
  const many = sections.length > 1;
  const count = sections.reduce((n, s) => n + s.items.length, 0);
  const go = (i: number) => {
    setQuery("");
    requestAnimationFrame(() => goTo(i));
  };
  return (
    <>
      <HeaderEnd page={page} over={end.over} />
      <div className="flex min-w-0 flex-1 flex-col gap-3 px-5 pt-3.5 pb-1 max-md:px-3 max-md:pt-2.5 print:p-0">
        <SharedTitle page={page} end={end} facts={[page.sharedBy && <span key="who">Shared by {page.sharedBy}</span>, <span key="count">{plural(count, "item")}</span>]} />
        <SharedNotes page={page} end={end} />
        {sections.length === 0 ? <Nothing page={page} /> : <Contents page={page} count={count} beside={wide && many} query={query} onQuery={setQuery} onGo={go} />}
      </div>
      {!wide && many && !query.trim() && <GoToSection sections={sections} onGo={go} />}
    </>
  );
}

function Nothing({ page }: { page: SharedPage }) {
  return (
    <>
      <Folded text={page.description} most={600} />
      <Say icon={FolderOpen} title="There is nothing in it yet">{page.sharedBy || "Whoever shared it"} has not put anything in this collection yet.</Say>
    </>
  );
}

function Contents({ page, count, beside, query, onQuery, onGo }: { page: SharedPage; count: number; beside: boolean; query: string; onQuery: (q: string) => void; onGo: (i: number) => void }) {
  const { sections, cardSize } = page.collection!;
  const phone = useIsMobile();
  const found = useMemo(
    () => (query.trim() ? sections.flatMap((s) => s.items.filter((c) => matches(query, c, s.title ?? "")).map((card) => ({ card, section: s.title }))) : null),
    [query, sections],
  );
  const search = count > 8 && (
    <SearchInput type="search" aria-label="Find an item" placeholder="Find an item" value={query} onChange={(e) => onQuery(e.target.value)} className="w-full max-w-105 print:hidden" />
  );
  const most = (phone ? 240 : 600) / ((page.notice?.length ?? 0) > 200 ? 2 : 1);
  return (
    <div className={cn("grid flex-1 content-start gap-5", beside ? "grid-cols-[15rem_minmax(0,1fr)]" : "grid-cols-[minmax(0,1fr)]")}>
      {beside && <SectionList sections={sections} onGo={onGo}>{search}</SectionList>}
      <div className="grid min-w-0 content-start gap-3">
        <Folded text={page.description} most={most} />
        {!beside && search}
        {found
          ? <Found found={found} query={query} size={cardSize} onClear={() => onQuery("")} />
          : <div className="grid gap-6.5">{sections.map((s, i) => <Section key={i} at={i} section={s} size={cardSize} />)}</div>}
      </div>
    </div>
  );
}

/** The sections of a narrow page, in reach of a thumb. */
function GoToSection({ sections, onGo }: { sections: SharedSection[]; onGo: (i: number) => void }) {
  return (
    <div className="sticky bottom-0 z-10 border-t bg-card px-3 py-2 print:hidden">
      <DropdownMenu>
        <DropdownMenuTrigger asChild><Button type="button" variant="outline" className="w-full justify-start"><List aria-hidden />Go to a section<ChevronDown aria-hidden className="ml-auto" /></Button></DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="max-h-[60vh] overflow-y-auto">
          {sections.map((s, i) => (
            <DropdownMenuItem key={i} onSelect={() => setTimeout(() => onGo(i))}>
              <span className="min-w-0 flex-1 wrap-anywhere">{cut(s.title || "Items", 80)}</span><span className="text-muted-foreground">{plural(s.items.length, "item")}</span>
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

/** The sections beside the cards, with the one being read marked. */
function SectionList({ sections, onGo, children }: { sections: SharedSection[]; onGo: (i: number) => void; children: React.ReactNode }) {
  const [at, setAt] = useState(0);
  useEffect(() => {
    const look = () => {
      let now = 0;
      sections.forEach((_, i) => {
        const top = document.getElementById(sectionId(i))?.getBoundingClientRect().top;
        if (top !== undefined && top <= 120) now = i;
      });
      const last = window.scrollY > 4 && window.scrollY + window.innerHeight >= document.documentElement.scrollHeight - 4;
      setAt(last ? sections.length - 1 : now);
    };
    window.addEventListener("scroll", look, { passive: true });
    return () => window.removeEventListener("scroll", look);
  }, [sections]);
  return (
    <nav aria-label="Sections" className="sticky top-3 grid max-h-[calc(100vh-1.5rem)] content-start gap-2 self-start overflow-y-auto p-0.5 print:hidden">
      {children}
      <ul>
        {sections.map((s, i) => (
          <li key={i}>
            <Button type="button" variant="ghost" aria-current={i === at || undefined} onClick={() => onGo(i)} className="h-auto min-h-control w-full justify-between py-1.5 text-left font-normal aria-current:bg-selected aria-current:font-semibold">
              <span className="min-w-0 truncate">{s.title || "Items"}</span><span className="text-muted-foreground">{s.items.length}</span>
            </Button>
          </li>
        ))}
      </ul>
    </nav>
  );
}

/** A text written in Markdown, cut before a heading rather than in one. */
function Folded({ text = "", most }: { text?: string; most: number }) {
  const { shown, toggle } = useFold(text, most);
  if (!text) return null;
  return (
    <div className="max-w-205 min-w-0 wrap-anywhere">
      <Words text={shown === text ? shown : shown.replace(/\n+#+ [^]*$/, "…")} />
      {toggle("Show all of the text")}
    </div>
  );
}

function Section({ at, section, size }: { at: number; section: SharedSection; size: Size }) {
  const phone = useIsMobile();
  const [all, setAll] = useState(false);
  const { shown, toggle } = useFold(section.title ?? "", 110);
  const { items } = section;
  const id = sectionId(at);
  return (
    <section aria-labelledby={id} className="grid gap-3">
      {section.title
        ? <h2 id={id} tabIndex={-1} className="scroll-mt-3 text-lg font-bold wrap-anywhere outline-none">{shown} <span className="text-sm font-normal text-muted-foreground">{items.length}</span></h2>
        : <h2 id={id} tabIndex={-1} className="sr-only">Items</h2>}
      {toggle("Show the whole title")}
      <Folded text={section.description} most={phone ? 160 : 320} />
      <Cards items={all ? items : items.slice(0, FIRST)} deleted={section.deleted} size={size} />
      {items.length > FIRST && <div><Button type="button" variant="outline" onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(items.length)}`}</Button></div>}
    </section>
  );
}

function Cards({ items, deleted = 0, size }: { items: SharedCard[]; deleted?: number; size: Size }) {
  if (items.length + deleted === 0) return <p className="text-muted-foreground">Nothing in this section yet.</p>;
  return (
    <ul className={cn("grid gap-3.5", GRID[size])}>
      {items.map((card) => <Card key={card.url} card={card} size={size} />)}
      {deleted > 0 && (
        <li className="flex items-center gap-2 rounded-lg border border-dashed border-input p-3.5 text-muted-foreground">
          <Trash2 aria-hidden className="size-4.5 shrink-0" />{deleted === 1 ? "One item was deleted." : `${sayCount(deleted)} items were deleted.`}
        </li>
      )}
    </ul>
  );
}

function Card({ card, size, section }: { card: SharedCard; size: Size; section?: string }) {
  const [broken, setBroken] = useState(false);
  const bare = size === "none";
  const Sign = SIGNS[resolveRenderer({ contentType: card.contentType, fileName: card.name }).kind] ?? FileText;
  return (
    <li className="grid min-w-0">
      <a href={card.url} className={cn("group/card flex min-w-0 overflow-hidden rounded-lg border bg-card text-foreground no-underline hover:border-input", !bare && "flex-col")}>
        <span className={bare ? "py-3 pl-3 text-muted-foreground" : "grid aspect-video place-items-center overflow-hidden border-b bg-muted text-muted-foreground"}>
          {!bare && card.picture && !broken
            ? <img src={card.picture} alt="" loading="lazy" onError={() => setBroken(true)} className="size-full object-cover object-top" />
            : <Sign aria-hidden className={bare ? "size-5" : "size-8"} />}
        </span>
        <span className="grid min-w-0 content-start gap-0.5 px-3 py-2.5">
          <b className="line-clamp-2 font-semibold wrap-anywhere group-hover/card:underline">{card.name}</b>
          <span className="text-sm text-muted-foreground">{kindOf(card.contentType, card.name)}{section && `, in ${cut(section, 40)}`}</span>
          {card.description && <span className="line-clamp-2 text-sm wrap-anywhere text-muted-foreground">{card.description}</span>}
        </span>
      </a>
    </li>
  );
}

function Found({ found, query, size, onClear }: { found: { card: SharedCard; section?: string }[]; query: string; size: Size; onClear: () => void }) {
  const [most, setMost] = useState(FOUND);
  const list = useRef<HTMLUListElement>(null);
  if (found.length === 0) {
    return <div role="status"><Say icon={Search} title="Nothing found" actions={<Button type="button" variant="outline" onClick={onClear}>Clear the search</Button>}>No item matches “{query.trim().slice(0, 60)}”.</Say></div>;
  }
  const more = () => {
    const next = most;
    setMost(most + FOUND);
    requestAnimationFrame(() => list.current?.querySelectorAll("a")[next]?.focus());
  };
  return (
    <section aria-label="Found" className="grid gap-3">
      <h2 className="text-lg font-bold"><span role="status">{plural(found.length, "item")} found</span></h2>
      <ul ref={list} className={cn("grid gap-3.5", GRID[size])}>{found.slice(0, most).map(({ card, section }, i) => <Card key={i} card={card} section={section} size={size} />)}</ul>
      {found.length > most && <div><Button type="button" variant="outline" onClick={more}>Show {Math.min(FOUND, found.length - most)} more</Button></div>}
    </section>
  );
}
