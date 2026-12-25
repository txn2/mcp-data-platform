import type { PromptGroup, PromptRow } from "@/api/prompts/types";
import type { ListColumn } from "@/components/ui/list";
import type { FilterChoice } from "@/components/ui/list-filters";
import { cn } from "@/lib/utils";
import { plural, sayCount, sayWhen } from "@/lib/values";
import { isNew, isUnused, sayFor, sayStatus, STATUS } from "../parts/words";

// The columns of the lists of prompts, those of administrators included.

export interface Naming {
  /** The name of a person, or "You". */
  ownerOf: (p: PromptRow) => string;
  personaOf: (name: string) => string;
}

const Quiet = ({ children }: { children: string }) => <span className="text-muted-foreground">{children}</span>;
const orNone = (text: string) => (text ? <span className="block truncate" title={text}>{text}</span> : <Quiet>None</Quiet>);

export function sayLastRun(p: PromptRow): string {
  if (p.last_run_at) return sayWhen(new Date(p.last_run_at));
  return isNew(p) ? "Not yet" : "Never";
}

const Description = ({ text }: { text: string }) => (text ? <span className="line-clamp-2 whitespace-normal wrap-anywhere" title={text.slice(0, 400)}>{text}</span> : <Quiet>No description</Quiet>);

const Status = ({ p }: { p: PromptRow }) => (
  <span className="grid">
    <span>{STATUS[p.status]}{!p.enabled && ", off"}</span>
    {p.request && <Quiet>Waiting for review</Quiet>}
  </span>
);

const runs = (): ListColumn<PromptRow>[] => [
  { id: "runs", label: "Runs", text: (p) => sayCount(p.runs), width: 80, order: "amount", number: true },
  { id: "last_run", label: "Last run", text: sayLastRun, cell: (p) => <span className={cn(isUnused(p) && "text-muted-foreground")}>{sayLastRun(p)}</span>, width: 110, order: "time" },
];

/** `used`: this server records runs. `sameStatus`: every prompt has the same one. */
export const promptColumns = ({ ownerOf, personaOf }: Naming, used: boolean, sameStatus = false): ListColumn<PromptRow>[] => [
  { id: "description", label: "Description", text: (p) => p.description || "None", cell: (p) => <Description text={p.description} />, width: 260 },
  { id: "status", label: "Status", text: sayStatus, cell: (p) => <Status p={p} />, width: 136, order: "text", hidden: sameStatus },
  ...(used ? runs() : []),
  { id: "owner", label: "Owner", text: ownerOf, width: 130, order: "text" },
  { id: "for", label: "For", text: (p) => sayFor(p, personaOf), width: 130, order: "text" },
  { id: "collection", label: "Collection", text: (p) => p.collection || "None", cell: (p) => orNone(p.collection ?? ""), width: 150, order: "text", hidden: true },
  { id: "tags", label: "Tags", text: (p) => p.tags.join(", ") || "None", cell: (p) => orNone(p.tags.join(", ")), width: 130, order: "text", hidden: true },
  { id: "changed", label: "Changed", text: (p) => (p.system ? "Never" : sayWhen(new Date(p.updated_at))), width: 110, order: "time", hidden: true },
];

/** A column for each attribute of the prompts shown, off until it is asked for. */
export function attributeColumns(rows: PromptRow[]): ListColumn<PromptRow>[] {
  const known = new Map(rows.flatMap((r) => r.attributes).map((a) => [a.filter, a.label]));
  const held = (p: PromptRow, filter: string) => p.attributes.find((a) => a.filter === filter)?.values.join(", ") ?? "";
  return [...known].map(([filter, label]) => ({ id: filter, label, text: (p) => held(p, filter) || "None", cell: (p) => orNone(held(p, filter)), width: 120, hidden: true }));
}

/** What stands beside the name of a collection and under it: how many prompts, and what belongs in it. */
export type AboutGroups = Map<string, { note: string; text?: string }>;

export function aboutGroups(groups: PromptGroup[], counted: FilterChoice[]): AboutGroups {
  const text = new Map(groups.map((g) => [g.id, g.description]));
  return new Map(counted.map(({ value, count }) => [value, { note: count === undefined ? "" : plural(count, "prompt"), text: text.get(value) || undefined }]));
}
