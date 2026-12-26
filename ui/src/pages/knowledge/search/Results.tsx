import { useState, type MouseEvent, type ReactNode } from "react";
import { AtSign, Database, ExternalLink, Link as LinkIcon } from "lucide-react";

import { MOST_FOUND, type Found, type FoundKind } from "@/api/portal/hooks/knowledgeSearch";
import { useNames } from "@/api/portal/hooks/names";
import { Marked } from "@/components/patterns/Marked";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { copyLink, copyText } from "@/lib/copyLink";
import { catalogHref } from "@/lib/entityRefs";
import { inBase } from "@/lib/inApp";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { useAuthStore } from "@/stores/auth";
import type { Navigate } from "../parts/KnowledgeFrame";
import { KIND, pictureOf, placeOf, sayStatus } from "./kinds";
import { NoPage } from "./NoPage";
import type { Search } from "./useAsked";

const STEP = 10;
const OF_EACH = 4;
const TABLES_SHOWN = 2;
const CARD = "rounded-md border bg-card px-3.5 md:px-4";

interface RowProps {
  found: Found;
  nameOf: (email: string) => string;
  onInfo: (found: Found) => void;
  onNavigate: Navigate;
}

const plainClick = (e: MouseEvent) => !(e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0);

/** A link of the page that stays a link: it opens in a new tab where the reader asks for one. */
function Go({ path, className, onNavigate, children }: { path: string; className?: string; onNavigate: Navigate; children: ReactNode }) {
  const open = (e: MouseEvent) => {
    if (!plainClick(e)) return;
    e.preventDefault();
    onNavigate(path);
  };
  return <a href={inBase(path)} onClick={open} className={cn("rounded-sm text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring max-md:inline-flex max-md:min-h-11 max-md:min-w-11 max-md:items-center", className)}>{children}</a>;
}

const FROM: Partial<Record<FoundKind, string>> = { insight: "Reported by", feedback: "From" };

function Facts({ found, nameOf, onNavigate }: Pick<RowProps, "found" | "nameOf" | "onNavigate">) {
  const by = found.by && found.kind !== "memory" && `${FROM[found.kind] ?? "By"} ${nameOf(found.by)}`;
  return (
    <div className="flex flex-wrap items-center gap-x-3.5 gap-y-0.5 text-muted-foreground *:wrap-anywhere">
      <span>{KIND[found.kind].one}</span>
      {found.place && <bdi>{found.place}</bdi>}
      {by && <span>{by}</span>}
      {found.changed_at && <When at={found.changed_at} />}
      {found.tables.length > 0 && <span className="flex flex-wrap items-center gap-x-1.5">About {found.tables.slice(0, TABLES_SHOWN).map((t) => <Go key={t.reference} path={catalogHref(t.reference)!} onNavigate={onNavigate} className="font-medium">{t.name}</Go>)}</span>}
    </div>
  );
}

function actionsOf(found: Found, path: string | null): Action[] {
  return [
    ...(path ? [
      { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(inBase(path), "_blank", "noopener") },
      { id: "link", label: "Copy link", icon: LinkIcon, onSelect: () => copyLink(inBase(path)) },
    ] : []),
    ...(found.reference ? [{ id: "ref", label: "Copy reference", hint: "Paste it into a chat to point the assistant to this item", icon: AtSign, onSelect: () => copyText(found.reference!, "The reference") }] : []),
  ];
}

