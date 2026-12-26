import { useRef } from "react";
import { FilePlus, Globe, Plus, Sparkles, Upload } from "lucide-react";

import { environmentOf, mayChange, PROD, DEV, type Site } from "@/api/sites/site";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { useElementWidth } from "@/hooks/useElementWidth";
import type { SitePageProps } from "../frame/dialogs";
import { useSiteDialog } from "../frame/dialogs";
import { toFile } from "../words";
import { AboutCard } from "./AboutCard";
import { EnvironmentCard } from "./EnvironmentCard";
import { mainAddress } from "./names";
import { Requests } from "./Requests";

/** Side by side only while each card keeps its width. */
const BESIDE_FROM = 820;
const MOST_BESIDE = 3;

/** Which release is online where (#3381), and what the site is. */
export function EnvironmentsPage({ site, facts, onNavigate }: SitePageProps) {
  const box = useRef<HTMLDivElement>(null);
  const wide = useElementWidth(box) >= BESIDE_FROM;
  const change = mayChange(site);
  const beside = wide && site.environments.length <= MOST_BESIDE;
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <Requests site={site} onNavigate={onNavigate} />
      {change && !environmentOf(site, DEV)?.release && <Start site={site} onNavigate={onNavigate} />}
      <section aria-labelledby="site-environments" className="grid grid-cols-[minmax(0,1fr)] gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 id="site-environments" className="text-base font-semibold">Environments <span className="font-normal text-muted-foreground">{site.environments.length}</span></h2>
          {change && <Add site={site} most={facts?.max_environments} />}
        </div>
        <p className="text-muted-foreground">{explained(site)}</p>
        <ol className={beside ? "grid auto-cols-fr grid-flow-col items-start gap-3" : "grid grid-cols-[minmax(0,1fr)] gap-3"}>
          {site.environments.map((e) => <EnvironmentCard key={e.name} site={site} environment={e} facts={facts?.environments.find((f) => f.name === e.name)} internal={facts?.internal_people} flat={!beside && wide} onNavigate={onNavigate} />)}
        </ol>
        {change && <MainAddress site={site} />}
      </section>
      <div className={wide ? "grid grid-cols-2 items-start gap-4" : "grid grid-cols-[minmax(0,1fr)] gap-4"}>
        <AboutCard site={site} onNavigate={onNavigate} />
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4"><AttributesCard kind="site" id={site.name} onNavigate={onNavigate} /></div>
      </div>
    </div>
  );
}

function Add({ site, most = 10 }: { site: Site; most?: number }) {
  const ask = useSiteDialog();
  const reason = site.environments.length >= most ? `A site can have up to ${most} environments.` : undefined;
  return <Button type="button" variant="link" reason={reason} onClick={() => ask({ kind: "environment" })}><Plus aria-hidden />Add environment…</Button>;
}

function explained(site: Site) {
  // Each site has both, so one that is missing is not shared with the reader.
  if (!site.permissions.manage && !(environmentOf(site, DEV) && environmentOf(site, PROD))) return "Other environments of this site are not shared with you.";
  return `Changes are published to dev first. ${site.environments.length > 2 ? "Promote a release from one environment to the next. Visitors see prod." : "Promote a release to prod to make it visible to visitors."}`;
}

function MainAddress({ site }: { site: Site }) {
  const ask = useSiteDialog();
  const address = mainAddress(site);
  if (!address) return site.address_note ? <p className="text-muted-foreground">{site.address_note}</p> : <p className="text-muted-foreground">This site has no default web address, because the domain for sites is not set up. Add a domain in Domains.</p>;
  return (
    <p className="text-muted-foreground wrap-anywhere">
      The main address {address} opens {site.main_environment ? `${site.main_environment}.` : "no environment. Visitors see “Not found” there."}{" "}
      {site.permissions.own && <Button type="button" variant="link" className="px-1" aria-label="Change main address" onClick={() => ask({ kind: "main" })}>Change…</Button>}
    </p>
  );
}

/** The ways to get the first files into a new site. */
function Start({ site, onNavigate }: Pick<SitePageProps, "site" | "onNavigate">) {
  const ask = useSiteDialog();
  const ways = [
    { icon: Upload, title: "Publish files from your computer", text: "A folder or .zip file with HTML pages, styles and images.", act: "Publish…", go: () => ask({ kind: "publish" }) },
    { icon: Globe, title: "Copy an existing website", text: "Import the pages of a website that is online.", act: "Copy…", go: () => ask({ kind: "copy" }) },
    { icon: FilePlus, title: "Create a page", text: "Start with an empty page.", act: "Create…", go: () => onNavigate(toFile(site.name, "index.html", true)) },
    { icon: Sparkles, title: "Use your assistant", text: "Ask your AI assistant to build the website and publish it here." },
  ];
  return (
    <Card role="region" aria-labelledby="first-files" className="grid gap-1 px-3.5 py-3">
      <h2 id="first-files" className="text-base font-semibold">Add files</h2>
      <p className="text-muted-foreground">Files are published to dev. Visitors see them after you promote the release to prod.</p>
      <ul>
        {ways.map(({ icon: Sign, title, text, act, go }) => (
          <li key={title} className="flex items-center gap-3 border-t py-2 first:border-t-0">
            <Sign aria-hidden className="size-4.5 shrink-0 text-muted-foreground" />
            <span className="min-w-0 flex-1"><b className="block font-semibold">{title}</b><span className="text-muted-foreground">{text}</span></span>
            {act && <Button type="button" variant="outline" aria-label={`${act.replace("…", "")}: ${title}`} onClick={go}>{act}</Button>}
          </li>
        ))}
      </ul>
    </Card>
  );
}
