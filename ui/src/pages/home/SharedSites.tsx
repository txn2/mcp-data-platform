import { ExternalLink, Globe } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import type { SharedSiteEnvironment, useSharedSites } from "@/api/portal/hooks/sharedSites";
import { Status } from "@/components/ui/status";
import { Folded, OutsideRow, Part } from "./Part";

const SHOWN = 5;
const ENVIRONMENTS: Record<string, string> = { prod: "Production", staging: "Staging", dev: "Development" };
const hostOf = (address: string) => address.replace(/^https?:\/\//, "").replace(/\/$/, "");
const isWeb = (address: string) => /^https?:\/\//.test(address);

/** Addresses of sites that somebody opened to the reader. Someone who has none sees no empty box. */
export function SharedSites({ query }: { query: ReturnType<typeof useSharedSites> }) {
  const names = useNames((query.data ?? []).map((s) => s.owner_email));
  if (query.data?.length === 0 || (!query.data && !query.isError)) return null;
  const row = (site: SharedSiteEnvironment) => <Site key={`${site.site}/${site.environment}`} site={site} owner={names[site.owner_email?.toLowerCase() ?? ""] ?? site.owner_email} />;
  return (
    <Part title="Sites shared with you" query={query} still="The sites are still online. Try again in a moment.">
      {(sites) => <Folded items={sites} first={SHOWN} show={row} />}
    </Part>
  );
}

function Site({ site: { site, environment, address, online, message }, owner = "" }: { site: SharedSiteEnvironment; owner?: string }) {
  const where = ENVIRONMENTS[environment] ?? environment;
  const ask = owner || "the owner";
  if (!address) {
    return <OutsideRow icon={Globe} name={site} line={where} note={<span className="text-sm"><Status word="Waiting" /> {owner || "The owner"} is still setting up this site.</span>} />;
  }
  if (!online) {
    return <OutsideRow icon={Globe} name={site} line={`${where} · ${hostOf(address)}`} note={<span className="text-sm wrap-anywhere"><Status word="Offline" /> {message ? <>“{message}”</> : `Contact ${ask} for details.`}</span>} />;
  }
  return (
    <OutsideRow
      href={isWeb(address) ? address : undefined}
      icon={Globe}
      name={site}
      line={`${where} · ${hostOf(address)}`}
      end={<><ExternalLink aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" /><span className="sr-only">Opens in a new tab</span></>}
    />
  );
}
