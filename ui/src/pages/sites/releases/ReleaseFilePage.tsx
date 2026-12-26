import { lazy, Suspense, useState, type ReactNode } from "react";
import { Download, Lock, Search } from "lucide-react";

import { useFileRow } from "@/api/sites/files";
import { readSiteFile, releaseFileAddress, useFileIn, useGoneFile, useReleaseChanges, useReleaseFacts } from "@/api/sites/releases";
import type { Site } from "@/api/sites/site";
import { AuthImg } from "@/components/AuthImg";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { saveDownload, useDownload } from "@/components/download/useDownload";
import { PageHeader } from "@/components/patterns/PageHeader";
import { TEXT_INLINE_LIMIT } from "@/components/renderers/registry";
import { Button } from "@/components/ui/button";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { canDraw } from "@/lib/file";
import { EMPTY_LIST } from "@/lib/list";
import { sayCount } from "@/lib/values";
import { baseOf, folderOf, isTextFile, kindOf } from "../files/kinds";
import { PersonName } from "../frame/SiteHead";
import { WithSite } from "../frame/WithSite";
import { PageLink } from "../parts";
import { lineOf, toFile, toRelease, toSite, type Navigate } from "../words";
import { FileChangeSheet } from "./FileChangeSheet";
import { toFileIn } from "./Problems";

const SourceEditor = lazy(() => import("@/components/SourceEditor").then((m) => ({ default: m.SourceEditor })));

interface ReleaseFileProps {
  site: string;
  number: number;
  path: string;
  location: string;
  onNavigate: Navigate;
}

/** A file as it was in one release (#3392). It is only read here. */
export function ReleaseFilePage({ site: name, ...props }: ReleaseFileProps) {
  return <WithSite name={name} location={props.location} onNavigate={props.onNavigate}>{(site) => <Shown key={`${props.number}/${props.path}`} {...props} site={site} />}</WithSite>;
}

type ShownProps = Omit<ReleaseFileProps, "site"> & { site: Site };
const statusOf = (e: unknown) => (e as { status?: number } | null)?.status;

function Shown(props: ShownProps) {
  const { site, number, path, location } = props;
  const file = useFileIn(site.name, number, path, isTextFile, TEXT_INLINE_LIMIT);
  const download = useDownload();
  const [marked] = useState(() => (lineOf(location) ? [lineOf(location)] : undefined));
  const save = () => void download.run(baseOf(path), saveDownload((signal) => readSiteFile(site.name, number, path, signal), baseOf(path)));
  const button = (words: string) => <Button type="button" variant="outline" onClick={save}><Download aria-hidden />{words}</Button>;
  if (file.isError) {
    if (statusOf(file.error) === 403) return <Frame {...props}><Say icon={Lock} title="You do not have access to release files">Release files are available to people who can manage this site. Contact <PersonName email={site.owner_email} /> for access.</Say></Frame>;
    if (statusOf(file.error) === 404 || statusOf(file.error) === 422) return <Gone {...props} />;
    return <Frame {...props}><NotLoaded what="The file" onRetry={() => void file.refetch()} /></Frame>;
  }
  if (!file.data) return <Frame {...props}><Loading label="Opening the file"><LoadingRows rows={8} /></Loading></Frame>;
  return (
    <Frame {...props} about={<About {...props} />} actions={<><Change {...props} />{button("Download")}</>}>
      {file.data.text === undefined
        ? <Seen {...props} text={isTextFile(path, file.data.type)} download={button("Download")} />
        : (
          <div className="grid h-[calc(100dvh-14rem)] min-h-100 overflow-hidden rounded-md border bg-card">
            <Suspense fallback={<div className="p-4"><Loading label="Opening the file" /></div>}>
              <SourceEditor fill readOnly content={file.data.text} contentType={file.data.type} fileName={baseOf(path)} onChange={() => undefined} markedLines={marked} />
            </Suspense>
          </div>
        )}
      <DownloadStatus download={download} />
    </Frame>
  );
}

