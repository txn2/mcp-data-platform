import { FileText, FolderOutput, TriangleAlert } from "lucide-react";

import type { Output } from "@/api/automations/run";
import { DocumentCard } from "@/components/ui/document-parts";
import { ItemLink } from "@/components/ui/values";
import { formatBytes } from "@/lib/format";
import { plural, sayCount } from "@/lib/values";
import { Few } from "../parts/Few";
import { linkTo } from "../routes";
import { fileAddress, quoted, type Navigate } from "../words";

const idOf = (o: Output) => o.asset_id ?? o.resource_id;
const addressOf = (o: Output) => (o.asset_id ? fileAddress({ kind: "asset", id: o.asset_id }) : o.resource_id ? fileAddress({ kind: "resource", id: o.resource_id }) : undefined);

function where(o: Output): string {
  if (o.asset_id) return `${o.refresh ? "New data in version" : "Version"} ${sayCount(o.asset_version ?? 1)} of the asset`;
  if (o.resource_id) return `Version ${sayCount(o.resource_version ?? 1)} of the file in Resources`;
  if (o.bucket) return `Sent to the bucket ${quoted(o.bucket)}${o.key ? ` as ${quoted(o.key)}` : ""}`;
  return o.destination ? `Sent to ${quoted(o.destination)}` : "";
}

const limit = ({ limit_applied: n, limit_unit: unit = "rows" }: Output) =>
  n ? `Not complete: it stops after ${plural(n, unit.replace(/s$/, ""))}, the most that one file may have.` : "Not complete: it has only the first part of the data.";

const factsOf = (o: Output) => [o.bytes && formatBytes(o.bytes), o.row_count && plural(o.row_count, "row"), where(o), o.tool && "Written by an export, a new file each time"].filter(Boolean).join(". ");

function Name({ output: o, to, go }: { output: Output; to?: string; go: Navigate }) {
  const Icon = o.bucket ? FolderOutput : FileText;
  if (to) return <ItemLink icon={Icon} name={o.name} href={linkTo(to)} onOpen={() => go(to)} />;
  return <span className="flex min-w-0 items-center gap-2"><Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" /><b className="min-w-0 font-medium wrap-anywhere">{o.name}</b></span>;
}

function Row({ output: o, gone, go }: { output: Output; gone: boolean; go: Navigate }) {
  return (
    <li className="grid gap-0.5 border-t py-2 first:border-t-0">
      <Name output={o} to={gone ? undefined : addressOf(o)} go={go} />
      <span className="pl-6 text-xs text-muted-foreground wrap-anywhere">{gone ? "This file was deleted later." : factsOf(o)}</span>
      {o.truncated && <span className="flex items-start gap-1.5 pl-6 text-xs text-warn"><TriangleAlert aria-hidden className="mt-px size-3.5 shrink-0" />{limit(o)}</span>}
      {o.table_changes?.map((t) => <span key={t} className="pl-6 text-xs text-muted-foreground wrap-anywhere">{t}</span>)}
    </li>
  );
}

/** What the run wrote, each with the way to it. */
export function Files({ outputs, gone, status, go }: { outputs: Output[]; gone: string[]; status: string; go: Navigate }) {
  if (outputs.length === 0) return status !== "succeeded" ? null : <DocumentCard title="Files"><p className="text-muted-foreground">It wrote no files.</p></DocumentCard>;
  return (
    <DocumentCard title={status === "running" ? "Files written so far" : "Files"}>
      <Few items={outputs}>{(shown) => <ul>{shown.map((o, i) => <Row key={`${o.name}-${i}`} output={o} gone={gone.includes(idOf(o) ?? "")} go={go} />)}</ul>}</Few>
    </DocumentCard>
  );
}
