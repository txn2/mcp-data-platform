import { useEffect, useId, useRef, useState, type RefObject } from "react";
import { Search } from "lucide-react";
import { Marked } from "@/components/patterns/Marked";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { cn } from "@/lib/utils";
import { rememberSearch, useSearched } from "@/pages/search/lately";
import { useAuthStore } from "@/stores/auth";
import { resultsPath, useFound, type Found, type FindRow } from "./rows";

export const onMac = () => /Mac|iPhone|iPad/.test(navigator.platform);

interface Props {
  /** The search field, for the shortcut to reach. */
  field: RefObject<HTMLInputElement | null>;
  onGo: (path: string) => void;
  /** On a phone the field and its list are the whole screen, always open. */
  full?: boolean;
  onDone?: () => void;
}

/** Everything the field and its list share: what is typed, what is marked, and what a choice does. */
function useFinding({ full, onGo, onDone }: Omit<Props, "field">) {
  const who = useAuthStore((s) => s.user?.user_id ?? "");
  const [typed, setTyped] = useState("");
  const [open, setOpen] = useState(Boolean(full));
  const [at, setAt] = useState(-1);
  const searched = useSearched(who);
  const found = useFound(typed, open, searched.words);
  const rows = found.groups.flatMap((g) => g.rows);

  const close = () => {
    setAt(-1);
    if (!full) setOpen(false);
  };
  const choose = (row: FindRow) => {
    if (row.words) rememberSearch(who, row.words);
    else if (typed.trim()) rememberSearch(who, typed);
    setTyped("");
    close();
    onDone?.();
    onGo(row.words ? resultsPath(row.words) : row.href!);
  };
  const type = (next: string) => {
    setTyped(next);
    setOpen(true);
    // The first line is ready for Enter as soon as something is typed.
    setAt(next.trim() ? 0 : -1);
  };
  const show = () => {
    if (open) return;
    searched.reread();
    setOpen(true);
  };
  return { typed, type, open, show, close, choose, found, rows, at: Math.min(at, rows.length - 1), setAt, forget: searched.words.length > 0 ? searched.forget : undefined };
}

type Finding = ReturnType<typeof useFinding>;

const KEYS: Record<string, (e: React.KeyboardEvent, f: Finding, full: boolean) => void> = {
  ArrowDown: (e, f) => step(e, f, 1),
  ArrowUp: (e, f) => step(e, f, -1),
  Enter: (e, f) => {
    const row = f.open ? f.rows[f.at] : undefined;
    if (!row) return;
    e.preventDefault();
    f.choose(row);
  },
  // The first Escape clears what was typed, the next one closes the list.
  Escape: (e, f, full) => {
    if (f.typed) {
      e.preventDefault();
      e.stopPropagation();
      f.type("");
    } else if (!full) f.close();
  },
  Tab: (_, f, full) => { if (!full) f.close(); },
};

function step(e: React.KeyboardEvent, f: Finding, by: 1 | -1) {
  e.preventDefault();
  if (!f.open) return f.show();
  const n = f.rows.length;
  // From no line at all, down starts at the first and up at the last.
  if (n > 0) f.setAt(f.at < 0 ? (by > 0 ? 0 : n - 1) : (f.at + by + n) % n);
}

/**
 * The search field and the list under it (#3291). It finds the places
 * of the portal by their names and other words for them (#3640), and everything
 * else by what is in it. Enter opens the marked line.
 */
export function FindBox({ field, onGo, full = false, onDone }: Props) {
  const f = useFinding({ full, onGo, onDone });
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  usePressAway(box, f.open && !full, f.close);
  return (
    <div ref={box} className={cn(full && "flex min-h-0 flex-1 flex-col")}>
      <Field f={f} id={id} field={field} full={full} />
      {f.open && <FindList f={f} id={id} full={full} />}
    </div>
  );
}

