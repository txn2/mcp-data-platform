import { useState } from "react";
import { Pencil, RefreshCw } from "lucide-react";

import type { OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { useCatalogKnowledge, type CatalogKnowledge } from "@/api/admin/hooks/apiKnowledge";
import { Button, IconButton } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { SideFact } from "@/components/ui/detail-fact";
import { SideCard } from "@/components/ui/detail-parts";
import { Status } from "@/components/ui/status";
import { When } from "@/components/ui/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few } from "@/pages/connections/parts";
import { KnowledgeForm } from "./KnowledgeForm";
import { useKnowledgeLook } from "./useKnowledgeLook";
import { connectionPage, sayEvery, sayNext } from "./words";

/** There is something of the vendor to show. */
export const hasPages = (k: CatalogKnowledge) => k.pages.length > 0 || k.automations.length > 0;
export const isSetUp = (k: CatalogKnowledge) => k.configured || hasPages(k) || k.history.length > 0;

function sayNextLook(k: CatalogKnowledge): string {
  if (k.refresh_interval_seconds === 0) return ", only when you start a check.";
  if (!k.trusted) return ". Next check: when a connection is trusted.";
  return k.next_check_at ? `. Next check: ${sayNext(k.next_check_at)}.` : "";
}

const CAME_OF: Partial<Record<CatalogKnowledge["last_result"], string>> = { failed: ", failed", unchanged: ", no updates" };

const Looks = ({ of: k }: { of: CatalogKnowledge }) => (
  <>
    <SideFact label="Check for updates">{sayEvery(k.refresh_interval_seconds)}{sayNextLook(k)}</SideFact>
    {k.last_checked_at && <SideFact label="Last check"><When at={k.last_checked_at} className={IN_LINE} />{CAME_OF[k.last_result]}</SideFact>}
    <SideFact label="New updates">{k.hold ? "Reviewed before they are applied" : "Applied automatically"}</SideFact>
  </>
);

function LookNow({ catalog, trusted }: { catalog: string; trusted: boolean }) {
  const look = useKnowledgeLook(catalog);
  return <Button type="button" variant="outline" className="justify-self-start" busy={look.looking && "Checking…"} reason={trusted ? undefined : "Trust a connection first."} onClick={look.start}><RefreshCw aria-hidden />Check now</Button>;
}

function From({ catalog, knowledge: k, canChange }: { catalog: OneCatalog; knowledge: CatalogKnowledge; canChange: boolean }) {
  const [editing, setEditing] = useState(false);
  const edit = () => setEditing(true);
  const changes = canChange && k.configured;
  return (
    <SideCard>
      <div className="flex items-center justify-between gap-2">
        <h2 className="font-semibold">Source</h2>
        {changes && <IconButton label="Edit source" size="icon-sm" onClick={edit}><Pencil aria-hidden /></IconButton>}
      </div>
      {k.vendor && <SideFact label="Provider">{k.vendor}</SideFact>}
      <SideFact label="URL">{k.configured ? k.url : "None. Checks for updates are off."}</SideFact>
      {k.configured && <Looks of={k} />}
      {changes && <LookNow catalog={catalog.id} trusted={k.trusted} />}
      {canChange && !k.configured && <Button type="button" variant="outline" className="justify-self-start" onClick={edit}>Add URL</Button>}
      {editing && <KnowledgeForm catalog={catalog} knowledge={k} onClose={() => setEditing(false)} />}
    </SideCard>
  );
}

const FEW = 6;

/** Where the knowledge comes from, and which connections let it in. */
export function KnowledgeFacts({ catalog, canChange, go }: { catalog: OneCatalog; canChange: boolean; go: (path: string) => void }) {
  const { data: k } = useCatalogKnowledge(catalog.id, !catalog.portal);
  if (!k || !isSetUp(k)) return null;
  const kindOf = (name: string) => catalog.connections.find((c) => c.name === name)?.kind ?? "api";
  return (
    <>
      <From catalog={catalog} knowledge={k} canChange={canChange} />
      {k.connections.length > 0 && (
        <SideCard>
          <h2 className="font-semibold">Connections</h2>
          <p className="text-muted-foreground">At least one connection must be trusted.</p>
          <Few items={k.connections} few={FEW} label="Connections" idOf={(c) => c.name}>
            {(c) => (
              <li className="flex items-baseline justify-between gap-2 py-1">
                <InnerLink to={connectionPage({ kind: kindOf(c.name), name: c.name })} go={go}>{c.name}</InnerLink>
                <Status word={c.trusted ? "Trusted" : "Not trusted"} tone={c.trusted ? "ok" : "off"} className="shrink-0" />
              </li>
            )}
          </Few>
        </SideCard>
      )}
    </>
  );
}
