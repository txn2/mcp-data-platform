import * as React from "react";
import { Check, Plus } from "lucide-react";

import type { Offer, Section } from "@/lib/picker";
import { NEAR_TITLE, tidy } from "@/lib/picker";
import type { PickerState } from "@/lib/pickerState";
import { useBeside } from "@/lib/pickerPlace";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { ItemPicture, ItemWords } from "./picker-item";
import { Skeleton } from "./skeleton";

const LINK = "h-control md:h-6.5 px-0 no-underline hover:underline max-md:min-w-11";
const quiet = "px-3 py-3 text-muted-foreground";

interface ListProps {
  picker: PickerState;
  id: string;
  phone: boolean;
}

/** What opens under the box: the choices, or why there are none, and what else can be done. */
export function PickerList({ picker, id, phone }: ListProps) {
  const list = React.useRef<HTMLDivElement>(null);
  useBeside(picker.box, list, picker.open && !phone);
  return (
    <div
      ref={list}
      data-slot="picker-list"
      className={cn("flex min-h-0 flex-col overflow-hidden bg-popover text-popover-foreground", phone ? "mt-2.5 flex-1 border-t" : "fixed z-50 rounded-lg border shadow-lg")}
      // A press in here must not take the cursor out of the box.
      onMouseDown={(e) => e.preventDefault()}
    >
      {picker.refusal && <div role="alert" className="border-b px-3 py-2 text-xs wrap-anywhere text-destructive">{picker.refusal}</div>}
      <Choices picker={picker} id={id} />
      <Said picker={picker} className="border-t px-3 py-2" />
      <Below picker={picker} />
    </div>
  );
}

function Choices({ picker, id }: { picker: PickerState; id: string }) {
  const { offers, sections } = picker;
  const empty = sections.length === 0;
  if (offers.loading && empty) return <Looking />;
  return (
    <>
      {offers.failed && <Failed picker={picker} />}
      {!offers.failed && !offers.loading && <Nothing picker={picker} />}
      {!empty && <Lines picker={picker} id={id} />}
    </>
  );
}

function Looking() {
  return (
    <div role="status" className={cn(quiet, "grid gap-2")}>
      <span>Loading…</span>
      {["w-3/4", "w-1/2", "w-3/5"].map((w) => <Skeleton key={w} className={cn("h-3", w)} />)}
    </div>
  );
}

function Failed({ picker }: { picker: PickerState }) {
  return (
    <div role="alert" className={cn(quiet, "grid justify-items-start gap-1")}>
      <b className="text-foreground">The list could not be loaded.</b>
      <span>Your selection is kept.{picker.source.accept && " You can still enter a full value."}</span>
      <Button type="button" variant="outline" className="mt-1" onClick={picker.retry}>Try again</Button>
    </div>
  );
}

/** Says that nothing matches, or that there is nothing at all, and what to do. */
function Nothing({ picker }: { picker: PickerState }) {
  const { source, sections, text } = picker;
  const typed = tidy(text);
  const found = sections.some((s) => s.title !== NEAR_TITLE && s.offers.some((o) => !o.adds));
  if (found || sections.some((s) => s.offers.some((o) => o.adds))) return null;
  if (!typed) {
    return <div role="status" className={cn(quiet, "grid")}><b className="text-foreground">There are no {source.word[1]} yet.</b>{source.whenEmpty}</div>;
  }
  return (
    <div role="status" className={cn(quiet, "grid")}>
      <b className="wrap-anywhere text-foreground">No {source.word[0]} matches “{typed.slice(0, 80)}”.</b>
      {sections.length === 0 && <span>{source.accept && typed.includes("@") ? "Enter a full email address, such as name@example.com." : "Check the spelling."}</span>}
    </div>
  );
}

function Lines({ picker, id }: { picker: PickerState; id: string }) {
  const box = React.useRef<HTMLDivElement>(null);
  const { sections, at, source, many, text, offers } = picker;
  React.useLayoutEffect(() => {
    const line = box.current?.querySelector<HTMLElement>("[data-at]");
    if (!line || !box.current) return;
    const top = line.offsetTop - box.current.offsetTop;
    const view = box.current;
    if (top < view.scrollTop) view.scrollTop = top;
    else if (top + line.offsetHeight > view.scrollTop + view.clientHeight) view.scrollTop = top + line.offsetHeight - view.clientHeight;
  }, [at]);
  const starts: number[] = [];
  sections.reduce((n, s, i) => { starts[i] = n; return n + s.offers.length; }, 0);
  return (
    <div ref={box} id={id} role="listbox" aria-label={source.word[1]} aria-multiselectable={many || undefined} tabIndex={-1} className="relative min-h-0 flex-1 overflow-y-auto overscroll-contain p-1 outline-none">
      {sections.map((section, i) => <Group key={`${section.title}-${i}`} section={section} from={starts[i]!} picker={picker} id={id} typed={tidy(text)} />)}
      {source.grouped && tidy(text) && !offers.loading && offers.server && offers.server.total > offers.items.length && <div role="presentation" className="px-2 py-2 text-xs text-muted-foreground">These are the first results. Keep typing to narrow them down.</div>}
    </div>
  );
}

