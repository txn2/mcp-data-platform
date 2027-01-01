import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { AttributeTermButton } from "@/components/attributes/AttributeTermButton";
import { termFilters } from "@/components/attributes/termList";
import { useIsMobile } from "@/hooks/useIsMobile";
import { Button } from "@/components/ui/button";
import { FilterChoices } from "@/components/ui/list-filters";
import { ListPanel } from "@/components/ui/list-panel";
import { Loading, NotLoaded } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { ListState } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { cn } from "@/lib/utils";
import { FindBox } from "../projects/parts";
import { STATES } from "../projects/work/workWords";
import { dueOf, DUES, groupingsOf, OPEN_STATES, PERIODS, statesOf, withFilter, type WorkLook } from "./address";
import { columnsOf } from "./columns";
import { filtersOf, sayFilterInUse, type Facets, type WorkFilter } from "./filters";

// What stands over the list and the summary: the search, the filters, and how
// the list is grouped.

export interface ToolsProps {
  look: WorkLook;
  facets?: Facets;
  /** How many items the list has. */
  total?: number;
  onLook: (next: Partial<WorkLook>) => void;
}

const ANY = "any";

/** A choice of a few, which says what it is by itself. */
function Choose({ label, value, options, onChange, className }: { label: string; value: string; options: { value: string; label: string }[]; onChange: (value: string) => void; className?: string }) {
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger aria-label={label} className={cn("w-auto", className)}><SelectValue /></SelectTrigger>
      <SelectContent>{options.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent>
    </Select>
  );
}

export function Tools({ look, facets, total, onLook }: ToolsProps) {
  const { part, list, group } = look;
  const phone = useIsMobile();
  const isList = part !== "summary";
  const put = (key: string, values: string[]) => onLook({ list: withFilter(list, key, values) });
  return (
    <div role="search" aria-label="Work items" className="flex flex-wrap items-center gap-2">
      <FindBox label="Search work items" value={list.q} onChange={(q) => onLook({ list: { ...list, q, page: 1 } })} />
      {isList && <States look={look} facets={facets} onChange={(states) => put("state", states)} />}
      {filtersOf(part).map((f) => <FilterPanel key={f.id} filter={f} look={look} facets={facets} onChange={(values) => put(f.id, values)} />)}
      {isList && (
        <>
          <Choose label="Due date" value={dueOf(list) || ANY} options={[{ value: ANY, label: "Any due date" }, ...DUES.filter((d) => !d.linked || d.value === dueOf(list))]} onChange={(v) => put("due", DUES.find((d) => d.value === v)?.is ?? [])} />
          <AttributeTermButton kind="work_item" filters={list.filters} onFilters={(filters) => onLook({ list: { ...list, filters, page: 1 } })} nouns={["work item", "work items"]} total={total} />
          {phone && <Sort look={look} onLook={onLook} />}
          <Choose className="md:ml-auto" label="Group" value={group} options={groupingsOf(part)} onChange={(v) => onLook({ group: v as WorkLook["group"], list: { ...list, page: 1 } })} />
        </>
      )}
    </div>
  );
}

/** The order, on a phone, where there are no headings to press. */
function Sort({ look: { part, list }, onLook }: Pick<ToolsProps, "look" | "onLook">) {
  const sorts = columnsOf(part).flatMap((c) => (c.sort ? [{ value: `${c.lastFirst ? "-" : ""}${c.sort}`, label: `Sort by ${c.label.toLowerCase()}` }] : []));
  const now = list.sort ? `${list.sort.dir === "desc" ? "-" : ""}${list.sort.key}` : "due";
  const read = (v: string): ListState["sort"] => ({ key: v.replace(/^-/, ""), dir: v.startsWith("-") ? "desc" : "asc" });
  return <Choose label="Order" value={sorts.some((s) => s.value === now) ? now : ""} options={sorts} onChange={(v) => onLook({ list: { ...list, sort: read(v), page: 1 } })} />;
}

