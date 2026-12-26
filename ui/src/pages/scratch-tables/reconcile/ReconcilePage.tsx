import { useState, type ReactNode } from "react";
import { CircleCheck, Lock, PlugZap, RefreshCw } from "lucide-react";

import { useCompared, useTablePlacesFound, type Compared, type PlaceFindings } from "@/api/tables/reconcile";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { Parts } from "../Parts";
import { LIST, RECONCILE, type Navigate } from "../words";
import { Found } from "./Found";
import { useRemoving } from "./useRemoving";

interface Props {
  currentPath: string;
  onNavigate: Navigate;
}

/** Compares the list of tables with the tables that exist, for administrators (#3431). */
export function ReconcilePage(props: Props) {
  const admin = useAuthStore((s) => s.isAdmin());
  const { onNavigate } = props;
  if (!admin) {
    return (
      <div className="grid gap-3">
        <PageHeader title="Scratch tables" />
        <Say icon={Lock} title="This page is for administrators" actions={<Button type="button" onClick={() => onNavigate(LIST)}>Go to Scratch tables</Button>}>The tables you can use are listed under Scratch tables.</Say>
      </div>
    );
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader title="Scratch tables" subtitle="Compare the list with the tables in the database, and remove leftovers." />
      <Parts at={RECONCILE} onNavigate={onNavigate} />
      <Places {...props} />
    </div>
  );
}

const connectionIn = (path: string) => new URLSearchParams(path.split("?")[1] ?? "").get("connection") ?? "";

function sayFindings({ findings, failed }: PlaceFindings): string {
  if (failed) return "Check failed";
  return findings > 0 ? plural(findings, "finding") : "OK";
}

function Places({ currentPath, onNavigate }: Props) {
  const places = useTablePlacesFound();
  if (places.isError) return <NotLoaded what="The connections" onRetry={() => void places.refetch()} />;
  if (!places.data) return <LoadingRows rows={6} />;
  const [first] = places.data;
  if (!first) {
    return (
      <Say icon={PlugZap} title="No connection is set up for scratch tables" actions={<Button type="button" onClick={() => onNavigate("/admin/connections")}>Open Connections</Button>}>
        Choose a catalog and schema for scratch tables in the settings of a connection.
      </Say>
    );
  }
  const asked = connectionIn(currentPath);
  // The one with the most to do is the one to start with.
  const most = places.data.reduce((a, b) => (b.findings > a.findings ? b : a), first);
  const connection = places.data.find((p) => p.name === asked)?.name ?? most.name;
  const choose = (name: string) => onNavigate(`${RECONCILE}?${new URLSearchParams({ connection: name })}`, { replace: true });
  return <One key={connection} connection={connection} places={places.data} onChoose={choose} onAgain={() => void places.refetch()} onNavigate={onNavigate} />;
}

interface OneProps {
  connection: string;
  places: PlaceFindings[];
  onChoose: (name: string) => void;
  onAgain: () => void;
  onNavigate: Navigate;
}

function One({ onAgain, onNavigate, ...at }: OneProps) {
  const compared = useCompared(at.connection);
  const removing = useRemoving(at.connection);
  const [addresses, setAddresses] = useState(false);
  const { data, isError } = compared;
  const again = () => {
    removing.forget();
    onAgain();
    void compared.refetch();
  };
  return (
    <>
      <div className="flex flex-wrap items-end gap-2">
        <Which {...at} />
        <Button type="button" variant="outline" busy={compared.isRefetching && "Checking…"} onClick={again}><RefreshCw aria-hidden />Check again</Button>
        {data && sizeOf(data) > 0 && <Button type="button" variant="link" aria-pressed={addresses} onClick={() => setAddresses(!addresses)}>{addresses ? "Hide storage paths" : "Show storage paths"}</Button>}
      </div>
      {removing.result}
      {!data && (isError ? <NotLoaded what="The results" onRetry={again} /> : <LoadingRows rows={6} />)}
      {data && <What compared={data}><Found compared={data} removing={removing} addresses={addresses} onNavigate={onNavigate} /></What>}
      {removing.question}
    </>
  );
}

const Which = ({ connection, places, onChoose }: Pick<OneProps, "connection" | "places" | "onChoose">) =>
  places.length > 1
    ? <ListField required className="w-72 max-md:w-full" label="Connection" value={connection} onChange={onChoose} options={places.map((p) => ({ value: p.name, label: p.name, help: sayFindings(p) }))} />
    : <span className="self-center">Connection: <b>{connection}</b></span>;

/** What was found, or that there is nothing to do. */
const What = ({ compared, children }: { compared: Compared; children: ReactNode }) => (
  <>
    {compared.truncated && <Note tone="warn" title="Too many tables to check at once">Only the first tables were checked. Missing tables cannot be detected.</Note>}
    {sizeOf(compared) > 0 ? children : <InOrder compared={compared} />}
  </>
);

const sizeOf = ({ orphans, missing, drifted }: Compared) => orphans.length + missing.length + drifted.length;

const InOrder = ({ compared: { truncated, connection } }: { compared: Compared }) =>
  truncated
    ? <Say icon={CircleCheck} title="No problems found so far">The remaining tables were not checked.</Say>
    : <Say icon={CircleCheck} title="No problems found">All tables in “{connection}” match the list.</Say>;
