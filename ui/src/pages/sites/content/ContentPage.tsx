import { useState } from "react";
import { Clock, Folder, FolderOpen, Pencil, Plus, Trash2 } from "lucide-react";

import { useSiteFolders, type SiteFolder, type SiteFolders } from "@/api/sites/folders";
import { environmentOf, mayChange, useSiteRequests, type Site, type SiteFacts } from "@/api/sites/site";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Note, Say } from "@/components/ui/say";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { versionOf } from "../environments/names";
import { LibraryName } from "../FolderField";
import type { SitePageProps } from "../frame/dialogs";
import { PageLink, Quiet } from "../parts";
import { SETTING_FORMS } from "../settings/settingForms";
import type { Navigate } from "../words";
import { FolderSheet, RemoveFolder } from "./FolderSheets";
import { PagesMade } from "./PagesMade";

const FEW = 8;

type Open = { is: "add" } | { is: "change"; folder: SiteFolder } | { is: "remove"; folder: SiteFolder } | { is: "own"; folder: SiteFolder; environment: string };

/** Where a folder is in Resources. */
const folderPage = (f: Pick<SiteFolder, "scope" | "scope_id" | "folder">) =>
  `/resources/lib/${encodeURIComponent(f.scope === "user" ? "user" : f.scope_id ? `${f.scope}:${f.scope_id}` : f.scope)}/${f.folder.split("/").map(encodeURIComponent).join("/")}`;

function Unread({ failed, onRetry }: { failed: boolean; onRetry: () => void }) {
  return failed ? <NotLoaded what="The folders" onRetry={onRetry} /> : <Loading label="Loading the folders"><LoadingRows rows={6} /></Loading>;
}

