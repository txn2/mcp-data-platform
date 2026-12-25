import { useId, useState } from "react";

import type { ToolRow } from "@/api/admin/hooks/tools";
import type { FilterValue } from "@/api/list";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { toolIcon } from "@/lib/toolKinds";
import { compareNames } from "@/lib/sortByName";
import { toolPath } from "@/lib/toolPath";
import { plural, sayCount } from "@/lib/values";
import { EffectMark, StandingMark } from "./ToolMarks";
import { standing, titleOf } from "./words";

export type GroupedBy = "kind" | "conn";

const FIRST = 8;
const OWN = "";

interface Group {
  id: string;
  title: string;
  tools: ToolRow[];
  /** How many there are, which can be more than were read. */
  total: number;
}

/** The connection a tool belongs to. The tools of the platform have none, or get one with each call. */
const connectionOf = (t: ToolRow) => (t.connection_chosen ? OWN : t.connection);

function groupsOf(by: GroupedBy, tools: ToolRow[], counts: FilterValue[]): Group[] {
  const all = new Map<string, Group>();
  const [idOf, titleIn] = by === "kind" ? [(t: ToolRow) => t.kind, (t: ToolRow) => t.kind_name] : [connectionOf, (t: ToolRow) => connectionOf(t) || "No connection of its own"];
  for (const tool of tools) {
    const id = idOf(tool);
    if (!all.has(id)) all.set(id, { id, title: titleIn(tool), tools: [], total: counts.find((c) => c.value === id)?.count ?? 0 });
    all.get(id)!.tools.push(tool);
  }
  const groups = [...all.values()].map((g) => ({ ...g, total: Math.max(g.total, g.tools.length) }));
  // The kinds come in the order of the server, the connections by their names.
  return by === "kind" ? groups : groups.sort((a, b) => Number(a.id === OWN) - Number(b.id === OWN) || compareNames(a.title, b.title));
}

function ToolLine({ tool, counted, go }: { tool: ToolRow; counted: boolean; go: (path: string) => void }) {
  const path = toolPath(tool.name);
  return (
    <li className="grid items-center gap-x-4 gap-y-0.5 border-t py-1.5 md:grid-cols-[minmax(0,1fr)_11rem_7rem_7rem]">
      <a href={inBase(path)} onClick={openHere(() => go(path))} className="grid min-w-0 content-center rounded-sm outline-none hover:text-link hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11">
        <span className="font-medium wrap-anywhere">{titleOf(tool)}</span>
        <code className="text-code text-muted-foreground wrap-anywhere">{tool.name}</code>
      </a>
      <EffectMark effect={tool.effect} />
      <span className="tabular-nums md:text-right">{counted && (tool.calls ? plural(tool.calls, "call") : <span className="text-muted-foreground">No calls</span>)}</span>
      <span>{standing(tool) !== "Shown" && <StandingMark tool={tool} />}</span>
    </li>
  );
}

function OneGroup({ group, by, counted, go, onOnly }: { group: Group; by: GroupedBy; counted: boolean; go: (path: string) => void; onOnly: (id: string) => void }) {
  const [all, setAll] = useState(false);
  const id = useId();
  const { title, tools, total } = group;
  const hidden = tools.filter((t) => t.hidden).length;
  const Icon = by === "kind" ? toolIcon(group.id) : undefined;
  const more = () => (total > tools.length ? onOnly(group.id) : setAll(!all));
  return (
    <Card asChild className="gap-1.5 px-4">
      <section aria-labelledby={id}>
        <h3 id={id} className="flex flex-wrap items-center gap-x-2 text-base font-semibold wrap-anywhere">
          {Icon && <Icon aria-hidden className="size-4 shrink-0" />}{title} <span className="font-normal text-muted-foreground">{sayCount(total)}{hidden > 0 && `, ${sayCount(hidden)} hidden`}</span>
        </h3>
        {by === "conn" && group.id === OWN && <p className="text-muted-foreground">These belong to the platform. Tools for databases, storage and APIs get the connection with each call.</p>}
        <ul>{(all ? tools : tools.slice(0, FIRST)).map((t) => <ToolLine key={t.name} tool={t} counted={counted} go={go} />)}</ul>
        {total > FIRST && <Button type="button" variant="link" className="justify-self-start px-0" onClick={more}>{all ? "Show fewer" : `Show all ${sayCount(total)}`}</Button>}
      </section>
    </Card>
  );
}

/** The tools by what they are for, or by the connection they come from. */
export function Groups({ by, tools, counts, total, ...rest }: { by: GroupedBy; tools: ToolRow[]; counts: FilterValue[]; total: number; counted: boolean; go: (path: string) => void; onOnly: (id: string) => void }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      {groupsOf(by, tools, counts).map((group) => <OneGroup key={group.id} group={group} by={by} {...rest} />)}
      {total > tools.length && <p className="text-muted-foreground">These are the first {sayCount(tools.length)} of {sayCount(total)}. Search or choose a filter to see others.</p>}
    </div>
  );
}
