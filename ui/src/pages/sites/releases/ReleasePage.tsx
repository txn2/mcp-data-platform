import { useState } from "react";
import { ExternalLink } from "lucide-react";

import { useReleaseFacts, type ReleaseRow } from "@/api/sites/releases";
import { DEV, environmentOf, mayChange, type Site } from "@/api/sites/site";
import { PageHeader } from "@/components/patterns/PageHeader";
import { ActionMenu } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { goBack } from "@/lib/goBack";
import { externalLinkProps } from "@/lib/assetLinks";
import { fromAddress } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { useSiteDialog, type SitePageProps } from "../frame/dialogs";
import { toRelease, toSite, type Navigate } from "../words";
import { Problems } from "./Problems";
import { ReleaseFiles, ReleaseRedirects } from "./ReleaseContents";
import { sayLeaving } from "./ReleaseLine";
import { About, Moves, Start } from "./ReleaseParts";
import { nextFor, useReleaseMenu } from "./useReleaseMenu";
import { WhatChanged } from "./WhatChanged";

const COMPARE = "compare";

/** The address without the release it is compared with: what is left is the list it was opened from. */
function addressOf(location: string) {
  const q = new URLSearchParams(/\?([^#]*)/.exec(location)?.[1] ?? "");
  const compare = Number(q.get(COMPARE)) || undefined;
  q.delete(COMPARE);
  const list = q.toString() ? `?${q}` : "";
  const comparing = (from?: number) => {
    const next = new URLSearchParams(q);
    if (from) next.set(COMPARE, String(from));
    return next.toString() ? `?${next}` : "";
  };
  return { compare, list, comparing };
}

const missing = (e: unknown) => (e as { status?: number } | null)?.status === 404;

/** One release (#3392): what it changed, whether something is wrong with it, and where it was. */
export function ReleasePage({ site, location, onNavigate, number }: SitePageProps & { number: number }) {
  const { compare, list, comparing } = addressOf(location);
  const facts = useReleaseFacts(site.name, number, fromAddress(list));
  const all = toSite(site.name, `/releases${list}`);
  const back = () => goBack(onNavigate, all);
  const r = facts.data;
  if (r) return <Shown site={site} release={r} compare={compare} onCompare={(from) => onNavigate(toRelease(site.name, number, comparing(from)), { replace: true })} onBack={back} onNavigate={onNavigate} />;
  return (
    <>
      <PageHeader within backLabel="All releases" onBack={back} title={`Release ${sayCount(number)}`} />
      {missing(facts.error) && <Say title={`Release ${sayCount(number)} not found`} actions={<Button type="button" onClick={() => onNavigate(all)}>Go to Releases</Button>}>{newest(site)}</Say>}
      {facts.isError && !missing(facts.error) && <NotLoaded what="The release" onRetry={() => void facts.refetch()} />}
      {facts.isLoading && <Loading label="Loading the release"><LoadingRows rows={8} /></Loading>}
    </>
  );
}

function newest(site: Site) {
  const release = environmentOf(site, DEV)?.release;
  return release ? `The latest release of this site is ${sayCount(release)}.` : "The link is incomplete, or the site has no release yet.";
}

interface ShownProps {
  site: Site;
  release: ReleaseRow;
  compare?: number;
  onCompare: (from?: number) => void;
  onBack: () => void;
  onNavigate: Navigate;
}

function Shown(props: ShownProps) {
  const { site, release: r, onBack } = props;
  const [choosing, setChoosing] = useState(false);
  const looksInside = site.permissions.manage && !r.deleted;
  return (
    <>
      <PageHeader
        within
        backLabel="All releases"
        onBack={onBack}
        title={`Release ${sayCount(r.number)}`}
        marks={r.served_in.map((e) => <Badge key={e}>{e}</Badge>)}
        actions={<Actions site={site} release={r} onCompare={looksInside ? () => setChoosing(true) : undefined} />}
      />
      {r.deleted && <Note tone="warn" title={<>The files of this release were deleted <When at={r.deleted} />.</>}>The note and history are still available.</Note>}
      {r.leaving && <Note tone="warn" title={`${sayLeaving(r.leaving)}.`}>Download the release if you still need it.</Note>}
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,1fr)]">
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
          <Start site={site.name} release={r} />
          {looksInside && <Inside {...props} choosing={choosing} onChoosing={setChoosing} />}
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
          <About site={site.name} release={r} onNavigate={props.onNavigate} />
          <Moves site={site.name} release={r} />
        </div>
      </div>
    </>
  );
}

/** What only somebody who manages the site can read. */
function Inside({ site, release: r, compare, onCompare, onNavigate, choosing, onChoosing }: ShownProps & { choosing: boolean; onChoosing: (on: boolean) => void }) {
  return (
    <>
      <Problems site={site} number={r.number} online={r.served_in.length > 0} onNavigate={onNavigate} />
      <WhatChanged site={site} release={r} compare={compare} onCompare={onCompare} choosing={choosing} onChoosing={onChoosing} onNavigate={onNavigate} />
      <ReleaseFiles site={site.name} release={r} onNavigate={onNavigate} />
      <ReleaseRedirects site={site.name} number={r.number} />
    </>
  );
}

function Actions({ site, release: r, onCompare }: { site: Site; release: ReleaseRow; onCompare?: () => void }) {
  const ask = useSiteDialog();
  const menu = useReleaseMenu(site);
  const next = mayChange(site) && !r.deleted ? nextFor(site, r)[0] : undefined;
  return (
    <>
      <OpenIt site={site} online={r.served_in[r.served_in.length - 1]} />
      {next && <Button type="button" onClick={() => ask({ kind: "promote", environment: next.name })}>Promote to {next.name}…</Button>}
      <ActionMenu label={`More actions for release ${r.number}`} groups={menu(r, { onCompare })} />
    </>
  );
}

function OpenIt({ site, online = "" }: { site: Site; online?: string }) {
  const away = externalLinkProps(site.addresses[online] ?? "");
  if (!away.target) return null;
  return <Button asChild variant="outline"><a href={site.addresses[online]} {...away}><ExternalLink aria-hidden />Open in {online}<span className="sr-only">, opens in a new tab</span></a></Button>;
}
