import { useIsMobile } from "@/hooks/useIsMobile";
import { sayTotal, type Nouns } from "@/lib/list";
import { sayCount } from "@/lib/values";
import type { Action } from "./action-menu";
import { Button } from "./button";
import { ListMenu } from "./list-menu";

export interface ListSelection {
  ids: ReadonlySet<string>;
  onChange: (ids: Set<string>) => void;
  /** What can be done with all of them. The first few are also buttons. */
  actions: Action[][];
  destructive?: Action[];
  /** What is being done to them now: "Moving…". */
  running?: string;
  /** The most the server changes at once. */
  max?: number;
  /** Chooses every row that matches, on every page. Left out where the server cannot name them. */
  onAll?: () => void;
  /** Whether the list shows only the chosen ones. */
  only?: boolean;
  onOnly?: (only: boolean) => void;
}

const BUTTONS = 3;

interface BarProps {
  /** What the list is called. */
  title: string;
  selection: ListSelection;
  /** How many of them are on this page. */
  here: number;
  /** The whole page is chosen. */
  whole: boolean;
  total: number;
  atLeast?: boolean;
  narrowed: boolean;
  nouns: Nouns;
}

const isOver = ({ ids, max }: ListSelection) => max !== undefined && ids.size > max;

/** What is chosen, how much of it is out of sight, and what can be done with it. */
export function ChosenBar({ onClear, ...bar }: BarProps & { onClear: () => void }) {
  const { running } = bar.selection;
  return (
    <div role="region" aria-label={`Selected in ${bar.title}`} className="sticky bottom-0 z-10 flex flex-wrap items-center gap-2 border-t bg-card px-4 py-2.5 shadow-lg max-md:-mx-3 max-md:px-3 md:rounded-b-lg md:border-x">
      <div className="flex min-w-0 flex-1 basis-28 flex-wrap items-center gap-x-2"><HowMany {...bar} /><TooMany {...bar.selection} /></div>
      <WhatToDo selection={bar.selection} />
      <Button type="button" variant="ghost" disabled={Boolean(running)} onClick={onClear}>Clear</Button>
    </div>
  );
}

function HowMany({ selection: { ids, only, onOnly, onAll }, here, whole, total, atLeast, narrowed, nouns }: BarProps) {
  const hidden = ids.size - here;
  return (
    <>
      <span role="status"><b>{sayCount(ids.size)} selected</b>{hidden > 0 && <span className="text-muted-foreground"> {sayCount(hidden)} not on this page</span>}</span>
      {hidden > 0 && !only && onOnly && <Button type="button" variant="link" onClick={() => onOnly(true)}>Show selected</Button>}
      {whole && ids.size < total && onAll && <Button type="button" variant="link" onClick={onAll}>Select all {atLeast ? sayTotal(total, nouns, true) : sayCount(total)}{narrowed && " that match"}</Button>}
    </>
  );
}

function TooMany(selection: ListSelection) {
  const { ids, max, onChange } = selection;
  if (!isOver(selection)) return null;
  return <span className="text-muted-foreground">Up to {max} can be changed at a time. <Button type="button" variant="link" onClick={() => onChange(new Set([...ids].slice(0, max)))}>Keep the first {max}</Button></span>;
}

/** The first actions as buttons and the rest in a menu. On a phone, one menu. */
function WhatToDo({ selection }: { selection: ListSelection }) {
  const phone = useIsMobile();
  const { actions, destructive = [], running } = selection;
  const off = isOver(selection) ? `Up to ${selection.max} can be changed at a time.` : undefined;
  const say = (a: Action): Action => ({ ...a, reason: off ?? a.reason });
  const direct = phone ? [] : actions.flat().slice(0, BUTTONS);
  const rest = actions.map((group) => group.filter((a) => !direct.includes(a)).map(say));
  return (
    <>
      {direct.map(say).map((a) => <Button key={a.id} type="button" variant="outline" reason={a.reason} disabled={Boolean(running)} onClick={a.onSelect}>{a.icon && <a.icon aria-hidden />}{a.label}</Button>)}
      {running ? <Button type="button" variant="outline" busy={running}>More</Button> : <ListMenu label={phone ? "Actions" : "More"} strong={phone} groups={rest} destructive={destructive.map(say)} />}
    </>
  );
}