/** The folders of Resources that a site shows, and the pages made from them (#3390). */
export function ContentPage({ site, facts, onNavigate }: SitePageProps) {
  const read = useSiteFolders(site.name);
  const [open, setOpen] = useState<Open | null>(null);
  const [all, setAll] = useState(false);
  const { data } = read;
  if (!data) return <Unread failed={read.isError} onRetry={() => void read.refetch()} />;
  const may = mayChange(site);
  const { items, most } = data;
  const add = may && <Button type="button" reason={items.length >= most ? `A site can have up to ${most} folders` : undefined} onClick={() => setOpen({ is: "add" })}><Plus aria-hidden />Add folder…</Button>;
  const windows = open && <Windows open={open} site={site} facts={facts} list={data} onClose={() => setOpen(null)} />;
  if (items.length === 0) {
    return <><Say icon={FolderOpen} title="No folder is connected yet" actions={add || undefined}>Connect a folder in Resources to show its pictures, documents or articles on this site. Changes in the folder appear on the site without a new release.</Say>{windows}</>;
  }
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
      <section className="grid grid-cols-[minmax(0,1fr)] gap-2.5" aria-labelledby="site-folders">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 id="site-folders" className="text-base font-semibold">Folders from Resources <Quiet className="font-normal">{items.length}</Quiet></h2>
          {add}
        </div>
        <p className="text-muted-foreground">Changes in these folders appear on the site without a new release.</p>
        <Public site={site} folders={items} />
        <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,18rem),1fr))] gap-3">{(all ? items : items.slice(0, FEW)).map((f) => <Card key={f.prefix} site={site} folder={f} may={may} onOpen={setOpen} onNavigate={onNavigate} />)}</ul>
        {items.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${items.length} folders`}</Button>}
      </section>
      <PagesMade site={site} pages={data.pages.filter((p) => environmentOf(site, p.environment)?.release)} onNavigate={onNavigate} />
      {windows}
    </div>
  );
}

function Windows({ open, site, facts, list, onClose }: { open: Open; site: Site; facts?: SiteFacts; list: SiteFolders; onClose: () => void }) {
  if (open.is === "add") return <FolderSheet site={site} list={list} onClose={onClose} />;
  if (open.is === "change") return <FolderSheet site={site} list={list} folder={open.folder} onClose={onClose} />;
  if (open.is === "remove") return <RemoveFolder site={site} list={list} folder={open.folder} onClose={onClose} />;
  const environment = environmentOf(site, open.environment);
  const folder = environment?.folders?.find((f) => f.prefix === open.folder.prefix);
  const Own = SETTING_FORMS.folder;
  return environment && folder ? <Own site={site} environment={environment} folder={folder} facts={facts} version={versionOf(facts, environment.name)} onClose={onClose} /> : null;
}

/** What is in the folders can be read by anyone where an environment is open to them. */
function Public({ site, folders }: { site: Site; folders: SiteFolder[] }) {
  const open = site.environments.filter((e) => e.public_domains.length > 0);
  if (open.length === 0) return null;
  return (
    <Note tone="warn" title={`Anyone can open the files in ${folders.length === 1 ? "this folder" : "these folders"}, without signing in.`}>
      {listed(open.map((e) => e.name))} {open.length === 1 ? "is" : "are"} public, for example at <span className="wrap-anywhere">{open[open.length - 1]!.public_domains[0]}{folders[0]!.prefix}</span>.
    </Note>
  );
}

interface CardProps {
  site: Site;
  folder: SiteFolder;
  may: boolean;
  onOpen: (open: Open) => void;
  onNavigate: Navigate;
}

function Card(props: CardProps) {
  const { site, folder: f, may } = props;
  const waiting = useSiteRequests(site.name).data?.items.filter((r) => r.kind === "folder" && r.status === "pending" && r.folders?.includes(f.prefix)) ?? [];
  return (
    <li aria-label={f.prefix} className="grid grid-cols-[minmax(0,1fr)] content-start gap-2 rounded-md border bg-card p-3.5">
      <div className="flex items-center gap-2">
        <b className="min-w-0 flex-1 font-mono text-code font-semibold wrap-anywhere">{f.prefix}</b>
        <Badge variant="secondary">{f.content ? "Pages" : "Files"}</Badge>
        {(f.state === "open" || may) && <Menu {...props} />}
      </div>
      <Source {...props} />
      {f.own.length > 0 && <Others own={f.own} />}
      {waiting.map((r) => <p key={r.id} className="flex items-center gap-1.5 text-muted-foreground"><Clock aria-hidden className="size-3.5 shrink-0" />Another folder for {r.environment} waits for approval</p>)}
    </li>
  );
}

function Menu({ site, folder: f, may, onOpen, onNavigate }: CardProps) {
  const open: Action[] = f.state === "open" ? [{ id: "open", label: "Open the folder", icon: FolderOpen, onSelect: () => onNavigate(folderPage(f)) }] : [];
  if (!may) return <ActionMenu label={`More for ${f.prefix}`} groups={[open]} />;
  const others: Action[] = f.state === "gone" ? [] : site.environments.map((e) => ({ id: `own-${e.name}`, label: `Another folder for ${e.name}…`, icon: Folder, onSelect: () => onOpen({ is: "own", folder: f, environment: e.name }) }));
  return <ActionMenu label={`More for ${f.prefix}`} groups={[[...open, { id: "change", label: "Change…", icon: Pencil, onSelect: () => onOpen({ is: "change", folder: f }) }, ...others]]} destructive={[{ id: "remove", label: "Remove from site…", icon: Trash2, onSelect: () => onOpen({ is: "remove", folder: f }) }]} />;
}

/** Which folder it is, or that it is gone. */
function Source({ folder: f, may, onOpen, onNavigate }: CardProps) {
  if (f.state === "gone") return <Note tone="error" title={`The folder “${f.folder}” is no longer in Resources.`}>Addresses that start with {f.prefix} show “Not found”.{may && <div className="mt-2"><Button type="button" variant="outline" onClick={() => onOpen({ is: "change", folder: f })}>Choose another folder…</Button></div>}</Note>;
  const seen = f.state === "open";
  return (
    <>
      <p className="flex items-start gap-2 wrap-anywhere"><Folder aria-hidden className="mt-0.75 size-3.75 shrink-0 text-muted-foreground" /><span className="min-w-0">{seen ? <PageLink to={folderPage(f)} onNavigate={onNavigate} className="inline underline underline-offset-2 max-md:min-h-0">{f.folder}</PageLink> : `“${f.folder}”`} in <LibraryName place={f} />{seen && `, ${plural(f.files ?? 0, "file")}`}</span></p>
      {!seen && <p className="text-muted-foreground">You cannot open this folder, because it is not shared with you.</p>}
      <p className="text-muted-foreground">{f.content ? "Each file becomes a page of the site." : "The files are shown unchanged."}</p>
    </>
  );
}

/** The environments that show another folder at the same address. */
const Others = ({ own }: { own: SiteFolder["own"] }) => (
  <ul className="rounded-sm bg-muted px-2.5 py-1.5">
    {own.map((o) => <li key={o.environment} className="wrap-anywhere">{o.environment} uses <b className="font-semibold">{o.folder}</b> in <LibraryName place={o} />{o.state === "open" && `, ${plural(o.files ?? 0, "file")}`}{o.state === "gone" && <span className="text-destructive">. It is no longer in Resources</span>}</li>)}
  </ul>
);
