import { useState, type ReactNode } from "react";
import { Lock } from "lucide-react";

import { useSite, useSiteFacts, type Site, type SiteFacts } from "@/api/sites/site";
import { RecordOpen } from "@/components/library/RecordOpen";
import { PageHeader } from "@/components/patterns/PageHeader";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Skeleton } from "@/components/ui/skeleton";
import { goBack } from "@/lib/goBack";
import type { Navigate } from "../words";
import { SiteDialogContext, type Asked } from "./dialogs";
import { SiteDialogs } from "./SiteDialogs";
import { PersonName } from "./SiteHead";

const missing = (e: unknown) => (e as { status?: number } | null)?.status === 404;

interface WithSiteProps {
  name: string;
  location: string;
  onNavigate: Navigate;
  children: (site: Site, facts?: SiteFacts) => ReactNode;
}

/** Reads the site a page is about, says when there is none, and holds the windows that open over the page. */
export function WithSite({ name, location, onNavigate, children }: WithSiteProps) {
  const site = useSite(name);
  const facts = useSiteFacts(name);
  const [dialog, setDialog] = useState<Asked | null>(null);
  // Somebody who can open none of its environments still gets the name of a
  // site, and the facts then say that there is nothing for them.
  if (missing(site.error) || missing(facts.error)) return <Lost known={site.data} onNavigate={onNavigate} />;
  if (site.data) {
    return (
      <SiteDialogContext.Provider value={setDialog}>
        {facts.data && <RecordOpen kind="site" id={site.data.name} />}
        {children(site.data, facts.data)}
        {dialog && <SiteDialogs site={site.data} facts={facts.data} location={location} onNavigate={onNavigate} asked={dialog} onClose={() => setDialog(null)} />}
      </SiteDialogContext.Provider>
    );
  }
  if (site.isError) {
    return (
      <Bare onNavigate={onNavigate}>
        <NotLoaded what="The site" onRetry={() => void site.refetch()} />
      </Bare>
    );
  }
  return <Bare onNavigate={onNavigate}><Loading label="Loading the site"><Waiting /></Loading></Bare>;
}

const Waiting = () => <div className="grid gap-3"><Skeleton className="h-5.5 w-55" /><Skeleton className="h-3 w-4/5 max-w-95" /><Skeleton className="h-control w-full" /><div className="grid gap-4 md:grid-cols-2"><Skeleton className="h-95" /><Skeleton className="h-95" /></div></div>;

function Bare({ onNavigate, children }: { onNavigate: Navigate; children: ReactNode }) {
  return <div className="grid gap-3"><PageHeader backLabel="Sites" onBack={() => goBack(onNavigate, "/sites")} title={<span className="sr-only">Site</span>} />{children}</div>;
}

function Lost({ known, onNavigate }: { known?: Site; onNavigate: Navigate }) {
  const go = <Button type="button" onClick={() => onNavigate("/sites")}>Go to Sites</Button>;
  return (
    <Bare onNavigate={onNavigate}>
      {known
        ? <Say icon={Lock} title={`You no longer have access to ${known.name}`} actions={go}>The site is no longer shared with you. Contact the owner, <PersonName email={known.owner_email} />, for access.</Say>
        : <Say title="Site not found" actions={go}>The site was deleted, or the link is incomplete.</Say>}
    </Bare>
  );
}
