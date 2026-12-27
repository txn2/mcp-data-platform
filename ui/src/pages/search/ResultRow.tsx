import { ExternalLink, Link as LinkIcon, type LucideIcon } from "lucide-react";

import { Marked } from "@/components/patterns/Marked";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";

/** Some results under one title. */
export function Card({ title, all, onAll, label, children }: { title?: string; label: string; all?: string; onAll?: () => void; children: React.ReactNode }) {
  return (
    <section aria-label={label} className="rounded-md border bg-card">
      {title && (
        <div className="flex min-h-10 items-center justify-between gap-2 px-3.5 pt-1.5">
          <h2 className="font-semibold">{title}</h2>
          {all && <Button variant="link" className="px-0" onClick={onAll}>{all}</Button>}
        </div>
      )}
      <ul className="divide-y">{children}</ul>
    </section>
  );
}

export const copy = (text: string) => void navigator.clipboard?.writeText(text);

/** What can be done with a result that has a page. */
const linkActions = (href: string): Action[] => [
  { id: "tab", label: "Open in a new tab", icon: ExternalLink, onSelect: () => void window.open(inBase(href), "_blank", "noopener") },
  { id: "link", label: "Copy link", icon: LinkIcon, onSelect: () => copy(new URL(inBase(href), window.location.origin).href) },
];

/** One result: its name, what or where it is, and the passage that matches. */
export function ResultRow({ icon: Icon, name, detail, more, words, href, actions = [], onNavigate }: {
  icon: LucideIcon;
  name: string;
  detail: string;
  more?: string;
  /** What was searched for, marked in the name and the passage. */
  words: string;
  /** Left out for what has no page. */
  href?: string;
  actions?: Action[];
  onNavigate: (path: string) => void;
}) {
  const inside = (
    <>
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="line-clamp-2 font-medium wrap-anywhere"><Marked text={name} find={words} /></span>
        <span className="block text-xs text-muted-foreground">{detail}</span>
        {more && <span className="line-clamp-2 text-soft-foreground wrap-anywhere"><Marked text={more} find={words} /></span>}
      </span>
    </>
  );
  const row = "flex min-w-0 flex-1 items-start gap-2.5 px-3.5 py-2.5 max-md:min-h-13";
  return (
    <li className="flex items-start gap-1 pr-1.5">
      {href ? (
        <a
          href={inBase(href)}
          className={cn(row, "rounded-md outline-none hover:bg-accent focus-visible:outline-2 focus-visible:outline-solid focus-visible:-outline-offset-2 focus-visible:outline-ring")}
          onClick={openHere(() => onNavigate(href))}
        >
          {inside}
        </a>
      ) : <div className={row}>{inside}</div>}
      <span className="pt-1.5"><ActionMenu label={`More actions for ${name}`} groups={[[...(href ? linkActions(href) : []), ...actions]]} /></span>
    </li>
  );
}
