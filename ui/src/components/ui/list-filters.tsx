import * as React from "react";
import { Check, X } from "lucide-react";

import { isTime, readDays, sayDays, sayFilter, writeDays } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Input } from "./input";
import { ListPanel } from "./list-panel";

export interface FilterChoice {
  value: string;
  /** What it is called, when that is not the value itself. */
  label?: string;
  /** How many rows it would leave, with the other filters as they are. */
  count?: number;
  help?: string;
  /** How far below another choice it is, which is seen while nothing is searched for. */
  depth?: number;
}

export interface ListFilter {
  id: string;
  label: string;
  /**
   * several: any of the choices. one: the newest hour, day or week. days: the
   * same, and days of one's own. only: a single choice, on or off.
   */
  kind?: "several" | "one" | "days" | "only";
  options: FilterChoice[];
  /** The page has a control of its own for it. It is still named among what is in use. */
  elsewhere?: boolean;
}

const MANY = 8;
const TICK = "size-5 shrink-0 cursor-pointer accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring md:size-4";
export const CHOICE = "flex min-h-11 cursor-pointer items-center gap-2 rounded-sm px-2 py-1 hover:bg-accent md:min-h-8";

const named = (filter: ListFilter) => (value: string) => filter.options.find((o) => o.value === value)?.label ?? value;

/** What a filter in use says, on the mark that removes it. */
export const sayInUse = (filter: ListFilter, values: string[]) => (filter.kind === "only" ? filter.label : sayFilter(filter.label, values, named(filter)));

interface ChoicesProps {
  filter: ListFilter;
  chosen: string[];
  onChange: (values: string[]) => void;
}

/** The choices, with any that is chosen though no row has it now, so that it can be taken off. */
function offered({ filter, chosen }: ChoicesProps): FilterChoice[] {
  const known = new Set(filter.options.map((o) => o.value));
  return [...filter.options, ...chosen.filter((v) => !known.has(v) && !isTime(v)).map((value) => ({ value, count: 0 }))];
}

export function FilterChoices(props: ChoicesProps) {
  const { filter, chosen, onChange } = props;
  const [find, setFind] = React.useState("");
  const name = React.useId();
  const all = offered(props);
  const one = filter.kind === "one" || filter.kind === "days";
  const said = (o: FilterChoice) => o.label ?? o.value;
  const shown = all.filter((o) => said(o).toLowerCase().includes(find.trim().toLowerCase()));
  const flip = (value: string, on: boolean) => {
    if (one) onChange([value]);
    else onChange(on ? [...chosen, value] : chosen.filter((v) => v !== value));
  };
  return (
    <>
      {all.length > MANY && <Input type="search" aria-label={`Search ${filter.label}`} placeholder="Search" className="m-1 w-[calc(100%-0.5rem)]" value={find} onChange={(e) => setFind(e.target.value)} />}
      <div role={one ? "radiogroup" : "group"} aria-label={filter.label}>
        {shown.map((o) => (
          <label key={o.value} className={CHOICE} style={o.depth && !find.trim() ? { paddingLeft: `${0.5 + o.depth * 1.25}rem` } : undefined}>
            <input type={one ? "radio" : "checkbox"} name={one ? name : undefined} className={TICK} checked={chosen.includes(o.value)} onChange={(e) => flip(o.value, e.target.checked)} />
            <span className="min-w-0 flex-1 wrap-anywhere">
              {said(o)}
              {o.help && <span className="block text-xs text-muted-foreground">{o.help}</span>}
            </span>
            {o.count !== undefined && <span className="text-xs text-muted-foreground tabular-nums">{sayCount(o.count)}</span>}
          </label>
        ))}
        {shown.length === 0 && <div className="p-2 text-muted-foreground">No results.</div>}
      </div>
      {filter.kind === "days" && <Days value={chosen.find((v) => readDays(v))} onChange={onChange} />}
    </>
  );
}

