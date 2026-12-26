import { useState } from "react";

import type { FoundWork, WorkKind, WorkSort } from "@/api/portal/hooks/attributeWork";
import { Button } from "@/components/ui/button";
import { CheckField, ChecksField } from "@/components/ui/choice-field";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Sheet } from "@/components/ui/sheet";
import { SheetButtons } from "@/components/ui/sheet-buttons";
import { sayCount } from "@/lib/values";
import { FindBox } from "@/pages/projects/parts";
import { kindWords, ORDER, type Look } from "./valueAddress";

const SORTS: [WorkSort, string][] = [["name", "Name"], ["owner", "Owner"], ["-changed", "Newest"]];

interface ToolsProps {
  look: Look;
  work: FoundWork;
  phone: boolean;
  onLook: (more: Partial<Look>) => void;
}

/** Narrows what is listed to a word and to kinds. A list of one needs none of it. */
export function ValueTools(props: ToolsProps) {
  const { look, work } = props;
  const narrowed = look.q !== "" || look.kinds.length > 0;
  return work.all > 1 || narrowed || !look.sub ? <Tools {...props} narrowed={narrowed} /> : null;
}

function kindsIn(work: FoundWork, chosen: WorkKind[]): KindCounts {
  const counts = new Map(work.filters.kind?.map((v) => [v.value, v.count]));
  return ORDER.filter((k) => counts.has(k) || chosen.includes(k)).map((k) => ({ id: k, count: counts.get(k) ?? 0 }));
}

function Tools({ look, work, phone, narrowed, onLook }: ToolsProps & { narrowed: boolean }) {
  const kinds = kindsIn(work, look.kinds);
  const several = kinds.length > 1;
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <FindBox label="Search by name or project" value={look.q} onChange={(q) => onLook({ q })} />
        {phone && several && <Kinds kinds={kinds} look={look} onLook={onLook} />}
        {phone && <Sorting sort={look.sort} onSort={(sort) => onLook({ sort })} />}
        {(work.below > 0 || !look.sub) && <CheckField label={`Include sub-projects (${sayCount(work.below)} ${look.sub ? "items" : "more"})`} value={look.sub} onChange={(sub) => onLook({ sub })} />}
      </div>
      {!phone && several && <Chips kinds={kinds} look={look} onLook={onLook} />}
      {narrowed && <Hidden shown={work.total} hidden={work.all - work.total} onAll={() => onLook({ q: "", kinds: [] })} />}
    </div>
  );
}

function Sorting({ sort, onSort }: { sort: WorkSort; onSort: (sort: WorkSort) => void }) {
  return (
    <Select value={sort} onValueChange={(v) => onSort(v as WorkSort)}>
      <SelectTrigger aria-label="Sort" className="w-auto"><SelectValue /></SelectTrigger>
      <SelectContent>{SORTS.map(([v, label]) => <SelectItem key={v} value={v}>{label}</SelectItem>)}</SelectContent>
    </Select>
  );
}

const Hidden = ({ shown, hidden, onAll }: { shown: number; hidden: number; onAll: () => void }) => shown > 0 && hidden > 0 && <p role="status" className="text-xs text-muted-foreground">{sayCount(shown)} shown, {sayCount(hidden)} hidden. <Button type="button" variant="link" size="text" onClick={onAll}>Show all</Button></p>;

type KindCounts = { id: WorkKind; count: number }[];

function Chips({ kinds, look, onLook }: { kinds: KindCounts } & Pick<ToolsProps, "look" | "onLook">) {
  return (
    <div role="group" aria-label="Types" className="flex flex-wrap gap-1.5">
      {kinds.map(({ id, count }) => {
        const on = look.kinds.includes(id);
        const { icon: Icon, many } = kindWords(id);
        return <Button key={id} type="button" variant="outline" aria-pressed={on} className="font-normal aria-pressed:border-primary aria-pressed:bg-selected aria-pressed:text-link" onClick={() => onLook({ kinds: on ? look.kinds.filter((k) => k !== id) : [...look.kinds, id] })}><Icon aria-hidden />{many} <span className="text-muted-foreground">{sayCount(count)}</span></Button>;
      })}
    </div>
  );
}

function Kinds({ kinds, look, onLook }: { kinds: KindCounts } & Pick<ToolsProps, "look" | "onLook">) {
  const [open, setOpen] = useState(false);
  const [now, setNow] = useState<string[]>([]);
  const start = () => { setNow(look.kinds); setOpen(true); };
  const done = () => { onLook({ kinds: ORDER.filter((k) => now.includes(k)) }); setOpen(false); };
  return (
    <>
      <Button type="button" variant="outline" onClick={start}>Types{look.kinds.length > 0 && ` (${look.kinds.length})`}</Button>
      {open && (
        <Sheet open kind="small" title="Types" dirty={false} onClose={() => setOpen(false)} onSubmit={done} footer={<SheetButtons onClose={() => setOpen(false)}>Show</SheetButtons>}>
          <ChecksField label="Types" help="If none is selected, all types are shown." value={now} onChange={setNow} options={kinds.map(({ id, count }) => ({ value: id, label: `${kindWords(id).many} (${sayCount(count)})` }))} />
        </Sheet>
      )}
    </>
  );
}
