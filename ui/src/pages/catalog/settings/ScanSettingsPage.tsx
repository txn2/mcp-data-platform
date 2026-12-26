import { useState } from "react";
import { Pencil } from "lucide-react";

import { useSaveScanSettings, useScanSettings, type ConnectionName, type Exclusion, type ScanSettings } from "@/api/admin/hooks/catalogScans";
import { Person } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { CatalogTabs, type CatalogPartProps } from "../CatalogTabs";
import { quoted, readInterval, sayEvery, sayNext } from "../words";
import { withEntries } from "./entries";
import { HowOftenForm } from "./HowOftenForm";
import { LeaveOutForm, saySaveError } from "./LeaveOutForm";
import { LeftOutCard } from "./LeftOutCard";

const OFTEN = 30 * 60;

const DOES = [
  "It reads the names of tables, columns and operations. It does not read rows.",
  "New tables get into the catalog, so that people and assistants can find them.",
  "Tables that are gone are marked. What people wrote about them is kept.",
  "Only connections to Trino, to APIs and to GraphQL services are scanned.",
];

function HowOften({ settings, onChange }: { settings: ScanSettings; onChange: () => void }) {
  const every = readInterval(settings.scan_interval);
  return (
    <DocumentCard title="How often">
      <p>All connections are scanned <b>{sayEvery(every)}</b>. {sayNext(settings.next_at)}</p>
      {every < OFTEN && <Note tone="warn">Every scan asks each connection for all its tables. Many scans in a short time can slow a database down.</Note>}
      <div><Button type="button" variant="outline" aria-label="Change how often scans run" onClick={onChange}><Pencil aria-hidden />Change…</Button></div>
    </DocumentCard>
  );
}

function LastSaved({ by, at }: { by?: string; at?: string }) {
  if (!by || !at) return null;
  return <p className="flex flex-wrap items-center gap-x-1.5 text-muted-foreground">Last changed <When at={at} /> by <Person email={by} /></p>;
}

type Asked = { what: "often" } | { what: "out"; of?: ConnectionName } | null;

function Settings({ settings }: { settings: ScanSettings }) {
  const [asked, setAsked] = useState<Asked>(null);
  const save = useSaveScanSettings();
  const close = () => setAsked(null);

  /** One press, saved at once. A refusal leaves the list as it was, and says so. */
  const setEntries = (of: Exclusion, entries: string[], said: string) =>
    save.mutate({ was: settings, change: { exclusions: withEntries(settings.exclusions, of, entries) }, said: () => said }, { onError: (error) => toast({ text: `It was not changed. ${saySaveError(error)}` }) });

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
      <LeftOutCard
        settings={settings}
        onAdd={(of) => setAsked({ what: "out", of })}
        onScanAgain={(of, entry) => setEntries(of, of.entries.filter((e) => e !== entry), `${quoted(entry)} is in the catalog again after the next scan`)}
        onRemoveAll={(of) => setEntries(of, [], `The entries of ${quoted(of.connection)} are removed`)}
      />
      <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
        <HowOften settings={settings} onChange={() => setAsked({ what: "often" })} />
        <DocumentCard title="What a scan does"><ul className="grid list-disc gap-1 pl-5">{DOES.map((line) => <li key={line}>{line}</li>)}</ul></DocumentCard>
        <LastSaved by={settings.updated_by} at={settings.updated_at} />
      </div>
      {asked?.what === "out" && <LeaveOutForm of={asked.of} onClose={close} />}
      {asked?.what === "often" && <HowOftenForm settings={settings} onClose={close} />}
    </div>
  );
}

/** How often the connections are scanned, and what the scans leave out (#3454). */
export function ScanSettingsPage({ onNavigate }: CatalogPartProps) {
  const { data, isError, refetch } = useScanSettings();
  return (
    <CatalogTabs tab="settings" onNavigate={onNavigate}>
      {data && <Settings settings={data} />}
      {!data && !isError && <Loading label="Loading the settings" />}
      {!data && isError && <NotLoaded what="The settings" still="Scans still run as they are set." onRetry={() => void refetch()} />}
    </CatalogTabs>
  );
}
