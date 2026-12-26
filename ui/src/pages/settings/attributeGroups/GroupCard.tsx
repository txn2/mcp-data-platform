import { useState } from "react";
import { Archive, ArrowDown, ArrowUp, ChevronDown, ChevronRight, Lock, Pencil, Plus, Trash2, Undo2 } from "lucide-react";

import type { CatalogGroup } from "@/api/admin/hooks/attributeGroups";
import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Status } from "@/components/ui/status";
import { plural } from "@/lib/values";
import { SortableList, useSortableRow } from "./Sortable";
import { held, sayOptions, sayWhere, typeOf } from "./words";

export interface GroupActs {
  add: () => void;
  edit: () => void;
  remove: () => void;
  moveAttribute: (key: string, to: number) => void;
  editAttribute: (a: AttributeDefinition) => void;
  retire: (a: AttributeDefinition) => void;
  useAgain: (a: AttributeDefinition) => void;
}

interface Place {
  at: number;
  count: number;
  move: (to: number) => void;
}

/** Works without a mouse and without a drag. */
const moves = ({ at, count, move }: Place): Action[] => [
  { id: "up", label: "Move up", icon: ArrowUp, reason: at === 0 ? "It is already first" : undefined, onSelect: () => move(at - 1) },
  { id: "down", label: "Move down", icon: ArrowDown, reason: at === count - 1 ? "It is already last" : undefined, onSelect: () => move(at + 1) },
];

const FIRST = 25;
const LONG = 200;

interface Props {
  group: CatalogGroup;
  /** Those that fit what is searched for. */
  attributes: AttributeDefinition[];
  open: boolean;
  onOpen: () => void;
  /** It can be changed and moved. Left out for one that is built in, and where nothing can be saved. */
  acts?: GroupActs;
  /** Left out while a search leaves some of them out. */
  place?: Place;
}

/** One group, which opens to show its attributes. */
export function GroupCard({ group: g, attributes, open, onOpen, acts, place }: Props) {
  const row = useSortableRow(g.key, g.label);
  const Sign = open ? ChevronDown : ChevronRight;
  return (
    <section ref={row.ref} style={row.style} aria-label={g.label} className="@container grid grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-card p-3 md:p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="flex min-w-0 flex-[1_1_16rem] items-start gap-1">
          {acts && place && row.grip}
          <div className="min-w-0 wrap-anywhere">
            <h2 className="flex flex-wrap items-center gap-x-2 text-base font-semibold">
              <Button type="button" variant="ghost" data-focus={`group:${g.key}`} aria-expanded={open} className="h-auto min-h-control justify-start px-1 text-left text-base font-semibold whitespace-normal" onClick={onOpen}><Sign aria-hidden />{g.label}</Button>
              {g.builtin && <span className="text-xs font-normal text-muted-foreground"><Lock aria-hidden className="mr-1 inline size-3.5 align-[-2px]" />Built in</span>}
            </h2>
            <Description text={g.description} />
            <p className="px-1 text-xs text-muted-foreground">{plural(g.attributes.length, "attribute")}. {sayWhere(g)}{g.builtin && ". Required by project boards, so it cannot be changed"}</p>
          </div>
        </div>
        {acts && (
          <div className="flex gap-1.5">
            <Button type="button" variant="outline" data-focus={`add:${g.key}`} onClick={acts.add}><Plus aria-hidden />Add attribute</Button>
            <ActionMenu label={`More actions for ${g.label}`} groups={[[{ id: "edit", label: "Edit…", icon: Pencil, onSelect: acts.edit }], ...(place ? [moves(place)] : [])]} destructive={[{ id: "delete", label: "Delete…", icon: Trash2, onSelect: acts.remove }]} />
          </div>
        )}
      </div>
      {open && <Attributes group={g} attributes={attributes} acts={acts} ordered={place !== undefined} />}
    </section>
  );
}

