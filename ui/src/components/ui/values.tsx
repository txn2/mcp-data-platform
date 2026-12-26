import * as React from "react";
import { Ban, Bot, Boxes, Check, Copy, Lock, User, Users, Zap, type LucideIcon } from "lucide-react";

import { useCopy } from "@/lib/useCopy";
import { isUnconfirmed, personColor, personInitials, sayAddress, sayPerson } from "@/lib/person";
import { plural, sayCount, sayMomentInFull, sayWhen, shortId } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Hint } from "./hint";

const PRESSED = "inline-flex max-w-full min-w-0 cursor-pointer items-center gap-1.25 rounded-sm text-left outline-none hover:text-link focus-visible:ring-2 focus-visible:ring-ring max-md:min-h-11 max-md:relative max-md:after:absolute max-md:after:left-1/2 max-md:after:h-11 max-md:after:w-full max-md:after:min-w-11 max-md:after:-translate-x-1/2 max-md:after:content-['']";
const DOTTED = "underline decoration-input decoration-dotted underline-offset-3";

/** A value with more behind it: point at it, reach it by keyboard, or touch it. */
function Behind({ text, children, className }: { text: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <Hint text={text}>
      <button type="button" className={cn(PRESSED, className)}>{children}</button>
    </Hint>
  );
}

/** A moment: how long ago for a week, then the day. The full date is one touch away. */
export function When({ at, now, className }: { at: string | Date; now?: Date; className?: string }) {
  const [clock, setClock] = React.useState(() => new Date());
  // Another moment is measured from now: what just happened is not "in a moment".
  const [measured, setMeasured] = React.useState(at);
  if (String(measured) !== String(at)) {
    setMeasured(at);
    setClock(new Date());
  }
  React.useEffect(() => {
    const tick = setInterval(() => setClock(new Date()), 60_000);
    return () => clearInterval(tick);
  }, []);
  const moment = typeof at === "string" ? new Date(at) : at;
  if (Number.isNaN(moment.getTime())) return <Gap kind="unknown" why="The stored date is not valid." />;
  return (
    <Behind text={sayMomentInFull(moment)} className={className}>
      <time dateTime={moment.toISOString()} className={DOTTED}>{sayWhen(moment, now ?? clock)}</time>
    </Behind>
  );
}

/** A number. Above a million it is short, with the whole of it behind. */
export function Count({ n }: { n: number }) {
  if (n < 1e6) return <>{sayCount(n)}</>;
  return <Behind text={n.toLocaleString("en-US")} className={DOTTED}>{sayCount(n)}</Behind>;
}

type GapKind = "never" | "none" | "unknown" | "hidden";

/**
 * Nothing to show, and which nothing: it has not happened, nobody filled it in,
 * it could not be found out, or the reader may not see it. Counted and none is
 * the number 0.
 */
export function Gap({ kind, children, why }: { kind: GapKind; children?: React.ReactNode; why?: React.ReactNode }) {
  const words = children ?? { never: "Never", none: "None", unknown: "Unknown", hidden: "Hidden" }[kind];
  const text = (
    <span className="inline-flex items-center gap-1 text-muted-foreground wrap-anywhere">
      {kind === "hidden" && <Lock className="size-3.25 shrink-0" aria-hidden />}
      <span className={cn(why && DOTTED)}>{words}</span>
    </span>
  );
  return why ? <Behind text={why}>{text}</Behind> : text;
}

/** An identifier: both its ends, whole when pointed at, copied with one press. */
export function CopyId({ id, what, whole = false }: { id: string; /** "the run’s identifier" */ what: string; whole?: boolean }) {
  const { copied, copy, reset } = useCopy();
  const kept = React.useRef<HTMLInputElement>(null);
  React.useEffect(() => {
    if (copied === "no") kept.current?.select();
  }, [copied]);
  if (copied === "no") {
    return (
      <span className="inline-grid max-w-full gap-1">
        <input ref={kept} readOnly value={id} aria-label={what} onBlur={reset} className="h-field w-80 max-w-full rounded-sm border border-input bg-card px-2.5 font-mono text-field" />
        <span role="status" className="text-xs text-muted-foreground">The text could not be copied automatically. It is selected, so you can copy it manually.</span>
      </span>
    );
  }
  const shown = whole ? id : shortId(id);
  return (
    <>
      <Hint text={<span className="font-mono break-all">{id}</span>} describes={false} touch={false}>
        <button type="button" aria-label={copied ? `Copied, ${what}` : `${shown}, ${what}. Copy it: ${id}`} className={cn(PRESSED, "font-mono text-code")} onClick={() => copy(id)}>
          {copied ? <><Check className="size-3.5 shrink-0 text-ok" aria-hidden /><span className="font-sans">Copied</span></> : <><span className="min-w-0 truncate">{shown}</span><Copy className="size-3.5 shrink-0 text-muted-foreground" aria-hidden /></>}
        </button>
      </Hint>
      <span role="status" className="sr-only">{copied ? "Copied" : ""}</span>
    </>
  );
}

const SIZES = { small: "size-5 text-[length:9.5px] [&_svg]:size-3", large: "size-7.5 text-[length:11.5px] [&_svg]:size-4" };

/** The round picture of a person, by their initials. */
export function PersonPicture({ name, email, size = "small", className }: { name?: string; email: string; size?: "small" | "large"; className?: string }) {
  return (
    <span aria-hidden className={cn("inline-flex shrink-0 items-center justify-center rounded-full font-semibold text-person select-none", SIZES[size], className)} style={{ background: `hsl(var(--person-${personColor(email)}))` }}>
      {personInitials(name, email)}
    </span>
  );
}

