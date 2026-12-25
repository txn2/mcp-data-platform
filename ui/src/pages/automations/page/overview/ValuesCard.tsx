import type { Param } from "@/api/automations/one";
import { DocumentCard } from "@/components/ui/document-parts";
import { Few } from "../../parts/Few";
import { asked, nameOf, sayType, sayValue } from "../../run/values";
import type { One } from "../useOne";

const FEW = 6;

function whenEmpty(p: Param): string {
  if (p.bind) return "From the sign-in of the person who runs it";
  if (p.default !== undefined) return `If empty: ${sayValue(p.default, p.type)}`;
  return p.required ? "Needed" : "Can be empty";
}

function Line({ param: p }: { param: Param }) {
  return (
    <li className="flex items-start justify-between gap-4 border-t py-2 first:border-t-0">
      <span className="min-w-0 flex-1 wrap-anywhere">
        <span className="block font-medium">{nameOf(p)}</span>
        {p.description && <span className="line-clamp-3 text-muted-foreground">{p.description}</span>}
      </span>
      <span className="w-2/5 shrink-0 wrap-anywhere md:w-56">{sayType(p)}<span className="block text-xs text-muted-foreground">{whenEmpty(p)}</span></span>
    </li>
  );
}

/** What a run asks for. */
export function ValuesCard({ one: { full, row } }: { one: One }) {
  const params = full.contract.params ?? [];
  const list = [...asked(params), ...params.filter((p) => p.bind)];
  if (row.library) return null;
  return (
    <DocumentCard title="Values for a run" sub={list.length > 0 && "You fill them in when you run it. A schedule has its own values."}>
      {list.length === 0 ? <p className="text-muted-foreground">None. Every run does the same work.</p> : (
        <Few items={list} most={FEW}>{(shown) => <ul>{shown.map((p) => <Line key={p.name} param={p} />)}</ul>}</Few>
      )}
    </DocumentCard>
  );
}
