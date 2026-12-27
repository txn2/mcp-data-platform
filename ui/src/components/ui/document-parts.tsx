import * as React from "react";
import { ChevronDown, ChevronUp, Copy, Search, X } from "lucide-react";

import { useCopy } from "@/lib/useCopy";
import { cn } from "@/lib/utils";
import { sayCount } from "@/lib/values";
import { Button, IconButton } from "./button";
import { boxClass } from "./field";

/** The frame of a text shown in a page: its name, how much it is, what can be done with it. */
export function DocumentCard({ title, sub, tools, titleRef, bare = false, className, children }: {
  title: string;
  /** Inside a window that already has the frame and the title. */
  bare?: boolean;
  sub?: React.ReactNode;
  tools?: React.ReactNode;
  titleRef?: React.Ref<HTMLHeadingElement>;
  className?: string;
  children: React.ReactNode;
}) {
  return (
    <section className={cn("grid w-full min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-2.5", !bare && "rounded-lg border bg-card p-3.5", className)}>
      <div className="flex flex-wrap items-start gap-x-3 gap-y-1.5">
        <div className="min-w-0 flex-[1_1_12.5rem]">
          {!bare && <h3 ref={titleRef} tabIndex={-1} className="text-base font-semibold wrap-anywhere outline-none">{title}</h3>}
          {sub && <div className="text-xs text-muted-foreground">{sub}</div>}
        </div>
        {tools && <div className="flex flex-wrap items-center gap-2">{tools}</div>}
      </div>
      {children}
    </section>
  );
}

/** A text as it was written, in a box that scrolls when it is long. */
export function TextBox({ label, children }: { /** "The text after the change" */ label: string; children: React.ReactNode }) {
  return <div role="region" aria-label={label} tabIndex={0} className="max-h-[60vh] overflow-y-auto rounded-md border px-3 py-2.5 leading-relaxed whitespace-pre-wrap wrap-anywhere outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring">{children}</div>;
}

/** Two or three ways to see the same thing, one of them chosen. */
export function ShowAs<V extends string>({ label, value, onChange, options, focus = false, className }: {
  /** What is chosen, for a screen reader. */
  label: string;
  value: V;
  onChange: (value: V) => void;
  options: { value: V; label: string }[];
  /** Takes the cursor when it appears, where choosing drew it anew. */
  focus?: boolean;
  className?: string;
}) {
  const name = React.useId();
  const chosen = React.useRef<HTMLInputElement>(null);
  React.useEffect(() => {
    if (focus) chosen.current?.focus();
  }, [focus]);
  return (
    <div role="radiogroup" aria-label={label} className={cn("flex w-fit shrink-0 overflow-hidden rounded-md border border-input", className)}>
      {options.map((o) => (
        <label key={o.value} className="flex h-control min-w-11 cursor-pointer items-center justify-center border-l border-l-border bg-card px-3 whitespace-nowrap first:border-l-0 has-checked:bg-selected has-checked:font-medium has-checked:text-link has-focus-visible:outline-2 has-focus-visible:outline-solid has-focus-visible:-outline-offset-2 has-focus-visible:outline-ring">
          <input ref={o.value === value ? chosen : undefined} type="radio" name={name} className="sr-only" checked={o.value === value} onChange={() => onChange(o.value)} />
          {o.label}
        </label>
      ))}
    </div>
  );
}

/** Copies a text, and gives it selected where the browser refuses. */
export function useCopyText(text: string, what: string, caption = "Copy") {
  const { copied, copy } = useCopy();
  const kept = React.useRef<HTMLTextAreaElement>(null);
  React.useEffect(() => {
    if (copied !== "no") return;
    kept.current?.focus();
    kept.current?.select();
  }, [copied]);
  const button = (
    <Button type="button" variant="ghost" done={copied === "yes" && "Copied"} aria-label={`${copied === "yes" ? "Copied" : caption}: ${what}`} onClick={() => copy(text)}>
      <Copy aria-hidden />{caption}
    </Button>
  );
  const refused = copied === "no" && (
    <div className="grid gap-2">
      <p role="status">The text could not be copied automatically. It is selected, so you can copy it manually.</p>
      <textarea ref={kept} readOnly rows={3} value={text} aria-label={`${what}, to copy`} className={cn(boxClass, "h-auto py-1.5 font-mono text-code")} />
    </div>
  );
  return { button, refused };
}