function Row({ found, nameOf, onInfo, onNavigate }: RowProps) {
  const isAdmin = useAuthStore((s) => s.isAdmin());
  const path = placeOf(found, isAdmin);
  const Icon = pictureOf(found);
  const status = sayStatus(found);
  const name = <Marked text={found.name} find={found.words} />;
  const more: Action[][] = [found.tables.slice(0, TABLES_SHOWN).map((t) => ({ id: t.reference, label: `Open table ${t.name}`, icon: Database, onSelect: () => onNavigate(catalogHref(t.reference)!) })), actionsOf(found, path)].filter((g) => g.length > 0);
  return (
    <li className="flex items-start gap-2.5 border-b py-2.5 last:border-b-0">
      <Icon aria-hidden className="mt-0.5 size-4.5 shrink-0 text-muted-foreground max-md:mt-3" />
      <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-0.5">
        <div className="flex flex-wrap items-center gap-x-2.5">
          {path
            ? <Go path={path} onNavigate={onNavigate} className="font-medium wrap-anywhere"><bdi className="line-clamp-3">{name}</bdi></Go>
            : <Button type="button" variant="link" className="h-auto justify-start px-0 text-left font-medium whitespace-normal wrap-anywhere max-md:min-h-11" aria-haspopup="dialog" onClick={() => onInfo(found)}><bdi className="line-clamp-3">{name}</bdi></Button>}
          {status && <Status word={status} />}
        </div>
        {found.text && <p className={cn("line-clamp-3 wrap-anywhere", found.kind === "call" && "font-mono text-code")}><Marked text={found.text} find={found.words} /></p>}
        {found.matched.length > 0 && <p className="line-clamp-2 text-soft-foreground wrap-anywhere">{found.matched.join(" · ")}</p>}
        <Facts found={found} nameOf={nameOf} onNavigate={onNavigate} />
      </div>
      {more.length > 0 && <ActionMenu label={`More actions for ${found.name}`} groups={more} />}
    </li>
  );
}

const keyOf = (f: Found) => `${f.kind}:${f.id}`;

/** All of them in one order: what fits best is first, whatever it is. */
function Best({ items, row }: { items: Found[]; row: (f: Found) => ReactNode }) {
  const [limit, setLimit] = useState(STEP);
  const left = items.length - limit;
  return (
    <section aria-label="Results" className={CARD}>
      <ul>{items.slice(0, limit).map(row)}</ul>
      {left > 0 && <div className="border-t py-2.5"><Button type="button" variant="outline" onClick={() => setLimit(limit + STEP)}>Show {Math.min(STEP, left)} more</Button></div>}
      {left <= 0 && items.length >= MOST_FOUND && <p className="border-t py-2.5 text-muted-foreground">These are the {MOST_FOUND} best results. Add a word or select a type to narrow the search.</p>}
    </section>
  );
}

/** One kind under the other, the kind with the best result first. */
function ByKind({ items, row }: { items: Found[]; row: (f: Found) => ReactNode }) {
  const [open, setOpen] = useState<FoundKind[]>([]);
  return [...new Set(items.map((f) => f.kind))].map((kind) => {
    const all = items.filter((f) => f.kind === kind);
    return (
      <section key={kind} aria-labelledby={`kind-${kind}`} className={CARD}>
        <h2 id={`kind-${kind}`} className="pt-3 pb-1 font-semibold">{KIND[kind].many} <span className="font-normal text-muted-foreground">{sayCount(all.length)}</span></h2>
        <ul>{(open.includes(kind) ? all : all.slice(0, OF_EACH)).map(row)}</ul>
        {all.length > OF_EACH && !open.includes(kind) && <div className="border-t py-1.5"><Button type="button" variant="link" className="px-0" onClick={() => setOpen([...open, kind])}>Show all {all.length}</Button></div>}
      </section>
    );
  });
}

/** What was found. A result opens in one step, and what has no page still says what it is. */
export function Results({ search, items, onNavigate }: { search: Search; items: Found[]; onNavigate: Navigate }) {
  const [info, setInfo] = useState<Found | null>(null);
  const names = useNames(items.map((f) => f.by));
  const row = (f: Found) => <Row key={keyOf(f)} found={f} nameOf={(email) => names[email.toLowerCase()] ?? email} onInfo={setInfo} onNavigate={onNavigate} />;
  return (
    <>
      {search.asked.by === "kind" ? <ByKind items={items} row={row} /> : <Best key={JSON.stringify(search.asked)} items={items} row={row} />}
      <NoPage found={info} onClose={() => setInfo(null)} />
    </>
  );
}
