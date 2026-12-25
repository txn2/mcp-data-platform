import { useState } from "react";
import { Plus, X } from "lucide-react";

import { useDefinitionUses, type OneDefinition, type UseRow } from "@/api/portal/hooks/definitions";
import { Button, IconButton } from "@/components/ui/button";
import { Loading, NotLoaded } from "@/components/ui/say";
import { EMPTY_LIST } from "@/lib/list";
import { markdownToPlainText } from "@/lib/markdownText";
import { useDebounced } from "@/lib/useDebounced";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { short } from "../insights/words";
import { CountedTitle, FindAmong, ShowMore } from "../parts/CardParts";
import { columnPath } from "../parts/catalogPlaces";
import type { Navigate } from "../parts/KnowledgeFrame";
import { Lines, RefLink } from "../parts/RefLink";
import { Part } from "../parts/ThingPage";
import { WORDS } from "./words";

const FIRST = 10;
/** The most that one answer holds. Past it, a search finds the rest. */
const MOST = 200;
const PAUSE = 300;
const LINE = 110;

function Use({ row, onNavigate, onOff, tables }: { row: UseRow; onNavigate: Navigate; tables: boolean; /** Left out where the reader may not change it. */ onOff?: () => void }) {
  const about = short(markdownToPlainText(row.description), LINE);
  const off = tables ? `Take ${row.name} out` : `Take it off ${row.name}${row.column ? `, ${row.column}` : ""}`;
  return (
    <li className="flex items-center gap-1">
      <div className="grid min-w-0 flex-1">
        <span><RefLink reference={row.dataset} to={row.column ? columnPath(row.dataset, row.column) : undefined} name={row.name} kind="table" onNavigate={onNavigate} /></span>
        <span className="text-xs text-muted-foreground wrap-anywhere">{row.column ? <>Column <bdi>{row.column}</bdi></> : about || <>In <bdi>{row.connection}</bdi></>}</span>
      </div>
      {onOff && <IconButton label={off} onClick={onOff}><X aria-hidden /></IconButton>}
    </li>
  );
}

function Hidden({ count }: { count: number }) {
  const admin = useAuthStore((s) => s.isAdmin());
  if (!count) return null;
  return <p className="text-muted-foreground">{plural(count, "more table")} {count === 1 ? "is" : "are"} on a connection you do not have access to. {admin ? "You can change that in Admin, under Personas." : "An administrator can give you access."}</p>;
}

type Uses = ReturnType<typeof useDefinitionUses>;

/** In place of the rows: they load, did not load, or there are none. */
function NoRows({ uses: { load, all, total, onAgain }, definition }: { uses: Uses; definition: OneDefinition }) {
  if (load === "loading") return <Loading label="Loading where it is used" />;
  if (load === "failed") return <NotLoaded small what="Where it is used" onRetry={onAgain} />;
  if (total > 0) return null;
  if (all) return <p className="text-muted-foreground">Nothing by that name.</p>;
  return <p className="text-muted-foreground">{WORDS[definition.kind].none}{!definition.writable && " Anyone who can edit the catalog can add one."}</p>;
}

/** The tables and columns that have it, the first ones at once and the rest on demand. */
export function UsesCard({ definition, onNavigate, onAdd, onOff }: { definition: OneDefinition; onNavigate: Navigate; onAdd: () => void; onOff: (row: UseRow) => void }) {
  const { where, tables } = WORDS[definition.kind];
  const [text, setText] = useState("");
  const [limit, setLimit] = useState(FIRST);
  const q = useDebounced(text, PAUSE);
  const uses = useDefinitionUses(definition.reference, { ...EMPTY_LIST, q }, limit);
  const { rows, total, all = 0 } = uses;
  const { writable } = definition;
  const add = writable && <Button type="button" variant="link" className="max-md:min-w-11 px-0" aria-label={tables ? undefined : "Add tables or columns"} onClick={onAdd}><Plus aria-hidden />{tables ? "Add tables" : "Add"}</Button>;
  return (
    <Part title={<CountedTitle count={all} act={add}>{where}</CountedTitle>}>
      <FindAmong count={all} from={FIRST} value={text} onChange={(v) => { setText(v); setLimit(FIRST); }} />
      <NoRows uses={uses} definition={definition} />
      {rows.length > 0 && <Lines label={where}>{rows.map((row) => <Use key={row.reference} row={row} tables={tables} onNavigate={onNavigate} onOff={writable ? () => onOff(row) : undefined} />)}</Lines>}
      <ShowMore shown={rows.length} total={total} most={MOST} onShow={setLimit} />
      <Hidden count={uses.query.data?.hidden ?? 0} />
    </Part>
  );
}
