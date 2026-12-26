import type { PromptRow } from "@/api/prompts/types";
import type { ListColumn } from "@/components/ui/list";
import { sayWhen } from "@/lib/values";
import { promptColumns, type Naming } from "../list/columns";
import { STATUS, titlesIn } from "../parts/words";
import { sayMore, sayPeople, sayRequest, sayStanding } from "./words";

const Quiet = ({ children }: { children: string }) => <span className="block truncate text-muted-foreground">{children}</span>;

const Owner = ({ p, ownerOf }: { p: PromptRow; ownerOf: Naming["ownerOf"] }) => (
  <span className="grid">
    <span className="truncate" title={ownerOf(p)}>{ownerOf(p)}</span>
    {p.owner_left && <Quiet>Has left</Quiet>}
  </span>
);

const owner = (label: string, { ownerOf }: Naming): ListColumn<PromptRow> => ({ id: "owner", label, text: ownerOf, cell: (p) => <Owner p={p} ownerOf={ownerOf} />, width: 150, order: "text" });

const cut = (text: string) => <span className="block truncate" title={text}>{text}</span>;

/** The columns of everyone's prompts. */
export function everyColumns(naming: Naming, used: boolean): ListColumn<PromptRow>[] {
  const shared = new Map(promptColumns(naming, used).map((c) => [c.id, c]));
  const keep = (id: string, more: Partial<ListColumn<PromptRow>> = {}) => (shared.has(id) ? [{ ...shared.get(id)!, ...more }] : []);
  return [
    owner("Owner", naming),
    { id: "for", label: "Available to", text: (p) => sayPeople(p, naming.personaOf), cell: (p) => cut(sayPeople(p, naming.personaOf)), width: 124, order: "text" },
    { id: "status", label: "Status", text: sayStanding, cell: (p) => <span className="grid"><span>{STATUS[p.status]}</span>{sayMore(p) && <Quiet>{sayMore(p)}</Quiet>}</span>, width: 130, order: "text" },
    ...keep("runs", { width: 64 }),
    ...keep("last_run", { width: 104 }),
    ...keep("collection", { hidden: false, width: 124 }),
    ...keep("changed"),
    ...keep("tags"),
    ...keep("description", { hidden: true }),
  ];
}

/** The columns of what waits for an answer. */
export const requestColumns = (naming: Naming): ListColumn<PromptRow>[] => [
  owner("Requested by", naming),
  { id: "wants", label: "Request", text: (p) => (p.request ? sayRequest(p.request, titlesIn(p, naming.personaOf)) : ""), cell: (p) => cut(p.request ? sayRequest(p.request, titlesIn(p, naming.personaOf)) : ""), width: 200 },
  { id: "asked", label: "Requested", text: (p) => (p.request ? sayWhen(new Date(p.request.asked_at)) : ""), width: 120, order: "time" },
  { id: "message", label: "Message", text: (p) => p.request?.message || "None", cell: (p) => (p.request?.message ? cut(p.request.message) : <Quiet>None</Quiet>), width: 300 },
];
