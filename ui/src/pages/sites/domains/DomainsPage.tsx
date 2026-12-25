import { useState } from "react";
import { Link2, Plus } from "lucide-react";

import { useOwnDomains, type OwnDomain, type OwnDomains } from "@/api/sites/domains";
import type { Site } from "@/api/sites/site";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { compareNames } from "@/lib/sortByName";
import { plural } from "@/lib/values";
import { mainAddress } from "../environments/names";
import type { SitePageProps } from "../frame/dialogs";
import { PersonName } from "../frame/SiteHead";
import { CopyButton, Quiet, WebLink } from "../parts";
import { bareAddress, type Navigate } from "../words";
import { AddDomainSheet } from "./AddDomainSheet";
import { ChangeDomain, type DomainAsk } from "./ChangeDomain";
import { DomainRow } from "./DomainRow";

const WHY = "With a domain such as stores.example.com, people can open the website at an address of your organization. A domain is also needed to open the website to everyone, without signing in.";

/** Those that need something first, then by environment, its main domain first. */
function inOrder(list: OwnDomain[], site: Site): OwnDomain[] {
  const at = (d: OwnDomain) => site.environments.findIndex((e) => e.name === d.environment);
  return [...list].sort((a, b) => Number(a.state.works) - Number(b.state.works) || at(b) - at(a) || Number(b.primary ?? false) - Number(a.primary ?? false) || compareNames(a.hostname, b.hostname));
}

/** The addresses of the organization that open this site (#3397). */
export function DomainsPage({ site, onNavigate }: SitePageProps) {
  const read = useOwnDomains(site.name);
  const [adding, setAdding] = useState(false);
  const [ask, setAsk] = useState<{ what: DomainAsk; domain: OwnDomain } | null>(null);
  if (!read.data) return <Unread failed={read.isError} onRetry={() => void read.refetch()} />;
  const { data } = read;
  const { items, max } = data;
  const { manage } = site.permissions;
  const add = manage && <Add full={items.length >= max ? max : 0} onAdd={() => setAdding(true)} />;
  const some = items.length > 0;
  return (
    <>
      <section className="grid grid-cols-[minmax(0,1fr)] gap-3" aria-labelledby="site-domains">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 id="site-domains" className="text-base font-semibold">Domains {some && <Quiet className="font-normal">{items.length}</Quiet>}</h2>
          {some && add}
        </div>
        {some
          ? <Listed site={site} data={data} onAsk={setAsk} onNavigate={onNavigate} />
          : <Say icon={Link2} title="This site has no domain yet" actions={add}>{WHY}</Say>}
        {!manage && <AskOwner owner={site.owner_email} />}
      </section>
      <OwnAddresses site={site} />
      {adding && <AddDomainSheet site={site} domains={items} onClose={() => setAdding(false)} />}
      {ask && <ChangeDomain {...ask} site={site} all={items} onClose={() => setAsk(null)} />}
    </>
  );
}

function Unread({ failed, onRetry }: { failed: boolean; onRetry: () => void }) {
  return failed ? <NotLoaded what="The domains" still="The website itself still works." onRetry={onRetry} /> : <Loading label="Loading the domains"><LoadingRows rows={6} /></Loading>;
}

const AskOwner = ({ owner }: { owner: string }) => <p className="text-muted-foreground">Only people who can manage this site can add or change domains. Ask <PersonName email={owner} />.</p>;

const Add = ({ full, onAdd }: { /** How many there can be, where all of them are used. */ full: number; onAdd: () => void }) => <Button type="button" reason={full ? `A site can have ${full} domains. Remove one first.` : undefined} onClick={onAdd}><Plus aria-hidden />Add domain…</Button>;

function Listed({ site, data: { items, need_attention: bad, record_known: known }, onAsk, onNavigate }: { site: Site; data: OwnDomains; onAsk: (ask: { what: DomainAsk; domain: OwnDomain }) => void; onNavigate: Navigate }) {
  return (
    <>
      {bad > 0 && items.length > 1 && <p>{plural(bad, "domain")} {bad === 1 ? "needs" : "need"} attention.</p>}
      <ul aria-labelledby="site-domains" className="rounded-md border bg-card">
        {inOrder(items, site).map((d) => <DomainRow key={d.hostname} site={site} domain={d} all={items} recordKnown={known} onAsk={(what) => onAsk({ what, domain: d })} onNavigate={onNavigate} />)}
      </ul>
    </>
  );
}

/** What a site is called without a domain of its own. */
function OwnAddresses({ site }: { site: Site }) {
  const own = site.environments.flatMap((e) => (site.pages_addresses[e.name] ? [{ name: e.name, address: site.pages_addresses[e.name]! }] : []));
  if (own.length === 0) return null;
  const main = site.main_environment && mainAddress(site);
  const rows = [...(main ? [{ name: "Main address", address: `https://${main}`, opens: site.main_environment }] : []), ...own.filter((o) => bareAddress(o.address) !== main).map((o) => ({ ...o, opens: "" }))];
  return (
    <SectionCard title="Addresses that every site has">
      <p className="text-muted-foreground">These addresses always work, and people must sign in to open them.</p>
      <ul className="divide-y">
        {rows.map((r) => (
          <li key={r.address} className="grid items-center gap-x-4 py-1.5 md:grid-cols-[minmax(6rem,1fr)_minmax(0,5fr)]">
            <span className="font-semibold wrap-anywhere">{r.name}</span>
            <span className="flex min-w-0 flex-wrap items-center gap-x-1.5"><WebLink address={r.address} /><CopyButton text={r.address} what={r.opens ? "The main address" : `The address of ${r.name}`} label={r.opens ? "Copy the main address" : `Copy the address of ${r.name}`} />{r.opens && <Quiet>Opens {r.opens}</Quiet>}</span>
          </li>
        ))}
      </ul>
    </SectionCard>
  );
}