function Group({ section, from, picker, id, typed }: { section: Section; from: number; picker: PickerState; id: string; typed: string }) {
  const { title, offers, total } = section;
  const lines = offers.map((o, i) => <Line key={o.adds ? "+" : o.id} offer={o} at={from + i} picker={picker} id={id} typed={typed} />);
  if (title) {
    return (
      <div role="group" aria-label={title}>
        <div aria-hidden className="px-2 pt-2 pb-1 text-xs font-semibold text-muted-foreground">{title}{total > offers.length && <span className="font-normal"> {total.toLocaleString("en-US")}</span>}</div>
        {lines}
      </div>
    );
  }
  return (
    <>
      {lines}
      {typed && total > offers.length && <div role="presentation" className="px-2 py-2 text-xs text-muted-foreground">Showing {offers.length} of {total.toLocaleString("en-US")}. Keep typing to narrow the results.</div>}
    </>
  );
}

const LINE = "flex min-h-11 cursor-pointer items-center gap-2.5 rounded-sm px-2 py-1 hover:bg-accent md:min-h-9";

function Line({ offer, at, picker, id, typed }: { offer: Offer; at: number; picker: PickerState; id: string; typed: string }) {
  const on = picker.value.includes(offer.id);
  const here = at === picker.at;
  const reason = on ? undefined : offer.reason;
  const press = (e: React.MouseEvent) => {
    e.preventDefault();
    picker.choose(offer);
  };
  return (
    <div
      id={`${id}-${at}`}
      role="option"
      aria-selected={on}
      aria-disabled={reason ? true : undefined}
      data-at={here ? "" : undefined}
      className={cn(LINE, here && "bg-accent shadow-[inset_2px_0_0] shadow-primary", reason && "cursor-default text-muted-foreground")}
      // As the press begins, and by a screen reader's own press, which has no begin.
      onMouseDown={(e) => { if (e.button === 0) press(e); }}
      onClick={(e) => { if (e.detail === 0) press(e); }}
    >
      {offer.adds
        ? <><ItemPicture item={offer} icon={Plus} /><ItemWords item={{ ...offer, name: offer.adds }} whole /></>
        : <><ItemPicture item={offer} /><ItemWords item={offer} typed={typed} whole={here} reason={reason} /></>}
      {on && <Check className="size-4 shrink-0 text-link" aria-hidden />}
    </div>
  );
}

/** What the last step did, with the way back from it. */
export function Said({ picker, className }: { picker: PickerState; className?: string }) {
  const said = picker.said;
  return (
    <div role="status" className={cn("flex items-center gap-3 text-xs", said?.undo ? className : "sr-only")}>
      {said && <span className="min-w-0 wrap-anywhere">{said.text}</span>}
      {said?.undo && <Button type="button" variant="link" className={LINK} onClick={said.undo}>Undo</Button>}
    </div>
  );
}

const MANY = 12;

/** The words on the way to the whole list, or "" where the open list is all of it. */
function sayBrowse({ offers, items, text, source }: PickerState): string {
  if (offers.failed) return "";
  // A server that was asked for a word says how many match it, not how many there are.
  if (source.grouped || (tidy(text) && offers.server)) return "Browse all";
  const total = Math.max(offers.server?.total ?? 0, items.length);
  return total > MANY ? `Browse all ${total.toLocaleString("en-US")}` : "";
}

function sayHint({ source, max, value }: PickerState): string {
  if (source.hint) return source.hint;
  return max === undefined ? "" : `${value.length} selected. Up to ${max}.`;
}

/** What else can be done from the open list. */
function Below({ picker }: { picker: PickerState }) {
  const add = picker.source.add;
  const browse = sayBrowse(picker);
  const hint = sayHint(picker);
  const every = picker.many && picker.value.length > 2;
  if (![browse, hint, add, every].some(Boolean)) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5 border-t px-3 py-1.5 max-md:pb-[max(0.375rem,env(safe-area-inset-bottom))]">
      {browse && <Button type="button" variant="link" className={LINK} onClick={() => picker.browse()}>{browse}</Button>}
      {add && <Button type="button" variant="link" className={LINK} onClick={add.onSelect}><Plus aria-hidden />{add.label}</Button>}
      {every && <Button type="button" variant="link" className={LINK} onClick={picker.removeAll}>Remove all</Button>}
      {hint && <span className="min-w-0 flex-[1_1_10rem] text-xs text-muted-foreground">{hint}</span>}
    </div>
  );
}