function Description({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  if (!text) return null;
  const long = text.length > LONG;
  return (
    <p className="px-1">
      {long && !all ? `${text.slice(0, LONG)}…` : text}
      {long && <Button type="button" variant="link" className="px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </p>
  );
}

function Attributes({ group: g, attributes, acts, ordered }: { group: CatalogGroup; attributes: AttributeDefinition[]; acts?: GroupActs; ordered: boolean }) {
  const [all, setAll] = useState(false);
  if (attributes.length === 0) return <p className="px-1 text-muted-foreground">No attributes yet.</p>;
  const drawn = all ? attributes : attributes.slice(0, FIRST);
  const keys = attributes.map((a) => a.key);
  return (
    <>
      <SortableList keys={keys} onMove={(key, to) => acts?.moveAttribute(key, to)}>
        <ul aria-label={`Attributes of ${g.label}`}>
          {drawn.map((a, at) => <Row key={a.key} group={g} attribute={a} acts={acts} place={ordered ? { at, count: attributes.length, move: (to) => acts?.moveAttribute(a.key, to) } : undefined} />)}
        </ul>
      </SortableList>
      {drawn.length < attributes.length && <div><Button type="button" variant="outline" onClick={() => setAll(true)}>Show {attributes.length - drawn.length} more</Button></div>}
    </>
  );
}

function factsOf(a: AttributeDefinition, g: CatalogGroup): [string, string][] {
  return [
    ["Type", `${typeOf(a.type).label}${a.multiple ? ", multiple values" : ""}`],
    ["Visible to", `${a.visibility === "managers" ? "Managers" : "Readers"}${a.show_in_lists ? ", shown in lists" : ""}`],
    ["Used by", a.uses ? held(a.uses, g.kinds) : "Not used yet"],
  ];
}

function menuOf(a: AttributeDefinition, acts: GroupActs, place?: Place): Action[][] {
  return [
    [{ id: "edit", label: "Edit…", icon: Pencil, onSelect: () => acts.editAttribute(a) }],
    ...(place ? [moves(place)] : []),
    [a.retired ? { id: "back", label: "Use it again", icon: Undo2, onSelect: () => acts.useAgain(a) } : { id: "retire", label: "Retire…", icon: Archive, onSelect: () => acts.retire(a) }],
  ];
}

function Row({ group: g, attribute: a, acts, place }: { group: CatalogGroup; attribute: AttributeDefinition; acts?: GroupActs; place?: Place }) {
  const row = useSortableRow(a.key, a.label);
  const says = [a.required && "Required", a.type === "choice" && sayOptions(a)].filter(Boolean).join(". ");
  return (
    <li ref={row.ref} style={row.style} aria-label={a.label} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-1.5 border-t bg-card py-2.5 last:pb-0 @2xl:grid-cols-[minmax(0,1fr)_16rem_auto]">
      <div className="flex min-w-0 items-start gap-1">
        {acts && place && row.grip}
        <div className="grid min-w-0 gap-0.5 self-center wrap-anywhere">
          <div className="flex flex-wrap items-center gap-x-2.5"><b>{a.label}</b>{a.retired && <Status word="Retired" tone="off" />}</div>
          {says && <p className="text-xs text-muted-foreground">{says}</p>}
          {a.help && <p className="line-clamp-2 text-xs text-muted-foreground" title={a.help}>{a.help}</p>}
        </div>
      </div>
      <dl className="max-w-100 col-start-1 row-start-2 grid content-start gap-0.5 text-xs @2xl:col-start-2 @2xl:row-start-1">
        {factsOf(a, g).map(([label, value]) => <div key={label} className="flex flex-wrap justify-between gap-x-3"><dt className="text-muted-foreground">{label}</dt><dd className="text-right">{value}</dd></div>)}
      </dl>
      {acts && <ActionMenu label={`More actions for ${a.label}`} groups={menuOf(a, acts, place)} />}
    </li>
  );
}
