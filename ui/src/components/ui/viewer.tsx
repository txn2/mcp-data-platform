import * as React from "react";
import { Download, FileQuestion, FileX2, Inbox, TriangleAlert, type LucideIcon } from "lucide-react";

import { formatBytes } from "@/lib/format";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import { Loading, Say, SupportDetails } from "./say";

/** What the place a file is shown in already gives it. */
export interface ViewerPlace {
  /** The viewer takes all the height it is given, as in a window. In a page it is as high as its content, to a limit. */
  fill?: boolean;
  /**
   * Who offers the download. "place": the page or window has it, so the viewer
   * does not repeat it. "viewer": the viewer always has it. Left out, only the
   * viewers that always had one do.
   */
  download?: "place" | "viewer";
  file?: { url: string; name?: string };
}

const Place = React.createContext<ViewerPlace>({});

export const useViewerPlace = (): ViewerPlace => React.useContext(Place);

/** Says where a file is shown. What the place around it said still holds. */
export function ViewerIn({ children, ...place }: ViewerPlace & { children: React.ReactNode }) {
  const around = useViewerPlace();
  const { fill = around.fill, download = around.download, file = around.file } = place;
  const value = React.useMemo(() => ({ fill, download, file }), [fill, download, file]);
  return <Place.Provider value={value}>{children}</Place.Provider>;
}

/** The file itself, as it is stored. */
export function DownloadLink({ url, name, short = false, className }: { url: string; name?: string; /** Only the picture, on a phone. */ short?: boolean; className?: string }) {
  return (
    <Button asChild variant="outline" className={cn("max-md:min-w-11", className)}>
      <a href={url} download={name ?? true}>
        <Download aria-hidden />
        <span className={cn(short && "max-md:sr-only")}>Download</span>
      </a>
    </Button>
  );
}

/** The viewer's own download, where the place does not have one. */
function useDownload(own: React.ReactNode) {
  const { download, file } = useViewerPlace();
  if (download === "place") return null;
  if (own) return own;
  return download === "viewer" && file ? <DownloadLink url={file.url} name={file.name} short /> : null;
}

/** About as high as a page can give, so that the page itself still moves. */
export const IN_A_PAGE = "max-h-[min(70vh,40rem)]";

/** The same for a table where the page is as long as its file: its headings stay in view only in a box that moves (#3635). */
export const LOW_IN_A_LONG_PAGE = "in-data-[grows=true]:max-h-[min(70vh,40rem)]";

export interface ViewerFrameProps {
  /** The file's name, or what it is when it has none. */
  name: string;
  /** What to know before reading it. */
  note?: React.ReactNode;
  tools?: React.ReactNode;
  /** The viewer's own download, for one that always had it. */
  download?: React.ReactNode;
  /** Under the content: the sheets of a workbook. */
  tabs?: React.ReactNode;
  /** The last line: how much there is, and where the reader is in it. */
  foot?: React.ReactNode;
  /** The content moves inside itself, so the frame does not. */
  still?: boolean;
  bodyRef?: React.Ref<HTMLDivElement>;
  bodyClass?: string;
  bodyProps?: React.HTMLAttributes<HTMLDivElement>;
  testId?: string;
  children: React.ReactNode;
}

const BAR = "flex min-w-0 shrink-0 flex-wrap items-center gap-x-2 gap-y-1.5 px-3";

/**
 * The one frame every kind of file is read in: one row of tools, the content,
 * which is the only part that moves, and one line that says how much there is.
 */
