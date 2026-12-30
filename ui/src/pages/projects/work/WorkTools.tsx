import { useState } from "react";
import { Link, ListFilter, Plus } from "lucide-react";

import { useFilterGroups } from "@/api/portal/hooks/attributes";
import type { Epic, WorkItem } from "@/api/portal/hooks/work";
import { AttributeFilter } from "@/components/attributes/AttributeFilter";
import { parseTerm, termText } from "@/components/attributes/attributeTerms";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { FiltersInUse, type InUse } from "@/components/ui/list-filters";
import { copyText } from "@/lib/copyLink";
import { sayCount } from "@/lib/values";
import { FindBox } from "../parts";
import { FilterSheet, useDoers } from "./FilterSheet";
import { chosen, DUE_CHOICES, NO_FILTER, short, stateOf, type View, type WorkFilter } from "./workWords";

const VIEWS: { value: View; label: string; text: string }[] = [
  { value: "board", label: "Board", text: "Board" },
  { value: "list", label: "List", text: "List" },
  { value: "archive", label: "Archive", text: "Archive" },
];

export const ViewSwitch = ({ view, onView }: { view: View; onView: (view: View) => void }) => <SegmentedControl label="View" value={view} onChange={onView} options={VIEWS} />;

const only = (list: string[], one: string) => list.length === 1 && list[0] === one;

function Quick({ label, count, on, onFlip }: { label: string; count: number; on: boolean; onFlip: () => void }) {
  return (
    <Button type="button" variant="outline" aria-pressed={on} className="max-md:order-1 aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:text-link" onClick={onFlip}>
      {label} <span className="font-normal text-muted-foreground">{sayCount(count)}</span>
    </Button>
  );
}

interface ToolsProps {
  view: View;
  filter: WorkFilter;
  items: WorkItem[];
  /** The ones that fit the attributes chosen, and how many fit everything. */
  held?: ReadonlySet<string>;
  shown: number;
  epics: Epic[];
  me: string;
  can: boolean;
  /** The reader leads the project, and filters by what only Leads see. */
  leads: boolean;
  onView: (view: View) => void;
  onFilter: (filter: WorkFilter) => void;
  onNew: (what: "item" | "epic") => void;
}

export function WorkTools({ view, filter, items, held, shown, epics, me, can, leads, onView, onFilter, onNew }: ToolsProps) {
  const [open, setOpen] = useState(false);
  const mine = items.filter((x) => x.state !== "closed" && x.assignee?.toLowerCase() === me).length;
  const late = items.filter((x) => x.late).length;
  const [yours, lates] = [only(filter.people, "me"), filter.due === "late"];
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="max-md:order-1"><ViewSwitch view={view} onView={onView} /></div>
        {items.length > 0 && (
          <>
            <FindBox label="Search work items" value={filter.q} onChange={(q) => onFilter({ ...filter, q })} />
            {(mine > 0 || yours) && <Quick label="Mine" count={mine} on={yours} onFlip={() => onFilter({ ...filter, people: yours ? [] : ["me"] })} />}
            {(late > 0 || lates) && <Quick label="Overdue" count={late} on={lates} onFlip={() => onFilter({ ...filter, due: lates ? "" : "late" })} />}
            <Button type="button" variant="outline" className="max-md:w-11" onClick={() => setOpen(true)}><ListFilter aria-hidden /><span className="max-md:sr-only">Filters</span></Button>
            <AttributeFilter kind="work_item" manages={leads} terms={filter.attributes} total={shown} onChange={(attributes) => onFilter({ ...filter, attributes })} />
          </>
        )}
        {/* On a phone the Add button of the project does this. */}
        {can && (
          <span className="ml-auto flex gap-2 max-md:hidden">
            <Button type="button" variant="outline" onClick={() => onNew("epic")}>New epic</Button>
            <Button type="button" onClick={() => onNew("item")}><Plus aria-hidden />New work item</Button>
          </span>
        )}
      </div>
      <InUseRow filter={filter} items={items} epics={epics} me={me} onFilter={onFilter} />
      {open && <FilterSheet filter={filter} items={items} held={held} epics={epics} me={me} onFilter={onFilter} onClose={() => setOpen(false)} />}
    </div>
  );
}

const orMore = (names: string[]) => (names.length > 2 ? `${names.slice(0, 2).join(" or ")} and ${names.length - 2} more` : names.join(" or "));

/** Each filter in use, as it is said. */
export function useSaidFilters(filter: WorkFilter, items: WorkItem[], epics: Epic[], me: string): { id: keyof WorkFilter; label: string }[] {
  const people = useDoers(items, me);
  const nameOf = (id: string) => people.find((p) => p.id === id)?.name ?? id;
  const groups = useFilterGroups("work_item", filter.attributes.length > 0).data;
  const said: [keyof WorkFilter, string | false][] = [
    ["epics", filter.epics.length > 0 && `Epic: ${orMore(filter.epics.map((id) => short(epics.find((e) => e.id === id || e.reference === id)?.title ?? id, 40)))}`],
    ["people", filter.people.length > 0 && `Assignee:  ${orMore(filter.people.map(nameOf))}`],
    ["due", filter.due !== "" && `Due: ${(DUE_CHOICES.find((c) => c.value === filter.due)?.label ?? "Today").toLowerCase()}`],
    ["states", filter.states.length > 0 && filter.states.map((s) => stateOf(s).title).join(" or ")],
    ["attributes", groups !== undefined && filter.attributes.map((t) => termText(parseTerm(t), groups)).join(", ")],
  ];
  return said.flatMap(([id, label]) => (label ? [{ id, label }] : []));
}

function InUseRow({ filter, items, epics, me, onFilter }: Pick<ToolsProps, "filter" | "items" | "epics" | "me" | "onFilter">) {
  const said = useSaidFilters(filter, items, epics, me);
  if (!chosen(filter)) return null;
  const inUse: InUse[] = said.map(({ id, label }) => ({ id, label, onRemove: () => onFilter({ ...filter, [id]: NO_FILTER[id] }) }));
  return (
    <FiltersInUse items={inUse} onClear={() => onFilter(NO_FILTER)}>
      <Button type="button" variant="link" onClick={() => copyText(window.location.href, "The link", "Link copied, including the current filters")}><Link aria-hidden />Copy link</Button>
    </FiltersInUse>
  );
}
