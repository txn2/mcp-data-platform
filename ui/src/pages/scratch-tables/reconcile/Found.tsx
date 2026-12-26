import type { ReactNode } from "react";
import { Lock } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import type { Compared, Elsewhere, Leftover, MissingTable } from "@/api/tables/reconcile";
import { againTables, updateTable, useOnTable } from "@/api/tables/scratch";
import { PersonName } from "@/components/patterns/Person";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { toast } from "@/lib/toast";
import { sayCount } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Few, withCount } from "@/pages/connections/parts";
import { pageOf, type Navigate } from "../words";
import { itemsOf, leftoverId, missingId } from "./items";
import type { Removing } from "./useRemoving";

const FEW = 10;

interface Props {
  compared: Compared;
  removing: Removing;
  /** Where the tables read is shown too. */
  addresses: boolean;
  onNavigate: Navigate;
}

/** What does not match, in three groups, each with what can be done about it. */
export function Found(props: Props) {
  const { compared: { orphans, missing, drifted }, removing, addresses, onNavigate } = props;
  return (
    <>
      <Group title="Leftover tables" says="These tables exist in the database but not in the list. Removing one deletes the table. Files are not changed." ids={itemsOf({ orphans, missing: [] }).map((i) => i.id)} count={orphans.length} removing={removing}>
        <Few items={orphans} few={FEW} label="Leftover tables" idOf={leftoverId}>
          {(o) => <Row id={leftoverId(o)} name={o.table} removing={removing} locked={!o.provable}><LeftoverFacts o={o} addresses={addresses} /></Row>}
        </Few>
      </Group>
      <Group title="Missing tables" says="These tables are in the list but no longer exist in the database. Removing an entry only updates the list." ids={itemsOf({ orphans: [], missing }).map((i) => i.id)} count={missing.length} removing={removing}>
        <Few items={missing} few={FEW} label="Missing tables" idOf={missingId}>
          {(m) => <Row id={missingId(m)} name={m.registration.table} removing={removing} locked={!m.provable}><MissingFacts m={m} /></Row>}
        </Few>
      </Group>
      <Group title="Tables with a wrong source" says="These tables read from a different file than they were created for, so their data may be wrong. Recreate them to correct this." ids={[]} count={drifted.length} removing={removing}>
        <Few items={drifted} few={FEW} label="Tables with a wrong source" idOf={(d) => d.registration.id}>
          {(d) => <Moved d={d} addresses={addresses} onNavigate={onNavigate} />}
        </Few>
      </Group>
      {removing.bar}
    </>
  );
}

function Group({ title, says, ids, count, removing: { chosen, choose }, children }: { title: string; says: string; ids: string[]; count: number; removing: Removing; children: ReactNode }) {
  if (count === 0) return null;
  const all = ids.every((id) => chosen.has(id));
  return (
    <SectionCard title={withCount(title, count)}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
        <p className="text-muted-foreground">{says}</p>
        {ids.length > 1 && <CheckField label={`Select all ${sayCount(ids.length)}${ids.length < count ? " that can be removed" : ""}`} value={all} onChange={(on) => choose(ids, on)} />}
        {children}
      </div>
    </SectionCard>
  );
}

/** A table by its name. One that cannot be removed has a lock in place of the tick, and says why. */
function Row({ id, name, locked, removing: { chosen, choose }, children }: { id: string; name: string; locked: boolean; removing: Removing; children: ReactNode }) {
  return (
    <li className="border-b py-1 last:border-b-0">
      {locked
        ? <div className="flex items-start gap-2 py-1"><Lock aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" /><div className="min-w-0 wrap-anywhere"><div className="font-semibold">{name}</div><div className="text-xs text-muted-foreground">{children}</div></div></div>
        : <CheckField label={name} help={children} value={chosen.has(id)} onChange={(on) => choose([id], on)} />}
    </li>
  );
}

const Address = ({ says, children }: { says: string; children: string }) => <span className="block">{says} <span className="font-mono text-code wrap-anywhere">{children}</span></span>;

const LeftoverFacts = ({ o, addresses }: { o: Leftover; addresses: boolean }) => (
  <>
    {o.source ? <>File: {o.source.name || "Unknown"}{!o.source.exists && ", deleted"}</> : "Created outside this portal. It cannot be removed here."}
    {addresses && <Address says="Reads">{o.location}</Address>}
  </>
);

const MissingFacts = ({ m: { registration, table, provable } }: { m: MissingTable }) =>
  registration.source_kind === "webhook" && !provable
    ? <>Managed by {table ? <>the webhook “{table.source.name}”</> : "a webhook"}.</>
    : <>File: {table?.source.name || "Unknown"}. Created by <PersonName email={table?.made_by || registration.registered_by} you="you" /></>;

function Moved({ d: { table, registration, location }, addresses, onNavigate }: { d: Elsewhere; addresses: boolean; onNavigate: Navigate }) {
  const qc = useQueryClient();
  const { id, table: called } = registration;
  const name = table?.name ?? called;
  const version = table?.version ?? 0;
  const again = useOnTable(table, () => updateTable(id));
  const run = () => again.mutate(undefined, {
    onSuccess: ({ state }) => {
      toast({ text: state === "updating" ? `“${name}” is being recreated` : `“${name}” now reads its own file` });
      againTables(qc);
    },
    onError: (e) => toast({ text: `The table could not be recreated. ${e.message}` }),
  });
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b py-2 last:border-b-0">
      <div className="min-w-0 flex-1 basis-64 wrap-anywhere">
        <div className="font-semibold">{name}</div>
        <div className="text-xs text-muted-foreground">
          {addresses ? <><Address says="Created for">{registration.location}</Address><Address says="Reads">{location}</Address></> : <>{version > 0 ? `Created for version ${sayCount(version)}, reads` : "It reads"} another file</>}
        </div>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" variant="outline" busy={again.isPending && "Recreating…"} onClick={run}>Recreate table</Button>
        <InnerLink to={pageOf(id)} go={onNavigate}>Open table</InnerLink>
      </div>
    </li>
  );
}
