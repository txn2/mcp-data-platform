import * as React from "react";
import { CircleCheck, TriangleAlert } from "lucide-react";

import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Card } from "./card";
import { openHere } from "./list-name";

export interface Need {
  id: string;
  /** What waits, in bold. */
  title: React.ReactNode;
  text?: React.ReactNode;
  /** Something is wrong, and not only waiting. */
  trouble?: boolean;
  /** The one button that deals with it. */
  act: string;
  onAct: () => void;
}

const FEW = 2;

/** What waits for the reader, before everything else, with one button for each. */
export function NeedsYou({ needs }: { needs: Need[] }) {
  const [all, setAll] = React.useState(false);
  const list = React.useRef<HTMLUListElement>(null);
  React.useEffect(() => {
    if (all) list.current?.querySelectorAll<HTMLElement>("button")[FEW]?.focus();
  }, [all]);
  if (needs.length === 0) return null;
  return (
    <div role="group" aria-label="Needs attention" className="grid justify-items-start gap-1.5">
      <ul ref={list} className="grid w-full gap-1.5">
        {(all ? needs : needs.slice(0, FEW)).map((n) => {
          const Sign = n.trouble ? TriangleAlert : CircleCheck;
          return (
            <li key={n.id} className="flex items-center gap-2.5 rounded-lg bg-warn-surface py-1.5 pr-2 pl-3 max-md:flex-wrap max-md:py-2.5">
              <Sign aria-hidden className="size-4 shrink-0 text-warn" />
              <div className="min-w-0 flex-1 wrap-anywhere max-md:basis-[calc(100%-3rem)]"><b>{n.title}</b> {n.text}</div>
              <Button type="button" variant="outline" onClick={n.onAct}>{n.act}</Button>
            </li>
          );
        })}
      </ul>
      {!all && needs.length > FEW && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(true)}>{needs.length - FEW} more</Button>}
    </div>
  );
}

export interface DetailRow {
  id: string;
  title: React.ReactNode;
  text?: React.ReactNode;
  /** At the far end: when it was, or how much. */
  side?: React.ReactNode;
  href: string;
  onOpen?: () => void;
  trouble?: boolean;
}

/** Things that belong to this one, each of which opens. */
export function DetailRows({ rows, label }: { rows: DetailRow[]; label?: string }) {
  return (
    <ul aria-label={label}>
      {rows.map((r) => (
        <li key={r.id} className="border-b last:border-b-0">
          <a href={r.href} onClick={openHere(r.onOpen)} className="group/row flex min-h-14 items-center gap-3 rounded-sm py-1.5 outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring md:min-h-11.5">
            <span className="min-w-0 flex-1 wrap-anywhere">
              <span className={cn("block font-medium group-hover/row:text-link group-hover/row:underline", r.trouble && "text-destructive")}>
                {r.trouble && <TriangleAlert aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />}
                {r.title}
              </span>
              {r.text && <span className="block text-muted-foreground">{r.text}</span>}
            </span>
            {r.side && <span className="max-w-2/5 shrink-0 text-right text-muted-foreground">{r.side}</span>}
          </a>
        </li>
      ))}
    </ul>
  );
}

const SHOWN = 3;

/** Where this one is used, or what it makes: the first few, and the way to all of them. */
export function SideLinks({ title, links, onAll }: { title: string; links: { id: string; name: string; kind: string; href: string; onOpen?: () => void }[]; onAll?: () => void }) {
  if (links.length === 0) return null;
  const shown = onAll ? links.slice(0, SHOWN) : links;
  return (
    <SideCard>
      <h2 className="font-semibold">{title} <span className="font-normal text-muted-foreground">{links.length}</span></h2>
      {shown.map((l) => (
        <div key={l.id} className="flex min-w-0 items-center gap-2">
          <a href={l.href} onClick={openHere(l.onOpen)} className="flex min-w-0 items-center rounded-sm text-link outline-none wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">{l.name}</a>
          <span className="shrink-0 text-xs text-muted-foreground">{l.kind}</span>
        </div>
      ))}
      {links.length > shown.length && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={onAll}>Show all {links.length}</Button>}
    </SideCard>
  );
}

/** A box of facts beside the page. On a narrow screen it has no frame of its own. */
export function SideCard({ children }: { children: React.ReactNode }) {
  return <Card className="grid grid-cols-[minmax(0,1fr)] gap-2 px-3.5 py-2.5 in-data-folded:rounded-none in-data-folded:border-0 in-data-folded:border-t">{children}</Card>;
}
