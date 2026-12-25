import { useState } from "react";

import type { ScratchColumn, ScratchDetail } from "@/api/tables/scratch";
import { PersonName } from "@/components/patterns/Person";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Few, withCount } from "@/pages/connections/parts";
import type { Keeping } from "../useKeeping";
import { sayType } from "../words";

const FEW = 12;
const FOUND = 50;

export function ColumnsCard({ table: t, keep }: { table: ScratchDetail; keep: Keeping }) {
  const [text, setText] = useState("");
  const all = t.declared_columns;
  const word = text.trim().toLowerCase();
  const found = all.filter((c) => !word || c.name.toLowerCase().includes(word) || sayType(c.type).toLowerCase().includes(word));
  return (
    <SectionCard title={withCount("Columns", all.length)}>
      {all.length === 0 && <Unknown table={t} keep={keep} />}
      <div className="grid gap-2">
        {all.length > FEW && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search columns" aria-label="Search columns" />}
        <Few key={word} items={found} few={word ? FOUND : FEW} label="Columns" idOf={(c) => c.name}>{(c) => <Column column={c} />}</Few>
        {all.length > 0 && found.length === 0 && <p role="status" className="text-muted-foreground">No column matches.</p>}
      </div>
    </SectionCard>
  );
}

const Column = ({ column: { name, type } }: { column: ScratchColumn }) => (
  <li className="grid items-baseline gap-x-3 border-b py-1.5 last:border-b-0 sm:grid-cols-[3fr_2fr]">
    <span className="min-w-0 font-mono text-code wrap-anywhere">{name}</span>
    <span className="text-muted-foreground">{sayType(type)} <span className="font-mono text-code">{type}</span></span>
  </li>
);

function Unknown({ table: t, keep }: { table: ScratchDetail; keep: Keeping }) {
  if (!t.may_change) return <p className="text-muted-foreground">The columns are not known. <PersonName email={t.made_by} /> or an administrator can make the table again to read them.</p>;
  return (
    <div className="grid justify-items-start gap-2">
      <p className="text-muted-foreground">The columns are not known. Make the table again to read them from the file.</p>
      {(t.state === "ok" || t.state === "pinned") && <Button type="button" variant="outline" busy={keep.busy === t.id && "Making it again…"} onClick={() => keep.update(t)}>Make it again</Button>}
    </div>
  );
}
