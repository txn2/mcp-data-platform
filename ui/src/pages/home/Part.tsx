import * as React from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { LucideIcon } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { sayMomentInFull, sayWhen } from "@/lib/values";

export type Go = (path: string) => void;

/** A link of the portal inside a line, such as "Open Inbox". */
export function PartLink({ to, onNavigate, children }: { to: string; onNavigate: Go; children: React.ReactNode }) {
  return <Button asChild variant="link" className="h-auto justify-self-start px-0 max-md:min-h-11"><a href={inBase(to)} onClick={openHere(() => onNavigate(to))}>{children}</a></Button>;
}

const heightKey = (title: string) => `portal-home-height:${title}`;

/** How high a part was when it was last here, so that it has that height while it loads and the parts below stay where they are. */
function heightOf(title: string): number | undefined {
  try {
    return Number(localStorage.getItem(heightKey(title))) || undefined;
  } catch {
    return undefined;
  }
}

function keepHeight(title: string, height: number) {
  try {
    localStorage.setItem(heightKey(title), String(height));
  } catch {
    // Storage is blocked: the part has its usual height while it loads.
  }
}

/**
 * One part of Home. Each is read by itself, so one that fails says so and
 * leaves the others. Trying again brings the cursor to its title.
 */
export function Part<T>({ title, count, link, query, still, more, children }: {
  title: string;
  count?: number;
  link?: React.ReactNode;
  query: Pick<UseQueryResult<T>, "data" | "isError" | "refetch">;
  /** What is so although it did not load. */
  still?: string;
  more?: React.ReactNode;
  children: (data: T) => React.ReactNode;
}) {
  const heading = React.useRef<HTMLHeadingElement>(null);
  const id = React.useId();
  const { data } = query;
  const body = React.useRef<HTMLDivElement>(null);
  const [height] = React.useState(() => heightOf(title));
  React.useEffect(() => {
    if (data !== undefined && body.current) keepHeight(title, body.current.offsetHeight);
  }, [data, title]);
  const again = () => {
    heading.current?.focus();
    void query.refetch();
  };
  return (
    <section aria-labelledby={id} className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-1 rounded-lg border bg-card px-3.5 py-3">
      <div className="flex min-h-7 items-center justify-between gap-3">
        <h2 ref={heading} tabIndex={-1} className="flex items-center gap-1.5 font-semibold outline-none">
          <span id={id}>{title}</span>
          {count ? <Badge variant="muted" className="font-semibold text-foreground">{count > 99 ? "99+" : count}</Badge> : null}
        </h2>
        {link}
      </div>
      <div ref={body} className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-1" style={data === undefined && !query.isError ? { height } : undefined}>
      {data !== undefined && children(data)}
      {data === undefined && (query.isError
        ? <NotLoaded small what={title} still={still} onRetry={again} />
        : <Loading label={`Loading ${title.toLowerCase()}`} onRestart={again}><LoadingRows rows={Math.max(1, Math.round((height ?? 150) / 54))} /></Loading>)}
      {data !== undefined && more}
      </div>
    </section>
  );
}

export const Rows = ({ children, ref }: { children: React.ReactNode; ref?: React.Ref<HTMLUListElement> }) => <ul ref={ref} className="-mx-1.5 grid grid-cols-[minmax(0,1fr)]">{children}</ul>;
export const Nothing = ({ children }: { children: React.ReactNode }) => <p className="py-1.5 text-muted-foreground">{children}</p>;

const BOX = "flex w-full min-w-0 items-start gap-2.5 rounded-md px-1.5 py-1.75 max-md:min-h-11 max-md:py-2.5";
const LINKED = `group ${BOX} text-foreground outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring`;
const TONES = { ok: "text-ok", bad: "text-destructive" };

interface InsideProps {
  icon: LucideIcon;
  /** Colors the picture: ok where the last run went well, bad where something failed. */
  tone?: keyof typeof TONES;
  name: string;
  line: React.ReactNode;
  note?: React.ReactNode;
  /** What stands at the right of a row. */
  end?: React.ReactNode;
}

/** What a row shows: a picture, a name on up to two lines, and what is to know about it. */
function Inside({ icon: Icon, tone, name, line, note, end }: InsideProps) {
  return (
    <>
      <Icon aria-hidden className={cn("mt-0.5 size-4 shrink-0", tone ? TONES[tone] : "text-muted-foreground")} />
      <span className="grid min-w-0 flex-1 gap-0.5">
        <bdi className="line-clamp-2 font-semibold wrap-anywhere group-hover:text-link group-hover:underline">{name}</bdi>
        <span className="line-clamp-2 text-sm text-muted-foreground wrap-anywhere">{line}</span>
        {note}
      </span>
      {end !== undefined && end !== null && <span className="max-w-[42%] shrink-0 text-right text-sm text-muted-foreground wrap-anywhere">{end}</span>}
    </>
  );
}

/** A moment at the right of a row, such as "4 min ago". */
export function At({ at }: { at: string }) {
  const moment = new Date(at);
  return <time dateTime={at} title={sayMomentInFull(moment)}>{sayWhen(moment)}</time>;
}

/**
 * A row that opens something. The whole of it is the link, so that it opens in
 * a new tab too; `action` is a button beside it. `at` is a moment shown at the
 * right, after what `end` says.
 */
export function Row({ at, end, action, to, onNavigate, ...inside }: InsideProps & { at?: string; action?: React.ReactNode; to: string; onNavigate: Go }) {
  return (
    <li className="flex min-w-0 items-center">
      <a href={inBase(to)} onClick={openHere(() => onNavigate(to))} className={LINKED}>
        <Inside {...inside} end={at ? <>{end}{end ? " " : null}<At at={at} /></> : end} />
      </a>
      {action}
    </li>
  );
}

/** A row that goes to another website, or nowhere while there is nothing to open. */
export function OutsideRow({ href, ...inside }: InsideProps & { href?: string }) {
  if (!href) return <li className={BOX}><Inside {...inside} /></li>;
  return (
    <li>
      <a href={href} target="_blank" rel="noopener noreferrer" className={LINKED}>
        <Inside {...inside} />
      </a>
    </li>
  );
}

/** The first of many, and a button for the rest. The cursor goes to the first new one, and back to the button. */
export function Folded<T>({ items, first, show }: { items: T[]; first: number; show: (item: T) => React.ReactNode }) {
  const [all, setAll] = React.useState(false);
  const list = React.useRef<HTMLUListElement>(null);
  const turn = () => {
    setAll(!all);
    if (!all) setTimeout(() => list.current?.querySelectorAll<HTMLElement>("li a")[first]?.focus());
  };
  return (
    <>
      <Rows ref={list}>{items.slice(0, all ? undefined : first).map(show)}</Rows>
      {items.length > first && <Button type="button" variant="link" aria-expanded={all} className="h-auto justify-self-start px-0 max-md:min-h-11" onClick={turn}>{all ? "Show fewer" : `Show ${items.length - first} more`}</Button>}
    </>
  );
}