export function ViewerFrame({ name, note, tools, download, tabs, foot, still = false, bodyRef, bodyClass, bodyProps, testId, children }: ViewerFrameProps) {
  const { fill } = useViewerPlace();
  const mine = useDownload(download);
  return (
    <div role="group" aria-label={name} data-slot="viewer" data-testid={testId} data-feedback-anchorable className={cn("flex w-full min-w-0 flex-col bg-card text-foreground", fill ? "h-full min-h-0 flex-1" : "overflow-hidden rounded-lg border")}>
      {note && <div className="grid shrink-0 gap-2 px-3 pt-3">{note}</div>}
      {(tools || mine) && (
        <div className={cn(BAR, "border-b py-2")}>
          <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1.5">{tools}</div>
          {mine}
        </div>
      )}
      <div
        ref={bodyRef}
        data-slot="viewer-body"
        {...(!still && { role: "group", "aria-label": `${name}, content`, tabIndex: 0 })}
        {...bodyProps}
        className={cn("relative min-w-0 outline-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring", !still && "overflow-auto", fill ? "min-h-0 flex-1" : IN_A_PAGE, bodyClass)}
      >
        {children}
      </div>
      {tabs}
      {foot && <div className={cn(BAR, "min-h-control justify-between border-t py-1 text-xs text-muted-foreground")}>{foot}</div>}
    </div>
  );
}

/** One thing said in place of the content. */
export function ViewerSays({ icon = TriangleAlert, title, children, actions, details, error = false, testId }: {
  icon?: LucideIcon;
  title: string;
  children?: React.ReactNode;
  actions?: React.ReactNode;
  /** What the program said, for someone who can use it. */
  details?: string;
  error?: boolean;
  testId?: string;
}) {
  return (
    <div data-testid={testId} data-feedback-anchorable className="flex min-h-40 justify-center px-4">
      <Say icon={icon} title={title} error={error} actions={actions} more={details && <SupportDetails text={details} />}>{children}</Say>
    </div>
  );
}

/** While the viewer, or the file, is on its way. */
export const ViewerOpening = () => <Loading label="Loading the file" className="px-4" />;

/** A file, or a part of one, that has nothing in it. */
export function ViewerEmpty({ title = "This file is empty", children = "Add content to see it here.", testId }: { title?: string; children?: React.ReactNode; testId?: string }) {
  return <ViewerSays icon={Inbox} title={title} testId={testId}>{children}</ViewerSays>;
}

/** The download as the way out, when the viewer cannot show the file. */
function useWayOut(actions?: React.ReactNode, always = true) {
  const { download, file } = useViewerPlace();
  const link = always && download !== "place" && file && <DownloadLink url={file.url} name={file.name} />;
  return actions || link ? <>{actions}{link}</> : undefined;
}

/** A kind of file there is no viewer for. */
export function NoPreview({ kind, size, actions }: { kind: string; size?: number; actions?: React.ReactNode }) {
  const way = useWayOut(actions, !actions);
  return (
    <ViewerSays icon={FileQuestion} title="No preview available for this file type" actions={way}>
      {kind}{size ? `, ${formatBytes(size)}` : ""}. Download the file to open it.
    </ViewerSays>
  );
}

/** A file past what its viewer can show. */
export function TooLargeToShow({ size, limit, actions }: { size: number; limit: number; actions?: React.ReactNode }) {
  const way = useWayOut(actions, !actions);
  return (
    <ViewerSays title="Too large to show here" actions={way}>
      This file is {formatBytes(size)}. Up to {formatBytes(limit)} can be shown in the preview. Download the file to open it.
    </ViewerSays>
  );
}

/** The file did not arrive, or is gone. */
export function FileNotLoaded({ gone = false, details, onRetry, actions }: { gone?: boolean; details?: string; onRetry?: () => void; actions?: React.ReactNode }) {
  const way = useWayOut(actions, !gone && !actions);
  if (gone) return <ViewerSays error icon={FileX2} title="File not found" details={details}>The file may have been deleted or replaced by another version.</ViewerSays>;
  return (
    <ViewerSays error title="This file could not be loaded" details={details} actions={<>{onRetry && <Button type="button" onClick={onRetry}>Try again</Button>}{way}</>}>
      Check your connection and try again.
    </ViewerSays>
  );
}

/** "Page 2 of 12" and the like, kept from changing its width as it counts. */
export function Counted({ children, testId }: { children: React.ReactNode; testId?: string }) {
  return <span data-testid={testId} className="shrink-0 text-muted-foreground tabular-nums">{children}</span>;
}