/** What a reader looks for in one text, and the place they are at. */
export interface FindState {
  open: boolean;
  words: string;
  at: number;
  /** Set once the reader has looked, so that the place is brought into view. */
  moved: number;
  show: (open: boolean) => void;
  look: (words: string) => void;
  step: (by: 1 | -1, count: number) => void;
}

export function useFind(shared?: FindState): FindState {
  const [state, set] = React.useState({ open: false, words: "", at: 0, moved: 0 });
  return shared ?? {
    ...state,
    show: (open) => set((s) => ({ ...s, open, words: "", at: 0 })),
    look: (words) => set((s) => ({ ...s, words, at: 0, moved: s.moved + 1 })),
    step: (by, count) => set((s) => (count ? { ...s, at: (s.at + by + count) % count, moved: s.moved + 1 } : s)),
  };
}

/** The button that opens the search in a text. It gets the cursor back when the search closes. */
export function FindButton({ find }: { find: FindState }) {
  const button = React.useRef<HTMLButtonElement>(null);
  const was = React.useRef(find.open);
  React.useEffect(() => {
    if (was.current && !find.open) button.current?.focus();
    was.current = find.open;
  }, [find.open]);
  return (
    <Button ref={button} type="button" variant="ghost" aria-expanded={find.open} onClick={() => find.show(!find.open)}>
      <Search aria-hidden />Find
    </Button>
  );
}

/** The search itself: Enter goes on, Shift and Enter back, Escape closes it. */
export function FindBar({ find, count, title, what }: { find: FindState; count: number; title: string; /** "a word" */ what: string }) {
  if (!find.open) return null;
  const key = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") {
      e.preventDefault();
      find.step(e.shiftKey ? -1 : 1, count);
    }
    if (e.key === "Escape") {
      // The window around it, if there is one, stays open.
      e.stopPropagation();
      e.preventDefault();
      find.show(false);
    }
  };
  const said = count ? `${sayCount(find.at + 1)} of ${sayCount(count)}` : "Not found";
  return (
    <div role="search" className="sticky pinned-top z-3 flex flex-wrap items-center gap-x-2 gap-y-1.5 bg-card py-1">
      <div className="relative min-w-0 flex-[1_1_100%] md:max-w-80 md:flex-[1_1_11rem]">
        <Search aria-hidden className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <input autoFocus type="search" className={cn(boxClass, "pl-8 [&::-webkit-search-cancel-button]:hidden")} placeholder={`Search ${what}`} aria-label={`Search ${what} in ${title}`} value={find.words} onChange={(e) => find.look(e.target.value)} onKeyDown={key} />
      </div>
      <span role="status" className="text-xs text-muted-foreground">{find.words && said}</span>
      <IconButton label="Previous result" disabled={!count} onClick={() => find.step(-1, count)}><ChevronUp aria-hidden /></IconButton>
      <IconButton label="Next result" disabled={!count} onClick={() => find.step(1, count)}><ChevronDown aria-hidden /></IconButton>
      <IconButton label="Close search" onClick={() => find.show(false)}><X aria-hidden /></IconButton>
    </div>
  );
}

/** A text with every place of the words marked, the one the reader is at more strongly. */
export function Marked({ text, places, at }: { text: string; places: { from: number; to: number }[]; at?: number }) {
  if (places.length === 0) return <>{text}</>;
  return (
    <>
      {places.map((p, i) => (
        <React.Fragment key={p.from}>
          {text.slice(places[i - 1]?.to ?? 0, p.from)}
          <mark className={cn("rounded-xs", p.from === at ? "bg-primary text-primary-foreground" : "bg-warn/25 text-inherit")}>{text.slice(p.from, p.to)}</mark>
        </React.Fragment>
      ))}
      {text.slice(places[places.length - 1]!.to)}
    </>
  );
}

/** Brings the marked row into view when the reader moves to another one. */
export function useInView(moved: unknown, center = false) {
  const row = React.useRef<HTMLDivElement>(null);
  const first = React.useRef(moved);
  React.useEffect(() => {
    if (first.current === moved) return;
    first.current = moved;
    row.current?.scrollIntoView({ block: center ? "center" : "nearest", inline: "nearest" });
  }, [moved, center]);
  return row;
}

