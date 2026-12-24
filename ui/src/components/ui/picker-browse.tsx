import * as React from "react";

import type { PickItem } from "@/lib/picker";
import { ALL, CHOSEN, useBrowse, type Browsing } from "@/lib/pickerBrowse";
import type { PickerState } from "@/lib/pickerState";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { boxClass } from "./field";
import { ItemPicture, ItemWords } from "./picker-item";
import { Loading, NotLoaded } from "./say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./select";
import { Sheet } from "./sheet";

const ASK = { title: "Close without using these?", text: "What you ticked in this list is not added.", leave: "Close the list", stay: "Keep choosing" };

/** The whole list, for a person who does not know the name. Nothing is chosen until Done. */
export function PickerBrowse({ picker, start }: { picker: PickerState; start: { text: string; chosen: boolean } }) {
  const { source, many, max } = picker;
  const browse = useBrowse(picker, start);
  const { over, picked } = browse;
  const cancel = () => picker.browsed(null);
  const count = many ? `${picked.length}${max === undefined ? "" : ` of up to ${max}`} selected` : "";
  return (
    <Sheet
      open
      wide
      title={picker.label}
      dirty={browse.dirty}
      question={ASK}
      onClose={cancel}
      footer={
        <>
          <span role={over ? "alert" : undefined} className={cn("mr-auto min-w-0 self-center", over ? "text-destructive" : "text-muted-foreground")}>{over || count}</span>
          <Button type="button" variant="outline" onClick={cancel}>Cancel</Button>
          <Button type="button" disabled={!browse.ready} onClick={() => picker.browsed(picked, browse.chosen())}>{many ? "Done" : "Choose"}</Button>
        </>
      }
    >
      <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
        <div className="sticky -top-1 z-10 flex flex-wrap gap-2 bg-card py-1">
          <input type="search" aria-label={`Search ${source.word[1]}`} placeholder={source.placeholder.replace(", or type a new one", "")} value={browse.text} className={cn(boxClass, "w-auto flex-[1_1_12.5rem]")} onChange={(e) => browse.search(e.target.value)} />
          <Show browse={browse} many={many} />
        </div>
        <Found picker={picker} browse={browse} />
      </div>
    </Sheet>
  );
}

function Show({ browse, many }: { browse: Browsing; many: boolean }) {
  if (browse.groups.length < 2 && !many) return null;
  return (
    <Select value={browse.group} onValueChange={browse.show}>
      <SelectTrigger aria-label="Show" className="flex-[0_1_13.75rem] max-md:min-w-40"><SelectValue /></SelectTrigger>
      <SelectContent>
        <SelectItem value={ALL}>Everything</SelectItem>
        {many && <SelectItem value={CHOSEN}>Chosen ({browse.picked.length})</SelectItem>}
        {browse.groups.map((g) => <SelectItem key={g} value={g}>{g}</SelectItem>)}
      </SelectContent>
    </Select>
  );
}

function sayFound({ count, total, beyond, group, typed }: Browsing, [one, several]: [string, string]): string {
  const found = plural(count, one, several);
  if (beyond) return `${found}. There are ${beyond.toLocaleString("en-US")}: search to find the others.`;
  return typed || group !== ALL ? `${found} of ${total.toLocaleString("en-US")}` : found;
}

function Found({ picker, browse }: { picker: PickerState; browse: Browsing }) {
  const { offers, shown, more } = browse;
  const list = React.useRef<HTMLDivElement>(null);
  const [from, setFrom] = React.useState<number | null>(null);
  React.useEffect(() => {
    if (from === null) return;
    list.current?.querySelectorAll<HTMLInputElement>("input")[from]?.focus();
    setFrom(null);
  }, [from]);
  if (offers.failed && shown.length === 0) return <NotLoaded small what="The list" still="What you already chose is kept." onRetry={offers.retry} />;
  if (offers.loading && shown.length === 0) return <Loading label="Looking" />;
  return (
    <div>
      <div role="status" className="pb-1.5 text-xs text-muted-foreground">{sayFound(browse, picker.source.word)}</div>
      <div ref={list}>{shown.map((item) => <Row key={item.id} item={item} picker={picker} on={browse.picked.includes(item.id)} typed={browse.typed} onFlip={browse.flip} />)}</div>
      {shown.length === 0 && <NoneHere browse={browse} word={picker.source.word[0]} />}
      {more > 0 && <Button type="button" variant="outline" className="mt-2.5" onClick={() => { setFrom(browse.limit); browse.showMore(); }}>Show {more} more</Button>}
    </div>
  );
}

function NoneHere({ browse: { group, typed, show }, word }: { browse: Browsing; word: string }) {
  return (
    <div className="flex flex-wrap items-center gap-x-2 py-5 text-muted-foreground">
      {group === CHOSEN && !typed ? "Nothing is selected." : `No ${word} matches.`}
      {group !== ALL && <Button type="button" variant="link" onClick={() => show(ALL)}>Look in everything</Button>}
    </div>
  );
}

const inPlaceOfDetail = (item: PickItem): PickItem => (item.trouble ? { ...item, detail: `${item.trouble.charAt(0).toUpperCase()}${item.trouble.slice(1)}` } : item);

function Row({ item, picker, on, typed, onFlip }: { item: PickItem; picker: PickerState; on: boolean; typed: string; onFlip: (item: PickItem, on: boolean) => void }) {
  const reason = on ? "" : (item.reason ?? picker.refuse?.(item) ?? "");
  return (
    <label className={cn("flex min-h-11 cursor-pointer items-start gap-2.5 border-b px-1 py-1.75 last:border-b-0 hover:bg-accent", reason && "cursor-default text-muted-foreground")}>
      <input type={picker.many ? "checkbox" : "radio"} name="picker-browse" className="mt-2 size-4 shrink-0 accent-primary outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-1 focus-visible:outline-ring max-md:mt-1.5 max-md:size-5.5" checked={on} disabled={reason !== ""} onChange={(e) => onFlip(item, e.target.checked)} />
      <ItemPicture item={item} />
      <ItemWords whole item={inPlaceOfDetail(item)} typed={typed} reason={reason} />
    </label>
  );
}
