import { lazy, Suspense, useState, type ReactNode } from "react";
import { ArrowLeft, ArrowRight, Download, FileText, Info, Maximize2 } from "lucide-react";

import { ExpandedView } from "@/components/ui/expanded-view";
import { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { DocActionsContext, type DocAction } from "@/components/renderers/docActions";
import type { Action } from "@/components/ui/action-menu";
import { Badge } from "@/components/ui/badge";
import { Button, IconButton } from "@/components/ui/button";
import { Dialog, DialogContent, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Count, When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { fileKindName } from "@/lib/fileKindName";
import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { PrintedRows, printsRows } from "./PrintedRows";
import { SharedContent, writtenAs } from "./SharedContent";
import { HeaderEnd, SharedNotes, SharedTitle, useFold } from "./SharedHeader";
import { cut, kindOf, useLinkEnd, type SharedFile, type SharedPage } from "./shared";

// Offers an HTML or JSX asset as one file that opens without a network
// (#2530), and every other kind as it is stored.
const DownloadButton = lazy(() => import("@/components/StandaloneDownload").then((m) => ({ default: m.DownloadButton })));

const ENDED = "The link has ended, so the file can no longer be downloaded.";

function FileDownload({ file, name, over, icon }: { file: SharedFile; name: string; over: boolean; icon?: boolean }) {
  if (over) {
    return icon
      ? <IconButton label="Download" variant="outline" reason={ENDED}><Download aria-hidden /></IconButton>
      : <Button type="button" variant="outline" reason={ENDED}><Download aria-hidden />Download</Button>;
  }
  return (
    <Suspense fallback={null}>
      <DownloadButton contentUrl={file.url} name={name} contentType={file.contentType} variant="outline" icon={icon} />
    </Suspense>
  );
}

/** What the page's buttons and its menu on a phone act on. */
interface Reading {
  over: boolean;
  source: boolean;
  showSource: (on: boolean) => void;
  showAbout: () => void;
  expand: () => void;
}

/** The page of one asset (#3529), and of one item of a collection (#3530). */
export function SharedAsset({ page }: { page: SharedPage }) {
  const file = page.file!;
  const phone = useIsMobile();
  const end = useLinkEnd(page.until);
  const view = useExpandedView();
  const [about, setAbout] = useState(false);
  const [source, setSource] = useState(false);
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  const [document, setDocument] = useState<DocAction[]>([]);
  const reading: Reading = { over: end.over, source, showSource: setSource, showAbout: () => setAbout(true), expand: view.expand };
  return (
    <DocActionsContext.Provider value={phone ? setDocument : null}>
      <HeaderEnd page={page} over={end.over} actions={menuOf(page, reading, document)} />
      <Place page={page}>
        <SharedTitle page={page} end={end} facts={facts(page)}>
          {!phone && <Buttons page={page} reading={reading} slotRef={setSlot} />}
        </SharedTitle>
        <SharedNotes page={page} end={end} />
        <section aria-label="Content" className={cn("flex min-h-[max(26rem,64vh)] min-w-0 flex-1 flex-col overflow-hidden rounded-lg border bg-card max-md:min-h-[max(24rem,58vh)] print:min-h-0 print:overflow-visible print:border-0", printsRows(file, page.name) && "print:hidden")}>
          <Strip page={page} reading={reading} phone={phone} />
          <ExpandedView expanded={view.expanded} title={page.name} onClose={view.close}>
            <SharedContent file={file} name={page.name} source={source} controlsSlot={slot} noDownload />
          </ExpandedView>
        </section>
        <PrintedRows file={file} name={page.name} />
      </Place>
      {about && <About page={page} onClose={() => setAbout(false)} />}
    </DocActionsContext.Provider>
  );
}

/** What a phone has behind its one menu. */
function menuOf(page: SharedPage, { over, source, showSource, showAbout }: Reading, document: DocAction[]): Action[] {
  return [
    // Exporting reads the file again, which an ended link does not allow.
    ...document.map((a) => (over && a.id === "export-pdf" ? { ...a, reason: ENDED } : a)),
    ...(writtenAs(page.file!, page.name) && !source ? [{ id: "source", label: "Show the text behind it", icon: FileText, onSelect: () => showSource(true) }] : []),
    { id: "about", label: "About", icon: Info, onSelect: showAbout },
  ];
}

const FullScreen = ({ onClick }: { onClick: () => void }) => <IconButton label="Full screen" variant="outline" onClick={onClick}><Maximize2 aria-hidden /></IconButton>;

function Buttons({ page, reading, slotRef }: { page: SharedPage; reading: Reading; /** Where Present and Export PDF go. */ slotRef: (el: HTMLElement | null) => void }) {
  return (
    <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 print:hidden">
      <div ref={slotRef} className={reading.over ? "hidden" : "contents"} />
      <FileDownload file={page.file!} name={page.name} over={reading.over} />
      <Button type="button" variant="outline" onClick={reading.showAbout}><Info aria-hidden />About</Button>
      <FullScreen onClick={reading.expand} />
    </div>
  );
}

/** Over the content: what kind of file it is, and the text it is made from. */
function Strip({ page, reading, phone }: { page: SharedPage; reading: Reading; phone: boolean }) {
  const file = page.file!;
  const written = writtenAs(file, page.name);
  if (!phone && !written) return null;
  const back = written === "page" ? "Show the page" : "Show the picture";
  return (
    <div className="flex items-center gap-2 border-b px-3 py-1.5 print:hidden">
      <span className="min-w-0 flex-1 text-muted-foreground">{kindOf(file.contentType, page.name, file.content)}, {formatBytes(file.sizeBytes)}</span>
      {written && (!phone || reading.source) && <Button type="button" variant="link" onClick={() => reading.showSource(!reading.source)}>{reading.source ? back : "Show the text behind it"}</Button>}
      {phone && <><span className="flex shrink-0"><FileDownload file={file} name={page.name} over={reading.over} icon /></span><FullScreen onClick={reading.expand} /></>}
    </div>
  );
}

function facts(page: SharedPage): ReactNode[] {
  return [
    page.item?.section && <span key="section">In {cut(page.item.section, 60)}</span>,
    page.sharedBy && <span key="who">Shared by {page.sharedBy}</span>,
  ];
}

/** The page itself. An item of a collection has the way back and to its neighbors. */
function Place({ page, children }: { page: SharedPage; children: ReactNode }) {
  const phone = useIsMobile();
  const { item } = page;
  const turn = item && item.count > 1 && (
    <nav aria-label="Items" className="flex shrink-0 items-center justify-between gap-2">
      <Step to={item.previous}><ArrowLeft aria-hidden />Previous</Step>
      <span className="text-muted-foreground tabular-nums"><Count n={item.position} /> of <Count n={item.count} /></span>
      <Step to={item.next}>Next<ArrowRight aria-hidden /></Step>
    </nav>
  );
  return (
    <>
      <div className="flex min-w-0 flex-1 flex-col gap-3 px-5 pt-3.5 pb-1 max-md:px-3 max-md:pt-2.5 print:p-0">
        {item && (
          <div className="flex min-w-0 items-center justify-between gap-3 print:hidden">
            <Button asChild variant="link" className="min-w-0 shrink px-0"><a href={item.back}><ArrowLeft aria-hidden /><span className="truncate">{cut(item.backTo, 60)}</span></a></Button>
            {!phone && turn}
          </div>
        )}
        {children}
      </div>
      {phone && turn && <div className="sticky bottom-0 z-10 border-t bg-card px-3 py-2 print:hidden">{turn}</div>}
    </>
  );
}

function Step({ to, children }: { to?: string; children: ReactNode }) {
  if (!to) return <Button type="button" variant="outline" disabled>{children}</Button>;
  return <Button asChild variant="outline"><a href={to}>{children}</a></Button>;
}

function About({ page, onClose }: { page: SharedPage; onClose: () => void }) {
  const file = page.file!;
  const kind = kindOf(file.contentType, page.name, file.content);
  const description = useFold(page.description ?? "", 300);
  const rows: [string, ReactNode][] = [
    ["Name", page.name],
    ...(page.sharedBy ? [["Shared by", page.sharedBy] as [string, ReactNode]] : []),
    ["Kind", `${fileKindName({ contentType: file.contentType, fileName: page.name, content: file.content })}, ${formatBytes(file.sizeBytes)}`],
    ...(file.version ? [["Version", file.version] as [string, ReactNode]] : []),
    ["Made", <When key="made" at={page.made} />],
    ["Changed", <When key="changed" at={page.changed} />],
    ...(file.tags?.length ? [["Tags", <span key="tags" className="flex flex-wrap gap-1">{file.tags.map((t) => <Badge key={t} variant="outline" className="shrink wrap-anywhere whitespace-normal">{t}</Badge>)}</span>] as [string, ReactNode]] : []),
    ["Description", page.description
      ? <><span className="whitespace-pre-wrap">{description.shown}</span>{description.toggle("Show all of it")}</>
      : <span key="none" className="text-muted-foreground">None</span>],
  ];
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent aria-describedby={undefined}>
        <DialogHeader><DialogTitle>About this {/^[A-Z][a-z]/.test(kind) ? kind.charAt(0).toLowerCase() + kind.slice(1) : kind}</DialogTitle></DialogHeader>
        <dl className="grid grid-cols-[6.25rem_minmax(0,1fr)] gap-x-4 gap-y-2.5 wrap-anywhere">
          {rows.map(([label, value]) => <div key={label} className="contents"><dt className="text-muted-foreground">{label}</dt><dd>{value}</dd></div>)}
        </dl>
        <div className="flex justify-end"><Button type="button" variant="outline" autoFocus onClick={onClose}>Close</Button></div>
      </DialogContent>
    </Dialog>
  );
}
