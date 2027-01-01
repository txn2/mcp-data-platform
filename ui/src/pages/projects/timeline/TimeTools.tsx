import { useState } from "react";
import { ChevronLeft, ChevronRight, ListFilter, ZoomOut } from "lucide-react";

import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button, IconButton } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { Form } from "@/components/ui/form";
import { FiltersInUse, type InUse } from "@/components/ui/list-filters";
import { FindBox } from "../parts";
import { TimeFilters } from "./TimeFilters";
import { useSaidLook, type ToolsProps } from "./timeAsked";
import { dayOf, dayStart, lastOf, NO_FILTERS, RANGES, saySpan, shifted, spanWords, type RangeKey } from "./timeWords";

const VIEWS = [{ value: "time" as const, label: "Timeline", text: "Timeline" }, { value: "log" as const, label: "List", text: "List" }];

/** What the timeline is about: how it is drawn, what is looked for, and the time. */
export function TimeTools(props: ToolsProps) {
  const { look, view, phone, offered, hasSubs, onLook } = props;
  const [open, setOpen] = useState(false);
  const wrong = (offered?.wrong ?? 0) > 0 || look.wrong;
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div className="max-md:order-1"><SegmentedControl label="View" value={view} onChange={(v) => onLook({ view: v, cell: null })} options={VIEWS} /></div>
        <FindBox label="Search timeline" value={look.q} onChange={(q) => onLook({ q, cell: null })} className="min-w-40 flex-1 max-md:basis-full md:max-w-70" />
        {wrong && <Button type="button" variant="outline" aria-pressed={look.wrong} className="max-md:order-1 aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:text-link" onClick={() => onLook({ wrong: !look.wrong, cell: null })}>Failed</Button>}
        <Button type="button" variant="outline" className="max-md:order-1" onClick={() => setOpen(true)}><ListFilter aria-hidden />Filters</Button>
        {hasSubs && !phone && <CheckField label="Include sub-projects" value={look.sub} onChange={(sub) => onLook({ sub, cell: null })} />}
      </div>
      <Times {...props} />
      <InUseNow look={look} offered={offered} phone={phone} onLook={onLook} />
      {open && <TimeFilters {...props} onClose={() => setOpen(false)} />}
    </div>
  );
}

/** Whether there is anything before and after the time that is shown. */
function endsOf(span: ToolsProps["span"], offered: ToolsProps["offered"]) {
  const end = lastOf(offered?.planned_to);
  const first = offered?.first_at ? new Date(offered.first_at) : null;
  return { end, atFirst: !span || (first !== null && span.from <= first), atLast: !span || span.to >= end };
}

function Times({ look, phone, span, offered, onLook, onOut }: ToolsProps) {
  const [asking, setAsking] = useState(false);
  const { atFirst, atLast, end } = endsOf(span, offered);
  const go = (way: -1 | 1) => {
    if (span) onLook({ range: "own", ...spanWords(shifted(span.from, span.to, way, end)), cell: null });
  };
  const choose = (range: RangeKey) => {
    setAsking(range === "own");
    if (range !== "own") onLook({ range, cell: null });
  };
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <SegmentedControl label="Time" value={asking ? "own" : look.range} onChange={choose} options={RANGES.map((r) => ({ value: r.value, label: r.label, text: phone ? r.short : r.label }))} />
        <span className="flex items-center gap-1">
          <IconButton label="Earlier" variant="ghost" disabled={atFirst} onClick={() => go(-1)}><ChevronLeft aria-hidden /></IconButton>
          <b role="status" className="font-semibold">{span ? saySpan(span.from, span.to) : "All time"}</b>
          <IconButton label="Later" variant="ghost" disabled={atLast} onClick={() => go(1)}><ChevronRight aria-hidden /></IconButton>
        </span>
        {onOut && <Button type="button" variant="link" onClick={onOut}><ZoomOut aria-hidden />Back</Button>}
      </div>
      {asking && <OwnDays start={span} onDone={(days) => { setAsking(false); onLook({ range: "own", ...days, cell: null }); }} onCancel={() => setAsking(false)} />}
    </>
  );
}

function OwnDays({ start, onDone, onCancel }: { start: { from: Date; to: Date } | null; onDone: (days: { from: string; to: string }) => void; onCancel: () => void }) {
  const [from, setFrom] = useState(dayOf(start?.from ?? dayStart(-29)));
  const [to, setTo] = useState(dayOf(start ? new Date(start.to.getTime() - 1) : new Date()));
  return (
    <Form aria-label="Custom range" className="flex flex-wrap items-start gap-3" onSubmit={() => onDone({ from, to })}>
      <DateField label="From" required className="w-40 max-md:flex-1" value={from} onChange={setFrom} />
      <DateField label="To" required className="w-40 max-md:flex-1" value={to} onChange={setTo} check={(v) => (v < from ? "The end date is before the start date." : "")} />
      <div className="flex gap-2 max-md:basis-full md:pt-6">
        <Button type="submit">Apply</Button>
        <Button type="button" variant="ghost" onClick={onCancel}>Cancel</Button>
      </div>
    </Form>
  );
}

function InUseNow({ look, offered, phone, onLook }: Pick<ToolsProps, "look" | "offered" | "phone" | "onLook">) {
  const said = useSaidLook(look, offered, phone);
  if (said.length === 0) return null;
  const items: InUse[] = said.map(({ id, label, off }) => ({ id, label, onRemove: () => onLook({ ...off, cell: null }) }));
  return <FiltersInUse items={items} onClear={() => onLook({ ...NO_FILTERS, cell: null })} />;
}