function Days({ value, onChange }: { value?: string; onChange: (values: string[]) => void }) {
  const [from = "", to = ""] = value?.split("..") ?? [];
  // A year being typed is a date long ago until its last digit.
  const whole = (day: string) => day === "" || day >= "1900";
  const set = (a: string, b: string) => { if (whole(a) && whole(b)) onChange(writeDays(a, b)); };
  return (
    <div className="flex flex-wrap gap-x-2 gap-y-1.5 border-t p-2 text-xs text-muted-foreground">
      <div className="basis-full">Custom range</div>
      <label className="min-w-0 flex-1">First<Input type="date" value={from} onChange={(e) => set(e.target.value, to)} /></label>
      <label className="min-w-0 flex-1">Last<Input type="date" value={to} onChange={(e) => set(from, e.target.value)} /></label>
      <div role="status" className="basis-full empty:hidden">{from && to && from > to ? `The start date is after the end date. Showing ${sayDays(`${from}..${to}`)}.` : ""}</div>
    </div>
  );
}

/** One filter in the bar over a list. */
export function FilterButton({ filter, chosen, onChange }: ChoicesProps) {
  if (filter.kind === "only") return <OnlyButton filter={filter} chosen={chosen} onChange={onChange} />;
  return (
    <ListPanel
      label={filter.label}
      title={filter.label}
      count={chosen.length}
      footer={chosen.length > 0 ? (close) => <Button type="button" variant="link" className="px-2" onClick={() => { onChange([]); close(); }}>Clear {filter.label.toLowerCase()}</Button> : undefined}
    >
      <FilterChoices filter={filter} chosen={chosen} onChange={onChange} />
    </ListPanel>
  );
}

function OnlyButton({ filter, chosen, onChange }: ChoicesProps) {
  const on = chosen.length > 0;
  const [only] = filter.options;
  return (
    <Button type="button" variant="outline" aria-pressed={on} className={cn(on && "border-primary bg-selected")} onClick={() => onChange(on || !only ? [] : [only.value])}>
      {on && <Check aria-hidden />}
      {filter.label}
      {only?.count !== undefined && <span className="text-xs text-muted-foreground tabular-nums">{sayCount(only.count)}</span>}
    </Button>
  );
}

export interface InUse {
  id: string;
  label: string;
  onRemove: () => void;
}

/** What narrows a list now. Each goes on its own, and the cursor moves to the next. */
export function FiltersInUse({ label = "Filters in use", items, onClear, onEmpty, children }: {
  /** Where a page has a second row of them. */
  label?: string;
  items: InUse[];
  onClear?: () => void;
  /** Where the cursor goes when the last one is removed. */
  onEmpty?: () => void;
  children?: React.ReactNode;
}) {
  const box = React.useRef<HTMLDivElement>(null);
  const next = React.useRef<string | null>(null);
  React.useEffect(() => {
    if (next.current === null) return;
    const to = box.current?.querySelector<HTMLElement>(`[data-chip="${CSS.escape(next.current)}"]`);
    next.current = null;
    to?.focus();
  });
  const remove = (i: number) => {
    next.current = items[i + 1]?.id ?? items[i - 1]?.id ?? null;
    // Nothing of this is drawn once the last one is gone.
    if (next.current === null) onEmpty?.();
    items[i]!.onRemove();
  };
  return (
    <div ref={box} role="group" aria-label={label} className="flex flex-wrap items-center gap-1.5">
      {items.map((item, i) => (
        <span key={item.id} className="inline-flex max-w-full min-w-0 items-center rounded-sm bg-selected pl-2.5">
          <span className="truncate">{item.label}</span>
          <Button type="button" variant="ghost" size="icon-sm" data-chip={item.id} aria-label={`Remove ${item.label}`} onClick={() => remove(i)}><X aria-hidden /></Button>
        </span>
      ))}
      {onClear && <Button type="button" variant="link" onClick={onClear}>Clear all</Button>}
      {children}
    </div>
  );
}
