import { useState } from "react";

import type { ApiDescription, OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { useDecideVendorChange, useVendorChanges, type APIChange } from "@/api/admin/hooks/apiChanges";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { plural, sayWhen } from "@/lib/values";
import { Loaded } from "@/pages/connections/parts";
import { callersOf, ChangeReport, sayCounts, sayVersions, usedOf } from "./ChangeReport";
import { decided } from "./decided";
import { sayUsers } from "./users";
import { sayNames, uses } from "./words";

interface Props {
  catalog: OneCatalog;
  description: ApiDescription;
  canChange: boolean;
  go: (path: string) => void;
}

const isAre = (n: number) => (n === 1 ? "is" : "are");

/** What of the change touches something in this portal. */
function WhatIsUsed({ change: { report } }: { change: APIChange }) {
  const used = usedOf(report);
  const later = report.deprecated.filter((o) => o.used_by?.length);
  return (
    <>
      {used.length > 0
        ? <Note tone="warn" title={`${plural(used.length, "operation")} that ${isAre(used.length)} removed or changed ${isAre(used.length)} used here.`}>By {sayUsers(callersOf(used))}.</Note>
        : <p className="text-muted-foreground">Nothing in this portal uses the operations that are removed or changed.</p>}
      {later.length > 0 && <Note tone="warn" title={`${plural(later.length, "operation")} that will be removed ${isAre(later.length)} used here.`}>By {sayUsers(callersOf(later))}.</Note>}
    </>
  );
}

function WhatChanged({ waiting: w, change }: { waiting: NonNullable<ApiDescription["waiting"]>; change?: APIChange }) {
  const versions = sayVersions(w);
  const counts = change && sayCounts(change.report);
  if (counts === "") return <>Only the version number changed <When at={w.at} className={IN_LINE} />{versions && `, from ${w.from_version} to ${w.to_version}`}. The operations are the same.</>;
  const said = [versions, counts].filter(Boolean).join(": ");
  return <>The vendor changed this description <When at={w.at} className={IN_LINE} />.{said && ` ${said}.`}</>;
}

/** A new description of the vendor that nobody has decided about: what is different, and the two answers. */
export function WaitingChange({ catalog, description: d, canChange, go }: Props) {
  const changes = useVendorChanges(catalog.id, d.name, Boolean(d.waiting));
  const [asking, setAsking] = useState<{ use: boolean; change: APIChange } | null>(null);
  const w = d.waiting;
  if (!w) return null;
  const change = changes.data?.changes.find((c) => c.id === w.id);
  return (
    <SectionCard title="A change waits">
      <div className="grid gap-3">
        <p className="wrap-anywhere">
          <WhatChanged waiting={w} change={change} />
          {" "}Connections use the old one until you decide.{w.in_place_of && ` It takes the place of the change from ${sayWhen(new Date(w.in_place_of))}.`}
        </p>
        <Loaded from={{ ...changes, data: change ?? (changes.data && null) }} what="What changed">
          {(c) => (c && sayCounts(c.report) ? <><WhatIsUsed change={c} /><ChangeReport report={c.report} go={go} /></> : null)}
        </Loaded>
        {canChange && (
          <div className="flex flex-wrap gap-2">
            <Button type="button" disabled={!change} onClick={() => setAsking({ use: true, change: change! })}>Use the new one…</Button>
            <Button type="button" variant="outline" disabled={!change} onClick={() => setAsking({ use: false, change: change! })}>Keep the old one…</Button>
          </div>
        )}
      </div>
      {/* The question stays about the change that was read, also when the vendor sends another one meanwhile. */}
      {asking && <Decide catalog={catalog} description={d} {...asking} onClose={() => setAsking(null)} />}
    </SectionCard>
  );
}

function whatUsingDoes({ connections }: OneCatalog, { report }: APIChange) {
  const removed = report.removed.filter((o) => o.used_by?.length);
  return (
    <>
      <p>{connections.length ? `${sayNames(connections.map((c) => c.name))} ${uses(connections.length)} it at once.` : "No connection uses this catalog yet."} The old description is not kept.</p>
      {removed.length > 0 && <p className="mt-2">{plural(removed.length, "removed operation")} {isAre(removed.length)} still used by {sayUsers(callersOf(removed))}, and will fail there.</p>}
    </>
  );
}

const whatKeepingDoes = ({ report }: APIChange) => (
  <>
    <p>The new one is thrown away. The portal asks again when the vendor changes the description another time.{report.removed.length > 0 && " An operation that the vendor has already removed fails in any case."}</p>
    <p className="mt-2">To use the new one later, choose “Replace it” and type the same address.</p>
  </>
);

/** Neither answer can be taken back, so each is asked about. */
function Decide({ catalog, description, change, use, onClose }: { catalog: OneCatalog; description: ApiDescription; change: APIChange; use: boolean; onClose: () => void }) {
  const decide = useDecideVendorChange(catalog.id);
  const run = () => decided(decide.mutateAsync({ specName: description.name, change: change.id, use }), use ? "The new description is in use" : "The old description stays in use").then(onClose);
  return (
    <ConfirmDialog
      open
      onOpenChange={onClose}
      title={use ? "Use the new description?" : "Keep the old description?"}
      description={use ? whatUsingDoes(catalog, change) : whatKeepingDoes(change)}
      confirmLabel={use ? "Use the new one" : "Keep the old one"}
      cancelLabel="Not now"
      onConfirm={run}
    />
  );
}
