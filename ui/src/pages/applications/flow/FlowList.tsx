import type { ReactNode } from "react";
import { TriangleAlert } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import type { ItemDoing } from "./ItemSide";
import { relatedTo, type AppFlow, type Item } from "./items";

const Name = ({ item: { name, problem } }: { item: Item }) => (problem ? <span className="text-destructive">{name} <span className="text-xs">({problem.word})</span></span> : <>{name}</>);

const Names = ({ items }: { items: Item[] }) => <>{items.map((i, n) => <span key={i.id}>{n > 0 && ", "}<Name item={i} /></span>)}</>;

const Fact = ({ label, children }: { label: string; children: ReactNode }) => <><dt className="text-muted-foreground">{label}</dt><dd className="min-w-0 wrap-anywhere">{children}</dd></>;

function AutomationCard({ item, flow, pathOf, go }: { item: Item; flow: AppFlow } & Omit<ItemDoing, "onSelect">) {
  const path = pathOf(item.id);
  return (
    <li className="rounded-lg border bg-card px-3.5 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="min-w-0 flex-1 font-semibold wrap-anywhere">{item.name}</h3>
        {item.mark && <Badge variant="outline">{item.mark}</Badge>}
        {path && <Button type="button" variant="outline" aria-label={`Open flow of ${item.name}`} onClick={() => go(path)}>Open flow</Button>}
      </div>
      {item.does && <p className="wrap-anywhere">{item.does}</p>}
      {item.problem && <p className="mt-1 flex items-start gap-1.5 text-destructive"><TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />{item.problem.text}</p>}
      <dl className="mt-2 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3.5 gap-y-1">
        <Fact label="Starts">{item.under}</Fact>
        {relatedTo(flow, [item.id]).map((r) => <Fact key={r.title} label={r.title}><Names items={r.items} /></Fact>)}
      </dl>
    </li>
  );
}

/** The same as a list: each automation with what it reads and writes, then what no automation uses. */
export function FlowList({ flow, pathOf, go }: { flow: AppFlow } & Omit<ItemDoing, "onSelect">) {
  const automations = flow.items.filter((i) => i.kind === "script");
  const known = new Set(automations.flatMap((a) => [a.id, ...relatedTo(flow, [a.id]).flatMap((r) => r.items.map((i) => i.id))]));
  const rest = flow.items.filter((i) => !known.has(i.id));
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {automations.length > 0 && <ul aria-label="Automations" className="grid grid-cols-[minmax(0,1fr)] gap-2.5">{automations.map((a) => <AutomationCard key={a.id} item={a} flow={flow} pathOf={pathOf} go={go} />)}</ul>}
      {rest.length > 0 && (
        <section aria-label="Other parts" className="rounded-lg border bg-card px-3.5 py-3">
          <h3 className="font-semibold">{automations.length ? "Not used by an automation" : "Parts"}</h3>
          <ul>{rest.map((i) => <li key={i.id} className="flex flex-wrap items-baseline gap-x-2 py-1">{pathOf(i.id) ? <ItemLink name={i.name} href={inBase(pathOf(i.id))} onOpen={() => go(pathOf(i.id))} /> : <Name item={i} />}<span className="text-xs text-muted-foreground">{i.under}</span></li>)}</ul>
        </section>
      )}
    </div>
  );
}
