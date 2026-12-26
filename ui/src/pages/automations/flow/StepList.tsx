import { Split } from "lucide-react";

import { AroundHead, EndPlace, Group, LeavePlace, LineLink, StartHead } from "./places";
import type { Shown } from "./shown";
import { StepRow } from "./StepRow";
import type { Item } from "./tree";

type Decides = Extract<Item, { kind: "if" }>;

function OnlyIf({ item, shown }: { item: Decides; shown: Shown }) {
  return (
    <Group>
      <div className="flex items-start gap-2.5">
        <Split aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        <div className="grid min-w-0 flex-1 gap-0.5"><b className="font-semibold">Only if</b><code className="font-mono text-code text-muted-foreground wrap-anywhere">{item.text}</code></div>
        <LineLink line={item.line} shown={shown} />
      </div>
      {item.yes.length > 0 ? <StepList items={item.yes} shown={shown} /> : <p className="text-muted-foreground">Nothing is done.</p>}
      {item.no.length > 0 && <><b className="font-semibold">If not</b><StepList items={item.no} shown={shown} /></>}
    </Group>
  );
}

function One({ item, shown }: { item: Item; shown: Shown }) {
  switch (item.kind) {
    case "step": return <><StepRow step={item.step} no={item.no} shown={shown} />{shown.chosen === item.id && shown.detail}</>;
    case "if": return <OnlyIf item={item} shown={shown} />;
    case "leave": return <LeavePlace />;
    case "start": return <div className="grid gap-2"><StartHead text={item.text} /><StepList items={item.items} shown={shown} /></div>;
    case "loop":
    case "function": return <Group><AroundHead item={item} shown={shown} />{!shown.closed.has(item.id) && <StepList items={item.items} shown={shown} />}</Group>;
    default: return <EndPlace item={item} shown={shown} />;
  }
}

/** The steps one below the other, and in each group what belongs to it. */
export function StepList({ items, shown }: { items: Item[]; shown: Shown }) {
  return <ol className="grid grid-cols-[minmax(0,1fr)] gap-2">{items.map((item) => <li key={item.id} className="grid grid-cols-[minmax(0,1fr)] gap-2"><One item={item} shown={shown} /></li>)}</ol>;
}
