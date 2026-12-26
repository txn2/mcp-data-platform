import type { ReactNode } from "react";

import { useItemProjects } from "@/api/portal/hooks/projects";
import { useWhoCanOpen } from "@/api/portal/hooks/whoCanOpen";
import { useClearResourceThumbnail } from "@/api/resources/hooks";
import { useSiteAddresses, type SiteAddresses } from "@/api/resources/siteAddresses";
import type { Resource, ResourceUsage } from "@/api/resources/types";
import { AttributesCard } from "@/components/attributes/AttributesCard";
import { Person } from "@/components/patterns/Person";
import { CardAct, FactCard, FactRow, FactRows } from "@/components/reading/FactCard";
import { Few } from "@/components/reading/Few";
import { LongText } from "@/components/reading/LongText";
import { PictureCard } from "@/components/reading/PictureCard";
import { ProducersCard } from "@/components/reading/ProducersCard";
import { TablesCard } from "@/components/tables/TablesCard";
import { Button } from "@/components/ui/button";
import { NotLoaded } from "@/components/ui/say";
import { TagList, When } from "@/components/ui/values";
import { linkToOpen } from "@/lib/assetLinks";
import { copyText } from "@/lib/copyLink";
import { formatBytes } from "@/lib/format";
import { EMPTY_LIST, toAddress } from "@/lib/list";
import { resourceSubject } from "@/lib/thumbnailSubject";
import { plural, sayCount } from "@/lib/values";
import type { Navigate } from "@/pages/assets/parts/AssetsFrame";
import { NamedLinks } from "@/pages/assets/parts/NamedLinks";
import { WhoHas } from "@/pages/assets/parts/who";
import { SEARCH_CHOICES } from "../files/FileForms";
import { hasSiteTimes, siteState, siteTime, sitesSentence } from "../parts/siteTimesFormat";
import type { FileDoingHere } from "./Head";
import type { FileThing } from "./thing";

interface Props {
  thing: FileThing;
  onDo: (what: FileDoingHere) => void;
  onNavigate: Navigate;
}

/** What the file is, who can open it, and what is made of it. */
export function DetailsTab({ thing, onDo, onNavigate }: Props) {
  const { id, file, can, mine, admin, current } = thing;
  const clear = useClearResourceThumbnail();
  return (
    <>
      <About thing={thing} onDo={onDo} onNavigate={onNavigate} />
      <TablesCard kind="resource" id={id} name={file.display_name} contentType={file.mime_type} fileName={file.filename} noun="file" version={current ?? 1} can={can} who="Anyone who can edit the file" />
      <OnSites thing={thing} onDo={onDo} />
      <ProducersCard kind="resource" id={id} noun="file" mine={mine} owner={file.uploader_email} admin={admin} onNavigate={onNavigate} />
      <AttributesCard kind="resource" id={id} onNavigate={onNavigate} />
      {can && <PictureCard subject={resourceSubject(file)} again={clear} />}
    </>
  );
}

const SEARCH: Record<string, string> = Object.fromEntries(SEARCH_CHOICES.map((c) => [c.value, c.value === "none" ? "No. People open it from its folder" : c.label]));

function Who({ id, mine }: { id: string; mine: boolean }) {
  const who = useWhoCanOpen("resources", id);
  if (who.isError) return <NotLoaded small what="Who can open it" onRetry={() => void who.refetch()} />;
  return who.data ? <WhoHas who={who.data} mine={mine} noun="file" /> : null;
}

function Projects({ id, onNavigate }: { id: string; onNavigate: Navigate }) {
  const projects = useItemProjects("resource", id).data?.projects ?? [];
  if (projects.length === 0) return null;
  return <FactRow label="Projects"><NamedLinks links={projects.map((p) => ({ id: p.id, name: p.name, path: `/projects/${encodeURIComponent(p.id)}` }))} none="None" onNavigate={onNavigate} /></FactRow>;
}

function About({ thing, onDo, onNavigate }: Props) {
  const { id, file, can, base, mine, kind, shares } = thing;
  const list = (tag: string) => onNavigate(`${base}/lib/all${toAddress({ ...EMPTY_LIST, filters: { tag: [tag] } })}`);
  return (
    <FactCard title="Description" action={can && <CardAct about="name, description and tags" onClick={() => onDo("edit")}>Edit…</CardAct>}>
      <LongText text={file.description} none="No description yet." />
      {file.tags.length > 0 ? <TagList tags={file.tags} onOpen={list} limit={8} /> : <p className="text-muted-foreground">No tags</p>}
      <FactRows>
        <FactRow label="Who can open it">
          <Who id={id} mine={mine} />
          {shares && <div className="-ml-1"><CardAct about="this file" onClick={() => onDo("share")}>Share…</CardAct></div>}
        </FactRow>
        <FactRow label="Uploaded by">{mine ? "You" : <Person email={file.uploader_email} />}, <When at={file.created_at} /></FactRow>
        <FactRow label="Kind">{kind}{can && <CardAct about="the kind of the file" onClick={() => onDo("kind")}>Change…</CardAct>}</FactRow>
        <FactRow label="Size">{formatBytes(file.size_bytes)}</FactRow>
        <FactRow label="Included in search">{SEARCH[file.index_policy ?? "full"]}</FactRow>
        <Read file={file} />
        <Projects id={id} onNavigate={onNavigate} />
      </FactRows>
      {file.uri && <Address uri={file.uri} />}
    </FactCard>
  );
}

