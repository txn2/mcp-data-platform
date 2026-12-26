import { Suspense, useRef } from "react";
import { Lock } from "lucide-react";

import type { Site, SiteFacts } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { Loading, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useElementWidth } from "@/hooks/useElementWidth";
import { usePlaceName } from "@/lib/goBack";
import { toSite, type Navigate } from "../words";
import { BranchNote } from "./BranchNote";
import { PersonName, SiteHead } from "./SiteHead";
import { TAB_NAMES, tabHere, tabsFor, type SiteTab } from "./siteTabs";
import { TABS } from "./tabContents";
import { WithSite } from "./WithSite";

interface SitePageProps {
  name: string;
  tab: SiteTab;
  location: string;
  onNavigate: Navigate;
}

/** One site (#3380): its top, its parts, and the windows over them. */
export function SitePage(props: SitePageProps) {
  return <WithSite {...props}>{(site, facts) => <Open {...props} site={site} facts={facts} />}</WithSite>;
}

/** Under this width the parts of a site are one list: nine tabs do not fit. */
const TABS_FROM = 820;

function Open({ site, facts, tab: asked, location, onNavigate }: SitePageProps & { site: Site; facts?: SiteFacts }) {
  usePlaceName(site.name);
  const box = useRef<HTMLDivElement>(null);
  const wide = useElementWidth(box) >= TABS_FROM;
  const tab = tabHere(site, asked);
  const tabs = tabsFor(site);
  const page = { site, facts, location, onNavigate };
  const Part = TABS[tab];
  const go = (to: string) => onNavigate(toSite(site.name, to === "environments" ? "" : `/${to}`));
  const part = tabs.includes(tab) ? <Suspense fallback={<Loading label={`Loading ${TAB_NAMES[tab]}`} />}><Part {...page} /></Suspense> : <NotYours site={site} tab={tab} onGo={() => go("environments")} />;
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <SiteHead site={site} onNavigate={onNavigate} />
      {/* The page to release a branch says itself how it ended. */}
      {(tab !== "release" || site.branch?.status === "open") && <BranchNote site={site} releasing={tab === "release"} onNavigate={onNavigate} />}
      {wide ? (
        <Tabs value={tab} onValueChange={go}>
          <TabsList aria-label="Site sections">{tabs.map((t) => <TabsTrigger key={t} value={t}>{TAB_NAMES[t]}</TabsTrigger>)}</TabsList>
          <TabsContent value={tab} className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">{part}</TabsContent>
        </Tabs>
      ) : (
        <>
          <Select value={tab} onValueChange={go}>
            <SelectTrigger aria-label="Site section" className="w-full"><SelectValue>{TAB_NAMES[tab]}</SelectValue></SelectTrigger>
            <SelectContent>{tabs.map((t) => <SelectItem key={t} value={t}>{TAB_NAMES[t]}</SelectItem>)}</SelectContent>
          </Select>
          <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">{part}</div>
        </>
      )}
    </div>
  );
}

function NotYours({ site, tab, onGo }: { site: Site; tab: SiteTab; onGo: () => void }) {
  return <Say icon={Lock} title={`You do not have access to ${TAB_NAMES[tab]}`} actions={<Button type="button" onClick={onGo}>Go to Environments</Button>}>This page is available to people who can manage this site. Contact <PersonName email={site.owner_email} /> for access.</Say>;
}
