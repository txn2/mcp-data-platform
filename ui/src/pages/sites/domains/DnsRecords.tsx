import { Mail } from "lucide-react";

import { useOwnInstructions, type DnsRecord, type Domain } from "@/api/sites/domains";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import { CopyButton, PageLink, Quiet } from "../parts";
import type { Navigate } from "../words";
import { fullName, messageFor } from "./domainWords";

function Line({ label, also, value, copy, help }: { label: string; also?: string; value: string; copy?: string; help?: string }) {
  return (
    <div className="grid gap-x-2 border-b px-3 py-2 last:border-b-0 md:grid-cols-[11rem_minmax(0,1fr)]">
      <dt className="grid content-start"><span className="font-semibold">{label}</span>{also && <Quiet className="text-xs">{also}</Quiet>}</dt>
      <dd className="flex items-start justify-between gap-2">
        <span className="grid min-w-0 gap-0.5"><span className="text-code wrap-anywhere">{value}</span>{help && <Quiet>{help}</Quiet>}</span>
        {copy && <CopyButton text={value} what={`The ${copy}`} label={`Copy the ${copy}`} />}
      </dd>
    </div>
  );
}

const nameHelp = (r: DnsRecord) =>
  r.name === "@" ? `“@” stands for ${r.zone} itself. If your provider refuses it, leave this field empty.` : `In the domain ${r.zone}. If your provider wants the full name: ${fullName(r)}`;

function OneRecord({ record: r, nth }: { record: DnsRecord; nth?: string }) {
  const which = nth ? ` of record ${nth}` : "";
  return (
    <dl aria-label={nth ? `Record ${nth}` : "The DNS record"} className="rounded-md border bg-card">
      <Line label="Type" value={r.type} />
      <Line label="Name" also="Also called Host" value={r.name} copy={`name${which}`} help={nameHelp(r)} />
      <Line label="Value" also="Also called Target, Points to or Address" value={r.value} copy={`value${which}`} />
    </dl>
  );
}

/** The records to create at the provider, each value with a way to copy it. */
export function DnsRecords({ domain: d, admin, onNavigate }: { domain: Domain; admin: boolean; onNavigate: Navigate }) {
  const records = d.records ?? [];
  if (records.length === 0) {
    return (
      <Note tone="warn" title="The portal does not know which DNS record is needed.">
        {admin ? <>Enter the name and the addresses that domains point to in the settings for sites. People who add a domain then see the record here. <PageLink to="/admin/settings/sites" onNavigate={onNavigate} className="inline underline underline-offset-2 max-md:min-h-0">Open the settings for sites</PageLink></> : "Ask an administrator of this portal for it."}
      </Note>
    );
  }
  return (
    <div className="grid max-w-160 gap-2">
      {records.map((r, i) => <OneRecord key={`${r.type} ${r.value}`} record={r} nth={records.length > 1 ? String(i + 1) : undefined} />)}
      <div><Button type="button" variant="outline" wrap onClick={() => copyText(messageFor(d), "The message", "The message is copied. It says which record to create.")}><Mail aria-hidden />Copy a message for the person who manages your domains</Button></div>
    </div>
  );
}

/** What an administrator wrote for everybody who adds a domain. */
export function OwnInstructions({ site, host }: { site: string; host: string }) {
  const { data } = useOwnInstructions(site, host, true);
  if (!data?.dns_instructions) return null;
  return (
    <details className="max-w-160">
      <summary className="cursor-pointer text-link max-md:flex max-md:min-h-11 max-md:items-center">Instructions of your organization</summary>
      <div className="pt-1.5 wrap-anywhere"><MarkdownRenderer content={data.dns_instructions} bare /></div>
    </details>
  );
}