const DOORS: Record<string, string> = { mcp_read: "assistants", fetch: "searches by assistants", rest_download: "the portal and programs" };

/** "Assistants 6, the portal and programs 4" */
function byWhom({ by_surface_30d: ways = {} }: ResourceUsage): string {
  const said = Object.entries(ways).filter(([, n]) => n > 0).sort((a, b) => b[1] - a[1]).map(([way, n]) => `${DOORS[way] ?? "others"} ${sayCount(n)}`).join(", ");
  return said.charAt(0).toUpperCase() + said.slice(1);
}

function Read({ file: { usage, last_read_at: own } }: { file: Resource }) {
  const last = own ?? usage?.last_read_at;
  if (!usage) return last ? <FactRow label="Last read"><When at={last} /></FactRow> : null;
  const by = byWhom(usage);
  return (
    <>
      <FactRow label="Read">
        {usage.reads_30d > 0 ? `${plural(usage.reads_30d, "time")} in the last 30 days` : "Not opened in the last 30 days"}
        {last && <>, last <When at={last} /></>}
      </FactRow>
      {by && <FactRow label="By whom">{by}</FactRow>}
    </>
  );
}

function Address({ uri }: { uri: string }) {
  return (
    <div className="grid gap-1 border-t pt-2">
      <h3 className="text-muted-foreground">Address for assistants and automations</h3>
      <div className="flex items-start gap-2">
        <span className="min-w-0 flex-1 font-mono text-code break-all">{uri}</span>
        <Button type="button" variant="outline" className="shrink-0" onClick={() => copyText(uri, "The address")}>Copy</Button>
      </div>
    </div>
  );
}

function Shown({ file }: { file: Resource }): ReactNode {
  const state = siteState(file);
  return (
    <FactRows>
      <FactRow label="Now">{state?.label ?? "Always shown"}</FactRow>
      {file.visible_from && state?.kind !== "waiting" && <FactRow label="Shown from">{siteTime(file.visible_from)}</FactRow>}
      {file.visible_until && <FactRow label="Until">{siteTime(file.visible_until)}</FactRow>}
    </FactRows>
  );
}

function SiteLink({ address }: { address: string }) {
  const href = linkToOpen(address);
  if (!href) return <span className="wrap-anywhere">{address}</span>;
  return <a href={href} target="_blank" rel="noopener noreferrer" className="rounded-sm text-link wrap-anywhere outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:inline-flex max-md:min-h-11 max-md:items-center">{address}</a>;
}

const sayOriginal = ({ original_filename: given, filename }: Resource) => (given && given !== filename ? given : "");

/** Which sites show the file, when, and at which addresses. Nothing for a file that no site has. */
function OnSites({ thing: { id, file, can }, onDo }: Pick<Props, "thing" | "onDo">) {
  const read = useSiteAddresses(id);
  const timed = hasSiteTimes(file);
  if (!timed && !read.isError && !isServed(read.data)) return null;
  return (
    <FactCard title="On sites" action={can && timed && <CardAct about="when sites show it" onClick={() => onDo("edit")}>Change…</CardAct>}>
      {file.on_sites && <p>{sitesSentence(file.on_sites)}</p>}
      {timed && <Shown file={file} />}
      {read.isError && <NotLoaded small what="The addresses on sites" onRetry={() => void read.refetch()} />}
      {read.data && <Addresses file={file} at={read.data} />}
    </FactCard>
  );
}

const isServed = (at?: SiteAddresses) => at !== undefined && (at.addresses.length > 0 || at.others);

function Addresses({ file, at: { addresses, others } }: { file: Resource; at: SiteAddresses }) {
  const some = addresses.length > 0;
  const given = some && sayOriginal(file);
  return (
    <>
      {some && (
        <Few of={addresses} keyOf={(a) => a.address} label="Addresses on sites">
          {(a) => <div className="py-1"><span className="block text-muted-foreground">{a.site}, {a.environment}</span><SiteLink address={a.address} /></div>}
        </Few>
      )}
      {given && <p className="text-muted-foreground">Pages that ask for this file as <span className="font-mono text-code break-all">{given}</span> get it too.</p>}
      {others && <p className="text-muted-foreground">{some ? "It is also shown" : "It is shown"} on sites that you cannot open.</p>}
    </>
  );
}