function usePressAway(box: RefObject<HTMLElement | null>, on: boolean, close: () => void) {
  const closing = useRef(close);
  closing.current = close;
  useEffect(() => {
    if (!on) return;
    const away = (e: PointerEvent) => {
      if (!box.current?.contains(e.target as Node)) closing.current();
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [box, on]);
}

function Field({ f, id, field, full }: { f: Finding; id: string; field: Props["field"]; full: boolean }) {
  return (
    <div className={cn("relative", full && "px-3")}>
      <Search aria-hidden className={cn("pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground", full && "left-6")} />
      <Input
        ref={field}
        type="search"
        role="combobox"
        aria-expanded={f.open}
        aria-controls={`${id}-list`}
        aria-activedescendant={f.open && f.at >= 0 ? `${id}-${f.at}` : undefined}
        aria-autocomplete="list"
        aria-label="Search everything"
        autoComplete="off"
        maxLength={200}
        placeholder="Search"
        value={f.typed}
        className={cn("pl-9", !full && "pr-14")}
        onFocus={f.show}
        onPointerDown={f.show}
        onChange={(e) => f.type(e.target.value)}
        onKeyDown={(e) => KEYS[e.key]?.(e, f, full)}
      />
      {!full && !f.typed && (
        <kbd aria-hidden className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 rounded border bg-muted px-1.5 text-xs text-muted-foreground">{onMac() ? "⌘K" : "Ctrl K"}</kbd>
      )}
    </div>
  );
}

function FindList({ f, id, full }: { f: Finding; id: string; full: boolean }) {
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest" });
  }, [f.at]);
  let n = -1;
  return (
    <div className={cn("flex flex-col overflow-hidden bg-card", full ? "min-h-0 flex-1 pt-1" : "absolute inset-x-0 top-[calc(100%+4px)] z-40 max-h-[min(34rem,80dvh)] rounded-md border shadow-lg")}>
      <div ref={list} id={`${id}-list`} role="listbox" aria-label="Results" className="min-h-0 overflow-y-auto p-1">
        {f.found.groups.map((g) => (
          <div key={g.label} role="group" aria-label={g.label || "More"}>
            {g.label && <div aria-hidden className="px-2 pt-2 pb-0.5 text-xs font-semibold text-muted-foreground">{g.label}</div>}
            {g.rows.map((row) => {
              n += 1;
              const mine = n;
              return <Line key={row.key} id={`${id}-${mine}`} row={row} find={f.typed} on={mine === f.at} onPoint={() => f.setAt(mine)} onChoose={() => f.choose(row)} />;
            })}
          </div>
        ))}
      </div>
      <Below found={f.found} onForget={f.typed.trim() ? undefined : f.forget} />
    </div>
  );
}

function Line({ id, row, find, on, onPoint, onChoose }: { id: string; row: FindRow; find: string; on: boolean; onPoint: () => void; onChoose: () => void }) {
  const Icon = row.icon;
  const marked = row.key === "all" ? "" : find;
  return (
    <div
      id={id}
      role="option"
      aria-selected={on}
      className={cn("flex min-h-8 cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 max-md:min-h-13", on && "bg-accent")}
      // The field keeps the cursor, so typing goes on after a look at the list.
      onPointerDown={(e) => e.preventDefault()}
      onPointerMove={() => { if (!on) onPoint(); }}
      onClick={onChoose}
    >
      <Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium"><Marked text={row.name} find={marked} /></span>
        {row.detail && <span className="block truncate text-xs text-muted-foreground">{row.detail}</span>}
        {row.more && <span className="block truncate text-xs text-muted-foreground"><Marked text={row.more} find={marked} /></span>}
      </span>
    </div>
  );
}

/** What there is to say about the list itself. */
function Below({ found, onForget }: { found: Found; onForget?: () => void }) {
  const line = "border-t px-3 py-2";
  if (found.short) return <p role="status" className={cn(line, "text-muted-foreground")}>Enter at least one more letter to search item content.</p>;
  if (found.busy) return <p role="status" className={cn(line, "text-muted-foreground")}>Searching content…</p>;
  if (found.failed) {
    return (
      <div role="alert" className={line}>
        <b>The search is currently not available.</b> Only results in Portal are shown. <Button variant="link" className="h-auto px-0" onClick={found.retry}>Try again</Button>
      </div>
    );
  }
  if (found.missing) {
    return (
      <div role="alert" className={line}>
        {found.missing} <Button variant="link" className="h-auto px-0" onClick={found.retry}>Try again</Button>
      </div>
    );
  }
  const hidden = found.hidden > 0 && `${found.hidden} more ${found.hidden === 1 ? "matches" : "match"} you do not have access to.`;
  if (found.none) return <p role="status" className={line}>No results. {hidden}</p>;
  if (hidden) return <p role="status" className={cn(line, "text-muted-foreground")}>{hidden}</p>;
  if (onForget) return <div className={line}><Button variant="link" className="h-auto px-0" onClick={onForget}>Clear search history</Button></div>;
  return null;
}
