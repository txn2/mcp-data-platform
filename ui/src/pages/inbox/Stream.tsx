import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";

import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { sayMomentInFull, sayWhen, sayCount } from "@/lib/values";

// The parts of the lists that are read like mail: Recent, General and
// Notifications.

/** The box to search in, no wider than it needs to be. */
export function StreamSearch({ label, value, onChange }: { label: string; value: string; onChange: (text: string) => void }) {
  return <SearchInput type="search" aria-label={label} placeholder={label} value={value} onChange={(e) => onChange(e.target.value)} maxLength={200} className="w-full md:max-w-95" />;
}

export const StreamRows = ({ label, children }: { label: string; children: ReactNode }) => (
  <ul aria-label={label} className="grid grid-cols-[minmax(0,1fr)] rounded-lg border bg-card px-1.5 py-1">{children}</ul>
);

const BOX = "group flex w-full min-w-0 items-start gap-2.5 rounded-md px-2 py-2.5 text-left outline-none";

/** One line of mail: what it is, whether it is new, what it says, and what it came from. */
export function StreamRow({ icon: Icon, fresh, freshWord, title, at, text, facts, href, away, onOpen, aside }: {
  icon: LucideIcon;
  fresh?: boolean;
  /** What the dot means: "New to you". */
  freshWord: string;
  title: ReactNode;
  at: string;
  text?: ReactNode;
  facts: ReactNode;
  /** Left out where there is nothing to open. */
  href?: string;
  /** It opens somewhere else, in a new tab. */
  away?: boolean;
  onOpen?: () => void;
  /** A button of its own beside the row. */
  aside?: ReactNode;
}) {
  const moment = new Date(at);
  const inside = (
    <>
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="flex min-w-0 items-start gap-2">
          <span className={`min-w-0 flex-1 wrap-anywhere ${fresh ? "font-semibold" : "font-medium"} ${href ? "group-hover:text-link group-hover:underline" : ""}`}>
            {fresh && <><i aria-hidden className="mr-1.5 inline-block size-2 rounded-full bg-primary align-middle" /><span className="sr-only">{freshWord}. </span></>}
            {title}
          </span>
          <time dateTime={at} title={sayMomentInFull(moment)} className="shrink-0 pt-0.5 text-xs whitespace-nowrap text-muted-foreground">{sayWhen(moment)}</time>
        </span>
        {text && <span className="line-clamp-2 wrap-anywhere text-soft-foreground">{text}</span>}
        <span className="flex min-w-0 flex-wrap items-center gap-x-1.5 text-xs wrap-anywhere text-muted-foreground">{facts}</span>
      </span>
    </>
  );
  const link = `${BOX} hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring`;
  return (
    <li className="flex min-w-0 items-start border-b last:border-b-0">
      {href ? <a href={href} {...(away ? { target: "_blank", rel: "noopener noreferrer", onClick: onOpen } : { onClick: openHere(onOpen) })} className={link}>{inside}</a> : <div className={BOX}>{inside}</div>}
      {aside && <span className="shrink-0 pt-1 pr-1">{aside}</span>}
    </li>
  );
}

interface Reading {
  isError: boolean;
  isLoading: boolean;
  isFetchingNextPage: boolean;
  isFetchNextPageError: boolean;
  hasNextPage: boolean;
  refetch: () => unknown;
  fetchNextPage: () => unknown;
}

/** The rows, or why there are none, and the way to more of them. */
export function StreamBody({ what, still, read, shown, total, empty, step, children }: { what: string; still?: string; read: Reading; shown: number; total: number; empty: ReactNode; step: number; children: ReactNode }) {
  if (shown === 0 && read.isError) return <NotLoaded what={what} still={still} onRetry={() => void read.refetch()} />;
  if (read.isLoading) return <Loading label={`Loading ${what.toLowerCase()}`}><LoadingRows rows={6} /></Loading>;
  if (shown === 0) return <>{empty}</>;
  return (
    <>
      {children}
      {read.hasNextPage && (
        <div className="flex flex-wrap items-center gap-2.5">
          <Button type="button" variant="outline" busy={read.isFetchingNextPage && "Loading…"} onClick={() => void read.fetchNextPage()}>Show {Math.min(step, total - shown)} more</Button>
          <span className="text-xs text-muted-foreground">{sayCount(shown)} of {sayCount(total)}</span>
          {read.isFetchNextPageError && <span role="alert" className="text-destructive">More could not be loaded. Try again.</span>}
        </div>
      )}
    </>
  );
}
