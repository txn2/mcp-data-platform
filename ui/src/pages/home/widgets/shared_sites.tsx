import { useMemo } from "react";
import { ExternalLink, Globe } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { useSharedSites, type SharedSiteEnvironment } from "@/api/portal/hooks/sharedSites";
import { OutsideRow, Rows } from "../Part";
import type { Widget } from "./contract";

const hostOf = (address: string) => address.replace(/^https?:\/\//, "").replace(/\/$/, "");
const isWeb = (address: string) => /^https?:\/\//.test(address);

const OPEN = <span className="inline-flex items-center gap-1 text-link">Open<ExternalLink aria-hidden className="size-3.5 shrink-0" /><span className="sr-only">in a new tab</span></span>;

/** One site: a link while it is online, and otherwise why it does not open. */
function Site({ site: { site, environment, address, online, message }, owner = "" }: { site: SharedSiteEnvironment; owner?: string }) {
  const said = (what: string) => `${environment} · ${what}`;
  if (!online) return <OutsideRow icon={Globe} name={site} line={said(message || `Contact ${owner || "the owner"} for details.`)} end="Offline" />;
  if (!address) return <OutsideRow icon={Globe} name={site} line={said(`${owner || "The owner"} is still setting up this site.`)} />;
  const web = isWeb(address);
  return <OutsideRow href={web ? address : undefined} icon={Globe} name={site} line={said(hostOf(address))} end={web ? OPEN : undefined} />;
}

/** Environments of sites that somebody opened to the reader (#2718, #3662). */
export const sharedSites: Widget<SharedSiteEnvironment[]> = {
  useRead: ({ offline, n }, on) => {
    const { data, isError, refetch } = useSharedSites(on);
    const shown = useMemo(() => data?.filter((s) => offline || s.online).slice(0, Number(n)), [data, offline, n]);
    return { data: shown, isError, refetch } as ReturnType<Widget<SharedSiteEnvironment[]>["useRead"]>;
  },
  count: (sites) => sites.length,
  none: "No site has been shared with you.",
  still: "The sites are still online. Try again in a moment.",
  Show: ({ data }) => {
    const names = useNames(data.map((s) => s.owner_email));
    return (
      <Rows>
        {data.map((s) => <Site key={`${s.site}/${s.environment}`} site={s} owner={names[s.owner_email?.toLowerCase() ?? ""] ?? s.owner_email} />)}
      </Rows>
    );
  },
};
