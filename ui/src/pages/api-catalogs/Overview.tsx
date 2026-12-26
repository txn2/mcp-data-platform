import { useState } from "react";
import { Plus } from "lucide-react";

import type { ApiDescription, CatalogConnection, OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { Person } from "@/components/patterns/Person";
import { SearchInput } from "@/components/patterns/SearchInput";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard } from "@/components/ui/detail-parts";
import { Status } from "@/components/ui/status";
import { CopyId, When } from "@/components/ui/values";
import { plural } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, withCount } from "@/pages/connections/parts";
import { AddDescription } from "./DescriptionForms";
import { connectionId, connectionPage, descriptionPage, FORMATS, pageOf, sayNames, SOURCES, STATES } from "./words";

type Go = (path: string) => void;

function DescriptionLine({ catalog, description: d, go }: { catalog: OneCatalog; description: ApiDescription; go: Go }) {
  const { word, tone } = STATES[d.state];
  const to = catalog.descriptions === 1 ? pageOf(catalog.id, "descriptions") : descriptionPage(catalog.id, d.name);
  return (
    <li className="flex items-start justify-between gap-3 border-b py-1.5 last:border-b-0 max-md:flex-col max-md:gap-0.5">
      <span className="min-w-0">
        <InnerLink to={to} go={go} className="font-medium">{d.title}</InnerLink>
        <span className="block text-muted-foreground">{plural(d.operations, "operation")}, {FORMATS[d.format]}, {SOURCES[d.source].toLowerCase()}</span>
      </span>
      <Status word={word} tone={tone} className="shrink-0" />
    </li>
  );
}

const FEW_DESCRIPTIONS = 5;
const FEW_CONNECTIONS = 8;

function Connections({ connections, go }: { connections: CatalogConnection[]; go: Go }) {
  const [text, setText] = useState("");
  const found = connections.filter((c) => c.name.toLowerCase().includes(text.trim().toLowerCase()));
  return (
    <div className="grid gap-2">
      {connections.length > FEW_CONNECTIONS && <SearchInput value={text} onChange={(e) => setText(e.target.value)} placeholder="Search connections" aria-label="Search connections" />}
      {found.length === 0 && <p>Nothing matches.</p>}
      <Few items={found} few={FEW_CONNECTIONS} label="Connections" idOf={connectionId}>
        {(c) => (
          <li className="border-b py-1.5 last:border-b-0">
            <InnerLink to={connectionPage(c)} go={go} className="font-medium">{c.name}</InnerLink>
            {c.file && <span className="block text-muted-foreground">Set in the configuration file of the server</span>}
          </li>
        )}
      </Few>
    </div>
  );
}

/** What the catalog holds, and which connections use it. */
export function Overview({ catalog: c, canChange, go, onMove }: { catalog: OneCatalog; canChange: boolean; go: Go; onMove: () => void }) {
  const [adding, setAdding] = useState(false);
  const users = c.connections;
  const offers = users.length > 0 && ` ${sayNames(users.map((u) => u.name))} ${users.length === 1 ? "offers" : "offer"} no operations.`;
  return (
    <div className="grid gap-3.5">
      <SectionCard title="API descriptions" action={canChange && <Button type="button" variant="outline" onClick={() => setAdding(true)}><Plus aria-hidden />Add an API description</Button>}>
        {c.descriptions === 0 && <p>There is no API description yet.{offers}</p>}
        <Few items={c.api_descriptions} few={FEW_DESCRIPTIONS} label="API descriptions" idOf={(d) => d.name}>{(d) => <DescriptionLine catalog={c} description={d} go={go} />}</Few>
      </SectionCard>
      <SectionCard title={withCount("Connections that use it", users.length)} action={canChange && users.length > 0 && c.versions.length > 0 && <Button type="button" variant="outline" onClick={onMove}>Move to another version…</Button>}>
        {users.length > 0
          ? <Connections connections={users} go={go} />
          : <p>No connection uses this catalog. Choose it in an API or GraphQL connection, then people and assistants can use its operations.</p>}
      </SectionCard>
      {adding && <AddDescription catalog={c} onClose={() => setAdding(false)} onAdded={() => { setAdding(false); go(pageOf(c.id, "descriptions")); }} />}
    </div>
  );
}

const LONG = 400;

function LongText({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  const cut = text.length > LONG + 100;
  return (
    <div>
      <p className="whitespace-pre-line wrap-anywhere">{cut && !all ? `${text.slice(0, LONG)}…` : text}</p>
      {cut && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show all"}</Button>}
    </div>
  );
}

const FEW_VERSIONS = 5;

/** What it is for, and the other versions of the same API. */
export function AboutCatalog({ catalog: c, go }: { catalog: OneCatalog; go: Go }) {
  return (
    <>
      <SideCard>
        <h2 className="font-semibold">About</h2>
        {c.description ? <LongText text={c.description} /> : <p className="text-muted-foreground">No description.</p>}
        <SideFact label="ID"><CopyId id={c.id} what="the ID" whole /></SideFact>
        <SideFact label="Operations">{plural(c.operations, "operation")}</SideFact>
        <SideFact label="Added"><When at={c.added_at} /></SideFact>
        <SideFact label="Added by">{c.portal ? "The portal" : <Person email={c.added_by} />}</SideFact>
        {c.changed_by && c.changed_at && <SideFact label="Changed"><When at={c.changed_at} className={IN_LINE} /> by <Person email={c.changed_by} /></SideFact>}
      </SideCard>
      {c.versions.length > 0 && (
        <SideCard>
          <h2 className="font-semibold">Other versions</h2>
          <Few items={c.versions} few={FEW_VERSIONS} label="Other versions" idOf={(v) => v.id}>
            {(v) => (
              <li className="py-1">
                <InnerLink to={pageOf(v.id)} go={go}>{v.version ? `Version ${v.version}` : "Without a version"}</InnerLink>
                <span className="block text-xs text-muted-foreground">{v.connections ? `Used by ${plural(v.connections, "connection")}` : "Not used"}</span>
              </li>
            )}
          </Few>
        </SideCard>
      )}
    </>
  );
}
