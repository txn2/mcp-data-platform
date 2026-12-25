import { useState } from "react";
import { Copy, Download, FileCode, Search, Upload } from "lucide-react";

import { useFileRow, useFileText, useFileUses, type SiteFile } from "@/api/sites/files";
import { releaseFileAddress } from "@/api/sites/releases";
import { DEV, mayChange, type Site, type SiteFacts } from "@/api/sites/site";
import { AuthImg } from "@/components/AuthImg";
import { TEXT_INLINE_LIMIT } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { Fact, Facts, When } from "@/components/ui/values";
import { copyText } from "@/lib/copyLink";
import { canDraw, endingOf } from "@/lib/file";
import { formatBytes } from "@/lib/format";
import { sayCount } from "@/lib/values";
import { addressPath, baseOf, hasAddress, isTextFile, kindOf } from "../files/kinds";
import { PersonName } from "../frame/SiteHead";
import { WithSite } from "../frame/WithSite";
import { PageLink, Quiet } from "../parts";
import { bareAddress, toFile, toSite, type Navigate } from "../words";
import { FileFrame, useFileMenu } from "./FileFrame";
import { TextPage } from "./TextPage";

interface FilePageProps {
  site: string;
  path: string;
  /** It is written here for the first time. */
  fresh: boolean;
  location: string;
  onNavigate: Navigate;
}

/** One of the files in dev (#3389): its text with the page beside it, or what it is. */
export function FilePage({ site: name, ...props }: FilePageProps) {
  return <WithSite name={name} location={props.location} onNavigate={props.onNavigate}>{(site, facts) => (props.fresh ? <Written {...props} site={site} facts={facts} file={null} /> : <Known key={props.path} {...props} site={site} facts={facts} />)}</WithSite>;
}

interface OpenProps extends Omit<FilePageProps, "site"> {
  site: Site;
  facts?: SiteFacts;
}

function Known(props: OpenProps) {
  const { site, path, onNavigate } = props;
  const row = useFileRow(site.name, path);
  if (row.data?.file) return <Found {...props} file={row.data.file} release={row.data.release} />;
  const back = <Button type="button" onClick={() => onNavigate(toSite(site.name, "/files"))}>Go to the files</Button>;
  return (
    <FileFrame site={site} path={path} onNavigate={onNavigate}>
      {row.isError && <NotLoaded what="The file" onRetry={() => void row.refetch()} />}
      {row.isLoading && <Loading label="Opening the file"><LoadingRows rows={8} /></Loading>}
      {row.data && <Say icon={Search} title="File not found" actions={back}>There is no file “<span className="wrap-anywhere">{path}</span>” in dev. It was deleted or renamed, or the link is incomplete.</Say>}
    </FileFrame>
  );
}

function Found(props: OpenProps & { file: SiteFile; release: number }) {
  const { file: f, site } = props;
  if (!isTextFile(f.path, f.content_type)) return <Other {...props} />;
  if (f.size > TEXT_INLINE_LIMIT) return <TooLarge {...props} />;
  return <Written {...props} site={site} file={f} />;
}

function Written({ file, ...props }: OpenProps & { file: SiteFile | null }) {
  const { site, path, fresh, onNavigate } = props;
  const text = useFileText(site.name, path, !fresh);
  if (fresh) return <TextPage {...props} text={null} size={0} type="" />;
  if (text.data) return <TextPage {...props} text={text.data} size={file?.size ?? 0} type={text.data.content_type} />;
  return (
    <FileFrame site={site} path={path} onNavigate={onNavigate}>
      {text.isError ? <NotLoaded what="The file" onRetry={() => void text.refetch()} /> : <Loading label="Opening the file"><LoadingRows rows={8} /></Loading>}
    </FileFrame>
  );
}

const aboutOf = (path: string, release: number) => `${kindOf(path).word}, release ${sayCount(release)} in dev`;

function TooLarge({ site, path, file: f, release, onNavigate }: OpenProps & { file: SiteFile; release: number }) {
  const { ask, menu, windows, download } = useFileMenu(site, { path, size: f.size, release }, onNavigate);
  return (
    <FileFrame site={site} path={path} about={`${kindOf(path).word}, ${formatBytes(f.size)}`} actions={menu} onNavigate={onNavigate}>
      <Say icon={FileCode} title="This file is too large to change here" actions={<><Button type="button" onClick={download}><Download aria-hidden />Download</Button>{mayChange(site) && <Button type="button" variant="outline" onClick={() => ask({ kind: "replace", path, size: f.size })}><Upload aria-hidden />Replace…</Button>}</>}>
        Files up to {formatBytes(TEXT_INLINE_LIMIT)} can be changed here. Download the file, change it on your computer, then replace it.
      </Say>
      {windows}
    </FileFrame>
  );
}