/** The states, each with how many items it has. The open ones are on until others are chosen. */
function States({ look, facets, onChange }: { look: WorkLook; facets?: Facets; onChange: (states: string[]) => void }) {
  const on = statesOf(look.list);
  const flip = (state: (typeof on)[number]) => {
    const next = on.includes(state) ? on.filter((s) => s !== state) : [...on, state];
    // With none left, it starts again.
    onChange(next.length === 0 || (next.length === OPEN_STATES.length && OPEN_STATES.every((s) => next.includes(s))) ? [] : next);
  };
  return (
    <div role="group" aria-label="Status" className="flex flex-wrap gap-1.5 max-md:w-full">
      {STATES.map(({ id, title, icon: Icon, look: color }) => (
        <Button key={id} type="button" variant="outline" aria-pressed={on.includes(id)} className="px-2.5 text-muted-foreground aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:text-foreground max-md:flex-1" onClick={() => flip(id)}>
          <Icon aria-hidden className={color} />{title}{" "}{facets && <span className="font-normal tabular-nums">{sayCount(facets.state?.find((f) => f.value === id)?.count ?? 0)}</span>}
        </Button>
      ))}
    </div>
  );
}

interface FilterProps {
  filter: WorkFilter;
  look: WorkLook;
  facets?: Facets;
}

const chosenOf = ({ filter, look }: FilterProps) => look.list.filters[filter.id] ?? [];

function FilterPanel({ onChange, ...props }: FilterProps & { onChange: (values: string[]) => void }) {
  const { label } = props.filter;
  return (
    <ListPanel
      label={label}
      title={label}
      count={chosenOf(props).length}
      footer={(close) => (
        <div className="flex justify-between">
          <Button type="button" variant="ghost" disabled={chosenOf(props).length === 0} onClick={() => onChange([])}>Clear</Button>
          <Button type="button" variant="ghost" onClick={close}>Close</Button>
        </div>
      )}
    >
      <PanelChoices {...props} onChange={onChange} />
    </ListPanel>
  );
}

function PanelChoices({ filter, look, facets, onChange }: FilterProps & { onChange: (values: string[]) => void }) {
  const { options, load, onAgain } = filter.useChoices(look, facets, true);
  const chosen = look.list.filters[filter.id] ?? [];
  if (load === "loading") return <Loading className="px-2" label={`Loading ${filter.many}`} />;
  if (load === "failed") return <NotLoaded small className="px-2" what={`The ${filter.many}`} onRetry={onAgain} />;
  return <FilterChoices filter={{ id: filter.id, label: filter.label, options }} chosen={chosen} onChange={(now) => onChange(filter.spread?.(chosen, now, options) ?? now)} />;
}

/** What is chosen, in words. */
export function InWords({ look, facets }: Pick<ToolsProps, "look" | "facets">) {
  const due = look.part === "summary" ? "" : DUES.find((d) => d.value === dueOf(look.list))?.label;
  const attributes = termFilters(look.list.filters, useFilterGroups("work_item").data);
  return (
    <>
      {filtersOf(look.part).map((f) => <FilterInWords key={f.id} filter={f} look={look} facets={facets} />)}
      {due && <b className="font-semibold text-foreground">{due}</b>}
      {attributes.map((f) => <b key={f.id} className="min-w-0 font-semibold wrap-anywhere text-foreground">{f.label}</b>)}
    </>
  );
}

function FilterInWords(props: FilterProps) {
  const chosen = chosenOf(props);
  const { options, load } = props.filter.useChoices(props.look, props.facets, chosen.length > 0);
  if (chosen.length === 0 || load) return null;
  return <b className="min-w-0 font-semibold wrap-anywhere text-foreground">{sayFilterInUse(props.filter, chosen, options)}</b>;
}

/** How far back closed work is shown. */
export function Period({ look, onLook }: Pick<ToolsProps, "look" | "onLook">) {
  return (
    <span className="flex items-center gap-1.5">
      Closed in the last
      <Choose label="Closed in the last" value={String(look.days)} options={PERIODS.map((d) => ({ value: String(d), label: `${d} days` }))} onChange={(v) => onLook({ days: Number(v), list: { ...look.list, page: 1 } })} />
    </span>
  );
}