/** The square picture of whoever is not a person. */
export function KindPicture({ icon: Icon, size = "small" }: { icon: LucideIcon; size?: "small" | "large" }) {
  return <span aria-hidden className={cn("inline-flex shrink-0 items-center justify-center rounded-md bg-muted text-soft-foreground", SIZES[size])}><Icon /></span>;
}

export interface WhoProps {
  name?: string;
  email?: string;
  /** person, unless it is something else that acts. */
  kind?: "person" | "guest" | "invited" | "left" | "deleted" | "persona" | "automation" | "assistant" | "portal";
  you?: boolean;
  /** Set where two people share the name: the address is added. */
  showEmail?: boolean;
  /** How many people have the persona. */
  people?: number;
  size?: "small" | "large";
  className?: string;
}

const OTHERS: Partial<Record<NonNullable<WhoProps["kind"]>, LucideIcon>> = { guest: User, invited: User, deleted: User, persona: Users, automation: Zap, assistant: Bot, portal: Boxes };

const DETAIL: Record<NonNullable<WhoProps["kind"]>, (who: WhoProps, address: string) => string> = {
  person: ({ name }, address) => (name && !isUnconfirmed(address) ? address : ""),
  guest: () => "Guest",
  invited: () => "Invited, has not signed in",
  left: () => "Left",
  deleted: () => "",
  persona: ({ people }) => (people === undefined ? "" : plural(people, "person", "people")),
  automation: ({ email }) => (email ? `Automation, for ${sayPerson("", email)}` : "Automation"),
  assistant: (_, address) => (address ? `${sayAddress(address)}, with an assistant` : "With an assistant"),
  portal: () => "",
};

function whoName({ kind, name, email, you }: WhoProps): React.ReactNode {
  if (kind === "deleted") return <span className="text-muted-foreground">Deleted user</span>;
  if (kind === "portal") return "This portal";
  if (you) return "You";
  return <bdi>{sayPerson(name, email ?? "") || "Unknown"}</bdi>;
}

/** Whoever did something: a person, a persona, an automation or an assistant. */
export function Who(props: WhoProps) {
  const { name, email = "", kind = "person", size, className } = props;
  const other = OTHERS[kind];
  const detail = DETAIL[kind](props, (props.showEmail && email) || "");
  return (
    <span className={cn("inline-flex max-w-full min-w-0 items-start gap-1.75", className)}>
      {other ? <KindPicture icon={other} size={size} /> : <PersonPicture name={name} email={email || name || "?"} size={size} />}
      <span className="grid min-w-0">
        <span className="wrap-anywhere">{whoName(props)}</span>
        {detail && <span className="text-xs text-muted-foreground wrap-anywhere">{detail}</span>}
      </span>
    </span>
  );
}

/** A link to something in the portal, or what is known when it cannot be opened. */
export function ItemLink({ icon: Icon, name, href, onOpen, state }: { icon?: LucideIcon; name: string; href: string; onOpen?: () => void; state?: "deleted" | "closed" }) {
  if (state) {
    const Sign = state === "deleted" ? Ban : Lock;
    return (
      <span className="inline-flex max-w-full min-w-0 items-center gap-1 text-muted-foreground">
        <Sign className="size-3.25 shrink-0" aria-hidden />
        <span className="min-w-0 wrap-anywhere">{state === "deleted" ? <>“<bdi>{name}</bdi>”, deleted</> : "Item without access"}</span>
      </span>
    );
  }
  const open = (e: React.MouseEvent) => {
    // A new tab or window is the browser's to open.
    if (!onOpen || e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    onOpen();
  };
  return (
    <a href={href} onClick={open} className={cn(PRESSED, "text-link hover:underline")}>
      {Icon && <Icon className="size-3.5 shrink-0" aria-hidden />}
      <bdi className="min-w-0 wrap-anywhere">{name}</bdi>
    </a>
  );
}

/** Words people chose themselves. Each opens everything with that tag. */
export function TagList({ tags, onOpen, limit = 6 }: { tags: string[]; onOpen?: (tag: string) => void; limit?: number }) {
  const [all, setAll] = React.useState(false);
  if (tags.length === 0) return <Gap kind="none">No tags</Gap>;
  const chip = "inline-flex max-w-65 min-w-0 items-center rounded-sm border bg-muted px-1.75 py-0.5 text-xs max-md:min-h-11 max-md:min-w-11 max-md:justify-center";
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-1.5">
      {(all ? tags : tags.slice(0, limit)).map((tag) => (onOpen
        ? <button key={tag} type="button" className={cn(chip, "cursor-pointer outline-none hover:border-input focus-visible:ring-2 focus-visible:ring-ring")} onClick={() => onOpen(tag)}><bdi className="truncate max-md:whitespace-normal">{tag}</bdi></button>
        : <span key={tag} className={chip}><bdi className="truncate max-md:whitespace-normal">{tag}</bdi></span>))}
      {tags.length > limit && <Button type="button" variant="link" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `${tags.length - limit} more`}</Button>}
    </span>
  );
}

/** Label and value in two columns: what is known about one thing. */
export function Facts({ children, className }: { children: React.ReactNode; className?: string }) {
  return <dl className={cn("grid border-t", className)}>{children}</dl>;
}

export function Fact({ label, children }: { label: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[6.5rem_minmax(0,1fr)] items-center gap-3 border-b py-2 md:grid-cols-[11rem_minmax(0,1fr)]">
      <dt className="text-muted-foreground wrap-anywhere">{label}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </div>
  );
}