/** A picture, a font or a document: what it is, and which pages use it. */
function Other(props: OpenProps & { file: SiteFile; release: number }) {
  const { site, path, file: f, release, onNavigate } = props;
  const { ask, menu, windows, download } = useFileMenu(site, { path, size: f.size, release }, onNavigate);
  const [seen, setSeen] = useState<Seen>(null);
  return (
    <FileFrame site={site} path={path} about={aboutOf(path, release)} actions={<>{mayChange(site) && <Button type="button" onClick={() => ask({ kind: "replace", path, size: f.size })}><Upload aria-hidden />Replace…</Button>}{menu}</>} onNavigate={onNavigate}>
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        {canDraw(path) && seen !== "failed" ? <Picture address={releaseFileAddress(site.name, release, path)} name={baseOf(path)} onSeen={setSeen} /> : <NotDrawn path={path} onDownload={download} />}
        <About {...props} seen={seen} />
      </div>
      {windows}
    </FileFrame>
  );
}

type Seen = { width: number; height: number } | "failed" | null;

const Picture = ({ address, name, onSeen }: { address: string; name: string; onSeen: (seen: Seen) => void }) => (
  <div className="grid place-items-center rounded-md border bg-muted p-4">
    <AuthImg src={address} alt={name} className="max-h-[60dvh] max-w-full object-contain" onLoad={(e) => onSeen({ width: e.currentTarget.naturalWidth, height: e.currentTarget.naturalHeight })} onError={() => onSeen("failed")} onLoadFailed={() => onSeen("failed")} />
  </div>
);

function NotDrawn({ path, onDownload }: { path: string; onDownload: () => void }) {
  const ending = endingOf(path);
  return <Say icon={kindOf(path).icon} title={`${ending ? `A ${ending.toUpperCase()} file` : "This file"} cannot be shown here`} actions={<Button type="button" variant="outline" onClick={onDownload}><Download aria-hidden />Download</Button>}>Download the file to open it on your computer.</Say>;
}

function About({ site, path, file: f, seen, onNavigate }: OpenProps & { file: SiteFile; seen: Seen }) {
  const address = devAddress(site, path);
  return (
    <Facts>
      <Fact label="Size">{formatBytes(f.size)}</Fact>
      {seen && seen !== "failed" && <Fact label="Width and height">{sayCount(seen.width)} × {sayCount(seen.height)} pixels</Fact>}
      {f.changed_at && <Fact label="Last change"><When at={f.changed_at} />{f.before && " or earlier"}{f.changed_by && <>, by <PersonName email={f.changed_by} /></>}</Fact>}
      {address && <Fact label="Address in dev"><span className="wrap-anywhere">{address}</span> <Button type="button" variant="link" className="px-1" aria-label="Copy the address" onClick={() => copyText(`https://${address}`, "The address")}><Copy aria-hidden />Copy</Button></Fact>}
      <Fact label="Used by"><UsedBy site={site.name} path={path} onNavigate={onNavigate} /></Fact>
    </Facts>
  );
}

const devAddress = (site: Site, path: string) => (site.addresses[DEV] && hasAddress(path) ? `${bareAddress(site.addresses[DEV])}${addressPath(path)}` : "");

function UsedBy({ site, path, onNavigate }: { site: string; path: string; onNavigate: Navigate }) {
  const uses = useFileUses(site, path);
  if (uses.isError) return <NotLoaded small what="The pages that use it" onRetry={() => void uses.refetch()} />;
  if (!uses.data) return <Quiet>Looking…</Quiet>;
  const { pages, total } = uses.data;
  if (total === 0) return "No page";
  return (
    <ul>
      {pages.slice(0, 5).map((p) => <li key={p.path}><PageLink to={toFile(site, p.path)} onNavigate={onNavigate}><span className="wrap-anywhere">{p.path}</span></PageLink></li>)}
      {total > 5 && <li><Quiet>and {sayCount(total - 5)} more</Quiet></li>}
    </ul>
  );
}
