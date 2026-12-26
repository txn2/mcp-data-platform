import { useState } from "react";
import { Layers } from "lucide-react";

import { FOUND_KINDS, type FoundKind } from "@/api/portal/hooks/knowledgeSearch";
import { Button } from "@/components/ui/button";
import { ChecksField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { sayCount } from "@/lib/values";
import { KIND } from "./kinds";
import type { Search } from "./useAsked";

/** How many there are of each kind: that fit, once something is searched, and in all before. */
function useCounts({ answer, held, searches }: Search) {
  const known = held.data;
  const kinds = known ? known.map((k) => k.kind) : (answer?.kinds.map((k) => k.kind) ?? []);
  const end = (kind: FoundKind) => {
    if (!searches) {
      const count = known?.find((k) => k.kind === kind)?.count;
      return count === undefined ? "" : sayCount(count);
    }
    const n = answer?.kinds.find((k) => k.kind === kind);
    if (!n || n.failed) return <span aria-label="unknown">–</span>;
    return n.more ? `${sayCount(n.matched)}+` : sayCount(n.matched);
  };
  return FOUND_KINDS.filter((k) => kinds.includes(k)).map((value) => ({ value, label: KIND[value].many, end: end(value) }));
}

/** Which kinds are searched, each with how many there are. */
export function Kinds({ search, label = "Types" }: { search: Search; label?: string }) {
  const { asked, change } = search;
  const options = useCounts(search);
  return (
    <div className="relative grid grid-cols-[minmax(0,1fr)] gap-1">
      <ChecksField label={label} value={asked.kinds} onChange={(kinds) => change({ kinds })} options={options} help={asked.kinds.length === 0 ? "If nothing is selected, all types are shown." : undefined} />
      {asked.kinds.length > 0 && <Button type="button" variant="link" className="justify-self-start px-0 md:absolute md:-top-0.5 md:right-0" onClick={() => change({ kinds: [] })}>All types</Button>}
    </div>
  );
}

/** On a phone the kinds stand behind a button. */
export function KindsButton({ search, className }: { search: Search; className?: string }) {
  const [open, setOpen] = useState(false);
  const n = search.asked.kinds.length;
  return (
    <>
      <Button type="button" variant="outline" className={className} aria-haspopup="dialog" onClick={() => setOpen(true)}><Layers aria-hidden />Types{n > 0 && <b>{n}</b>}</Button>
      <Sheet kind="small" open={open} onClose={() => setOpen(false)} title="Filter by type" startAt="title" footer={<Button type="button" onClick={() => setOpen(false)}>Show</Button>}><Kinds search={search} /></Sheet>
    </>
  );
}
