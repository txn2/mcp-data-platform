import { useState } from "react";
import { Package, Plus } from "lucide-react";

import type { PartKind } from "@/api/applications/types";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { CheckField } from "@/components/ui/choice-field";
import { Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { plural } from "@/lib/values";
import { neverReleased, type AppPage } from "../page/asks";
import { KINDS, pageOf } from "../words";
import { AddPartsSheet } from "./AddPartsSheet";
import { AddTablesSheet } from "./AddTablesSheet";
import { InterfaceSheet } from "./InterfaceSheet";
import { PartItem, type PartDoing } from "./PartItem";
import { GROUP, ORDER, rowsOf, shownOf, type Look, type PartRow } from "./partRows";
import { PartsView } from "./PartsView";
import { RemovePart } from "./RemovePart";
import { SiteModeSheet } from "./SiteModeSheet";
import { useQueryPart } from "./useQueryPart";

const SEARCH_FROM = 8;
const FEW = 12;

type Open = { is: "add" | "tables" | "interface" } | { is: "remove" | "mode"; row: PartRow };

/** How the list is narrowed, kept in the address so that a link shows the same. */
function useLook(currentPath: string, page: AppPage): [Look, (next: Partial<Look>) => void] {
  const [query, put] = useQueryPart(currentPath, page.go);
  const kind = query.get("kind") as PartKind | null;
  const look: Look = { text: query.get("q") ?? "", kind: kind && ORDER.includes(kind) ? kind : "all", changed: query.get("changed") === "yes" };
  return [look, (next) => {
    const now = { ...look, ...next };
    put({ q: now.text, kind: now.kind === "all" ? "" : now.kind, changed: now.changed ? "yes" : "" });
  }];
}

/** How many there are, and how they stand beside the last release. */
function sayParts({ detail }: AppPage, shown: number): string {
  const all = detail.parts.length;
  if (shown < all) return `${plural(shown, "part")} of ${all}`;
  const changed = detail.pending?.length ?? 0;
  if (neverReleased(detail)) return `${plural(all, "part")}. Nothing is released yet.`;
  const last = detail.current_release?.number;
  return changed ? `${plural(all, "part")}. ${plural(changed, "part")} changed since release ${last}.` : `${plural(all, "part")}. All of them are the same as in release ${last}.`;
}

/** Which kinds there are, as a choice. */
function KindSelect({ rows, value, onChange }: { rows: PartRow[]; value: Look["kind"]; onChange: (kind: Look["kind"]) => void }) {
  const kinds = ORDER.filter((k) => rows.some((r) => r.part.kind === k));
  if (kinds.length < 2) return null;
  return (
    <Select value={value} onValueChange={(v) => onChange(v as Look["kind"])}>
      <SelectTrigger aria-label="Kind of part" className="w-fit"><SelectValue /></SelectTrigger>
      <SelectContent>
        <SelectItem value="all">All kinds</SelectItem>
        {kinds.map((k) => <SelectItem key={k} value={k}>{GROUP[k]}</SelectItem>)}
      </SelectContent>
    </Select>
  );
}

function Group({ kind, rows, doing, onInterface, ...page }: AppPage & { kind: PartKind; rows: PartRow[]; doing: PartDoing; onInterface: () => void }) {
  const [all, setAll] = useState(false);
  const { contract_version } = page.detail.application;
  const title = GROUP[kind];
  return (
    <section aria-label={title}>
      <h3 className="font-semibold">
        {title} <span className="font-normal text-muted-foreground">{rows.length}</span>
        {kind === "site" && contract_version !== undefined && <span className="ml-2 font-normal text-muted-foreground">Interface version {contract_version}{page.mayEdit && <Button type="button" variant="link" size="xs" className="px-1" aria-label="Change the interface version" onClick={onInterface}>Change…</Button>}</span>}
      </h3>
      {kind === "site" && <p className="text-xs text-muted-foreground">The interface version tells which sites still work with the application. Raise it when a change here would break them.</p>}
      {kind === "asset" && <p className="text-xs text-muted-foreground">They keep working. New assets cannot be added: a page belongs in a site now.</p>}
      <ul className="divide-y">{(all ? rows : rows.slice(0, FEW)).map((row) => <PartItem key={`${kind}:${row.part.id}`} {...page} row={row} doing={doing} />)}</ul>
      {rows.length > FEW && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${rows.length} ${KINDS[kind].many}`}</Button>}
    </section>
  );
}

interface ToolsProps {
  page: AppPage;
  rows: PartRow[];
  look: Look;
  onLook: (next: Partial<Look>) => void;
  open: (next: Open) => void;
}

/** Finding a part, and adding one. */
function Tools({ page: { detail, mayEdit }, rows, look, onLook, open }: ToolsProps) {
  const changes = !neverReleased(detail) && rows.some((r) => r.change);
  return (
    <div className="flex flex-wrap items-center gap-2">
      {rows.length > SEARCH_FROM && <SearchInput type="search" className="max-w-80 flex-1 max-md:basis-full max-md:max-w-none" placeholder="Search parts" aria-label="Search parts" value={look.text} maxLength={100} onChange={(e) => onLook({ text: e.target.value })} />}
      <KindSelect rows={rows} value={look.kind} onChange={(kind) => onLook({ kind })} />
      {(changes || look.changed) && <CheckField label={`Only changed since release ${detail.current_release?.number ?? ""}`} value={look.changed} onChange={(changed) => onLook({ changed })} />}
      <span className="flex-1" />
      {mayEdit && !rows.some((r) => r.part.kind === "schema") && <Button type="button" variant="ghost" onClick={() => open({ is: "tables" })}>Add database tables…</Button>}
      {mayEdit && <Button type="button" variant="outline" onClick={() => open({ is: "add" })}><Plus aria-hidden />Add parts…</Button>}
    </div>
  );
}

function List({ currentPath, open, ...page }: AppPage & { currentPath: string; open: (next: Open) => void }) {
  const { detail, id, admin, go } = page;
  const [look, setLook] = useLook(currentPath, page);
  const rows = rowsOf(detail);
  const shown = shownOf(rows, look);
  const toReleases = admin && shown.length === rows.length && rows.some((r) => r.change);
  const doing: PartDoing = { onRemove: (row) => open({ is: "remove", row }), onMode: (row) => open({ is: "mode", row }) };
  return (
    <Card>
      <CardContent className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <Tools page={page} rows={rows} look={look} onLook={setLook} open={open} />
        <p role="status" className="text-muted-foreground">{sayParts(page, shown.length)} {toReleases && <Button type="button" variant="link" size="text" onClick={() => go(pageOf(id, "releases"))}>Go to Releases</Button>}</p>
        {shown.length === 0 && <p>No part matches. <Button type="button" variant="link" size="text" onClick={() => setLook({ text: "", kind: "all", changed: false })}>Clear the search and filters</Button></p>}
        {ORDER.map((kind) => {
          const of = shown.filter((r) => r.part.kind === kind);
          return of.length > 0 && <Group key={kind} {...page} kind={kind} rows={of} doing={doing} onInterface={() => open({ is: "interface" })} />;
        })}
      </CardContent>
    </Card>
  );
}

function Nothing({ mayEdit, open }: Pick<AppPage, "mayEdit"> & { open: (next: Open) => void }) {
  return (
    <Say
      icon={Package}
      title="No parts yet"
      actions={mayEdit && <><Button type="button" onClick={() => open({ is: "add" })}>Add parts…</Button><Button type="button" variant="outline" onClick={() => open({ is: "tables" })}>Add database tables…</Button></>}
    >
      {mayEdit ? "Add the automations, webhook sources, sites and database tables of the application. A release then puts them into use together." : "Its owner has not added anything yet."}
    </Say>
  );
}

/** The window that is open over the list. */
function Opened({ opened, onClose, ...page }: AppPage & { opened: Open; onClose: () => void }) {
  switch (opened.is) {
    case "add": return <AddPartsSheet {...page} onClose={onClose} />;
    case "tables": return <AddTablesSheet {...page} onClose={onClose} />;
    case "interface": return <InterfaceSheet {...page} onClose={onClose} />;
    case "remove": return <RemovePart {...page} row={opened.row} onClose={onClose} />;
    default: return <SiteModeSheet {...page} row={opened.row} onClose={onClose} />;
  }
}

/** What the application is made of, as a list (#3373). */
export function PartsTab({ currentPath, ...page }: AppPage & { currentPath: string }) {
  const [opened, open] = useState<Open | null>(null);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5">
      {page.detail.parts.length === 0 ? <Nothing mayEdit={page.mayEdit} open={open} /> : <><PartsView {...page} view="parts" /><List {...page} currentPath={currentPath} open={open} /></>}
      {opened && <Opened {...page} opened={opened} onClose={() => open(null)} />}
    </div>
  );
}