function Frame({ site, number, path, about, actions, onNavigate, children }: Pick<ShownProps, "site" | "number" | "path" | "onNavigate"> & { about?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <PageHeader crumbs={[{ label: site.name, onOpen: () => onNavigate(toSite(site.name)) }, { label: "Releases", onOpen: () => onNavigate(toSite(site.name, "/releases")) }, { label: `Release ${sayCount(number)}`, onOpen: () => onNavigate(toRelease(site.name, number)) }]} title={baseOf(path)} subtitle={about} actions={actions} />
      {children}
    </div>
  );
}

function About({ site, number, path, onNavigate }: ShownProps) {
  const now = useFileRow(site.name, path).data;
  const folder = folderOf(path).slice(0, -1);
  return (
    <>
      {kindOf(path).word}{folder && ` in the folder ${folder}`}, version from release {sayCount(number)}. Read-only.{" "}
      {now && (now.file ? <PageLink to={toFile(site.name, path)} onNavigate={onNavigate}>Open file in dev</PageLink> : "This file is no longer in dev.")}
    </>
  );
}

/** What this release changed in the file. Nothing where it left the file alone. */
function Change({ site, number, path, onNavigate }: ShownProps) {
  const [open, setOpen] = useState(false);
  const facts = useReleaseFacts(site.name, number, EMPTY_LIST).data;
  const base = facts && (facts.base || number - 1);
  const changes = useReleaseChanges(site.name, number, base, { q: path, change: "" }, Boolean(base));
  const file = changes.data?.pages[0]?.items.find((f) => f.path === path);
  if (!base || !file) return null;
  return (
    <>
      <Button type="button" variant="outline" onClick={() => setOpen(true)}>Show changes</Button>
      {open && <FileChangeSheet site={site.name} file={file} from={base} to={number} onClose={() => setOpen(false)} onNavigate={onNavigate} />}
    </>
  );
}

/** A picture, or why the file is not shown. */
function Seen({ site, number, path, text, download }: ShownProps & { text: boolean; download: ReactNode }) {
  const [failed, setFailed] = useState(false);
  if (canDraw(path) && !failed) {
    return <div className="grid place-items-center rounded-md border bg-muted p-4"><AuthImg src={releaseFileAddress(site.name, number, path)} alt={baseOf(path)} className="max-h-[60dvh] max-w-full object-contain" onError={() => setFailed(true)} onLoadFailed={() => setFailed(true)} /></div>;
  }
  return <Say icon={kindOf(path).icon} title={text ? "This file is too large to show here" : "This file cannot be shown here"} actions={download}>Download the file to open it on your computer.</Say>;
}

/** Where a file was last, when a release does not have it. */
function Gone(props: ShownProps) {
  const { site, number, path, onNavigate } = props;
  const { data, isError, refetch } = useGoneFile(site.name, number, path, true);
  if (isError) return <Frame {...props}><NotLoaded what="The file" onRetry={() => void refetch()} /></Frame>;
  if (!data) return <Frame {...props}><Loading label="Searching for the file"><LoadingRows rows={3} /></Loading></Frame>;
  const last = data.last_in;
  const open = last > 0 && <Button type="button" onClick={() => onNavigate(toFileIn(site.name, last, path))}>Open in release {sayCount(last)}</Button>;
  return (
    <Frame {...props}>
      <Say icon={Search} title={`This file is not in release ${sayCount(number)}`} actions={open || <Button type="button" onClick={() => onNavigate(toRelease(site.name, number))}>Go to release</Button>}>
        <span className="wrap-anywhere">{path}</span> {last === 0 ? "is not in any available release." : last > number ? `was added in a later release. Release ${sayCount(last)} is the latest release that contains it.` : <>{data.deleted_in ? <>was deleted in release {sayCount(data.deleted_in)}{data.deleted_by && <> by <PersonName email={data.deleted_by} /></>}. </> : ""}Release {sayCount(last)} is the latest release that contains it.</>}
      </Say>
    </Frame>
  );
}
