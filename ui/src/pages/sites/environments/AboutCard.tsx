import { useState, type ReactNode } from "react";

import { useItemProjects } from "@/api/portal/hooks/projects";
import { mayChange, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Person } from "@/components/patterns/Person";
import { Fact, Facts, Gap, When } from "@/components/ui/values";
import { useSiteDialog } from "../frame/dialogs";
import { PageLink, WebLink } from "../parts";
import type { Navigate } from "../words";

const LONG = 420;

/** What the site is for, whose it is, and what it belongs to. */
export function AboutCard({ site, onNavigate }: { site: Site; onNavigate: Navigate }) {
  const ask = useSiteDialog();
  const projects = useItemProjects("site", site.name).data?.projects ?? [];
  return (
    <Card role="region" aria-labelledby="about-site" className="grid grid-cols-[minmax(0,1fr)] gap-2 px-3.5 py-3">
      <div className="flex items-center justify-between gap-2">
        <h2 id="about-site" className="text-base font-semibold">About</h2>
        {site.permissions.own && mayChange(site) && <Button type="button" variant="link" aria-label="Edit description and owner" onClick={() => ask({ kind: "about" })}>Edit…</Button>}
      </div>
      <Description text={site.description} />
      <Facts>
        <Fact label="Owner"><Person email={site.owner_email} /></Fact>
        <Fact label="Created"><When at={site.created_at} /></Fact>
        <Fact label="Domains"><Few most={2} items={site.domains.map((d) => <WebLink key={d.hostname} address={`https://${d.hostname}`} cut />)} /></Fact>
        <Fact label="Applications"><Few most={3} items={(site.applications ?? []).map((a) => <PageLink key={a.id} to={`/applications/${encodeURIComponent(a.name)}`} onNavigate={onNavigate}>{a.name}</PageLink>)} /></Fact>
        <Fact label="Projects"><Few most={3} items={projects.map((p) => <PageLink key={p.id} to={`/projects/${p.id}`} onNavigate={onNavigate}>{p.name}</PageLink>)} /></Fact>
      </Facts>
    </Card>
  );
}

function Description({ text }: { text: string }) {
  const [all, setAll] = useState(false);
  if (!text) return <p className="text-muted-foreground">No description yet.</p>;
  const long = text.length >= LONG;
  return (
    <>
      <p className="wrap-anywhere whitespace-pre-line">{all || !long ? text : `${text.slice(0, 380).replace(/\s+\S*$/, "")}…`}</p>
      {long && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show the whole description"}</Button>}
    </>
  );
}

/** The first of them, and the way to the others. */
function Few({ items, most }: { items: ReactNode[]; most: number }) {
  const [all, setAll] = useState(false);
  if (items.length === 0) return <Gap kind="none" />;
  return (
    <div className="grid justify-items-start">
      {all ? items : items.slice(0, most)}
      {items.length > most && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `${items.length - most} more`}</Button>}
    </div>
  );
}
