import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { Columns2, Download, Undo2 } from "lucide-react";

import type { FileApprovalState } from "@/api/portal/hooks/approvals";
import type { FileVersion, StoredFile } from "@/api/portal/hooks/fileVersions";
import type { AssetVersion } from "@/api/portal/types";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { byAddress, FindVersion, GoBackQuestion, madeBy, useVersionDownload, VersionMade, VersionPicture, VersionTags, type GoBack, type WhoMade } from "@/components/ui/versions";
import { completeVersion, findVersions, newestFirst, pairToCompare, versionBefore, whyIncomplete, type ComparePair, type VersionMarks } from "@/lib/documentVersions";
import { formatBytes } from "@/lib/format";
import { toast } from "@/lib/toast";
import { FileApproval } from "./FileApproval";
import { VersionCompareDialog } from "./VersionCompareDialog";
import { VersionViewDialog } from "./VersionViewDialog";

/** CompareTarget is the asset, or the file, whose versions can be opened and compared (#2600). */
export interface CompareTarget {
  /** Left out for an asset. */
  kind?: StoredFile["kind"];
  assetId: string;
  assetName: string;
  contentType: string;
}

type Versioned = FileVersion & Partial<Pick<AssetVersion, "id">>;

export interface VersionHistoryPanelProps {
  versions: Versioned[];
  currentVersion: number;
  isLoading: boolean;
  /** Turns on opening, comparing and downloading versions; left out, the list only tells. */
  compare?: CompareTarget;
  /** The version visitors are shown (#2510), marked for the owner and editors; left out for a reader. */
  publishedVersion?: number;
  /** Where each version an automation asked to have approved stands (#2439), by its number. */
  approvals?: Map<number, FileApprovalState>;
  onNavigate?: (path: string) => void;
  /** The versions could not be read. */
  failed?: boolean;
  onRetry?: () => void;
  /** Who made a version, where the page knows more than an address. */
  whoOf?: WhoMade;
  /** Makes an earlier version the current one. Left out for someone who cannot. */
  goBack?: GoBack;
  /** Beside the title: another thing to do with the versions. */
  action?: ReactNode;
  /** Shows a version in the page itself, where there is one. Without it, a window does. */
  onView?: (version: number) => void;
}

/** Up to here a list is read at a glance. */
const FEW = 10;
const STEP = 50;

/** Every version of an asset, newest first: who made it, when, and what they said about it. */
export function VersionHistoryPanel(props: VersionHistoryPanelProps) {
  const { versions, isLoading, failed, onRetry } = props;
  const id = useId();
  const heading = useRef<HTMLHeadingElement>(null);
  if (!isLoading && !failed) return versions.length > 0 ? <Loaded {...props} id={id} heading={heading} /> : null;
  return (
    <Frame id={id} heading={heading}>
      {isLoading ? <LoadingRows rows={4} /> : <NotLoaded what="The versions" still={`The ${props.compare?.kind === "resource" ? "file" : "asset"} itself is not affected.`} onRetry={onRetry} small />}
    </Frame>
  );
}

interface FrameProps {
  id: string;
  heading: React.RefObject<HTMLHeadingElement | null>;
  count?: number;
  action?: ReactNode;
  children: ReactNode;
}

function Frame({ id, heading, count, action, children }: FrameProps) {
  return (
    <div role="group" aria-labelledby={id} className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <div className="flex flex-wrap items-center gap-3">
        <h3 ref={heading} id={id} tabIndex={-1} className="text-base font-semibold outline-none">Versions{count !== undefined && <span className="font-normal text-muted-foreground"> {count}</span>}</h3>
        {action}
      </div>
      {children}
    </div>
  );
}

/** Which windows are open. What changed opens over the version it was asked from, and closing it goes back there. */
interface Windows {
  viewed: number | null;
  pair: ComparePair | null;
  asked: number | null;
}
const CLOSED: Windows = { viewed: null, pair: null, asked: null };

/** The versions that match what is typed, a part of them at a time. */
function useFound(versions: Versioned[], whoOf: WhoMade, marks: VersionMarks) {
  const [typed, setTyped] = useState("");
  const [shown, setShown] = useState(FEW);
  const list = useRef<HTMLUListElement>(null);
  const found = findVersions(versions, typed, (v) => madeBy(v, whoOf), marks);
  const more = () => {
    setShown(shown + STEP);
    // The button moves on, so the cursor goes to the first of the new ones.
    setTimeout(() => list.current?.children[shown]?.querySelector<HTMLElement>("[data-open]")?.focus());
  };
  const look = (next: string) => {
    setTyped(next);
    setShown(FEW);
  };
  return { typed, look, list, more, rows: found.slice(0, shown), left: Math.max(0, found.length - shown), none: found.length === 0 };
}

const CompareButton = ({ pair, onOpen }: { pair?: ComparePair | null; onOpen: (pair: ComparePair) => void }) =>
  pair ? <Button type="button" variant="outline" onClick={() => onOpen(pair)}><Columns2 aria-hidden />Compare</Button> : null;

/** "Show 50 more (240 remaining)", or only the last ones. */
const sayMore = (left: number) => `Show ${Math.min(STEP, left)} more${left > STEP ? ` (${left} remaining)` : ""}`;

function Loaded(props: VersionHistoryPanelProps & Pick<FrameProps, "id" | "heading">) {
  const { currentVersion, publishedVersion, compare, approvals, onNavigate, whoOf = byAddress, goBack, onView, action, id, heading } = props;
  const versions = newestFirst(props.versions);
  const marks: VersionMarks = { current: currentVersion, published: publishedVersion };
  const file: StoredFile | undefined = compare && { kind: compare.kind ?? "asset", id: compare.assetId, name: compare.assetName };
  const download = useVersionDownload(file);
  const [windows, setWindows] = useState(CLOSED);
  const find = useFound(versions, whoOf, marks);
  const open = (next: Partial<Windows>) => setWindows((now) => ({ ...now, ...next }));
  const both = compare && pairToCompare(versions, currentVersion);

  return (
    <Frame id={id} heading={heading} count={versions.length} action={<><CompareButton pair={both} onOpen={(pair) => open({ pair })} />{action}</>}>
      {versions.length > FEW && <FindVersion by="person, date or words" value={find.typed} none={find.none} onChange={find.look} />}
      {versions.length === 1 && <p className="text-muted-foreground">No earlier versions. Previous versions are kept here each time someone saves.</p>}
      <ul ref={find.list} className="grid grid-cols-[minmax(0,1fr)] divide-y empty:hidden">
        {find.rows.map((v) => (
          <Row key={v.id ?? v.version} version={v} marks={marks} whoOf={whoOf} menu={compare && v.version !== currentVersion && menuOf({ version: v, versions, current: currentVersion, open, onDownload: download.get, goBack })}>
            <FileApproval state={approvals?.get(v.version)} onNavigate={onNavigate} />
            {compare && <RowActions version={v} before={versionBefore(versions, v.version)} open={open} onView={onView} />}
          </Row>
        ))}
      </ul>
      {find.left > 0 && <div><Button type="button" variant="outline" onClick={find.more}>{sayMore(find.left)}</Button></div>}
      {download.status}
      {compare && file && <OpenWindows {...props} compare={compare} file={file} whoOf={whoOf} windows={windows} open={open} />}
    </Frame>
  );
}

interface MenuOf {
  version: Versioned;
  versions: Versioned[];
  current: number;
  open: (next: Partial<Windows>) => void;
  onDownload: (version: number) => void;
  goBack?: GoBack;
}

function menuOf({ version: v, versions, current, open, onDownload, goBack }: MenuOf): Action[][] {
  const now = versions.find((x) => x.version === current);
  let reason: string | undefined;
  if (!completeVersion(v)) reason = "This version is incomplete";
  else if (!now || !completeVersion(now)) reason = "The current version is incomplete";
  const groups: Action[][] = [[
    { id: "compare", label: "Compare with current", icon: Columns2, reason, onSelect: () => open({ pair: { from: v.version, to: current } }) },
    { id: "download", label: "Download", icon: Download, onSelect: () => onDownload(v.version) },
  ]];
  if (goBack) {
    groups.push([{ id: "back", label: "Restore this version", icon: Undo2, hint: completeVersion(v) ? "Other versions are kept" : "This version is incomplete", onSelect: () => open({ asked: v.version }) }]);
  }
  return groups;
}

function Row({ version: v, marks, whoOf, menu, children }: { version: Versioned; marks: VersionMarks; whoOf: WhoMade; menu?: Action[][] | false; children: ReactNode }) {
  return (
    <li className="flex min-w-0 gap-2.5 py-3">
      <VersionPicture version={v} whoOf={whoOf} />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1"><b className="font-semibold">Version {v.version}</b><VersionTags version={v} marks={marks} /></div>
        <Summary text={v.change_summary} version={v.version} />
        <VersionMade version={v} whoOf={whoOf}> · <span className="whitespace-nowrap">{formatBytes(v.size_bytes)}</span></VersionMade>
        {!completeVersion(v) && <p data-testid={`version-incomplete-${v.version}`} className="text-muted-foreground">{whyIncomplete(v)}. The version is incomplete. It can be opened but not compared.</p>}
        {children}
      </div>
      {menu && <ActionMenu label={`More actions for version ${v.version}`} groups={menu} />}
    </li>
  );
}

const LONG = 140;
const START = 120;

function Summary({ text, version }: { text?: string; version: number }) {
  const [all, setAll] = useState(false);
  const words = useRef<HTMLParagraphElement>(null);
  if (!text) return <p className="text-muted-foreground">No description</p>;
  const cut = !all && text.length >= LONG;
  const showAll = () => {
    setAll(true);
    words.current?.focus();
  };
  return (
    <p ref={words} tabIndex={-1} className="wrap-anywhere outline-none">
      {cut ? `${text.slice(0, START).trimEnd()}… ` : text}
      {cut && <Button type="button" variant="link" className="h-auto px-0 align-baseline max-md:h-11 max-md:px-1" aria-label={`Show all of the note of version ${version}`} onClick={showAll}>Show all</Button>}
    </p>
  );
}

function RowActions({ version: v, before, open, onView }: { version: Versioned; before?: Versioned; open: MenuOf["open"]; onView?: (version: number) => void }) {
  const n = v.version;
  return (
    <div className="mt-1 -ml-1 flex flex-wrap items-center gap-x-3">
      {before && completeVersion(v) && <Button type="button" variant="link" className="px-1" aria-label={`Changes in version ${n}`} onClick={() => open({ pair: { from: before.version, to: n } })}>Changes</Button>}
      {n === 1 && <span className="px-1 text-muted-foreground">The first version</span>}
      <Button type="button" variant="link" className="px-1" data-open aria-label={`Open version ${n}`} onClick={() => (onView ? onView(n) : open({ viewed: n }))}>Open</Button>
    </div>
  );
}

interface OpenWindowsProps extends VersionHistoryPanelProps {
  compare: CompareTarget;
  file: StoredFile;
  whoOf: WhoMade;
  windows: Windows;
  open: MenuOf["open"];
  heading: FrameProps["heading"];
}

function OpenWindows({ versions, currentVersion, publishedVersion, compare, file, whoOf, goBack, windows: { viewed, pair, asked }, open, heading }: OpenWindowsProps) {
  const toHeading = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(toHeading.current), []);
  const find = (n: number | null) => versions.find((v) => v.version === n);
  const view = find(viewed);
  const back = find(asked);
  const ask = goBack && ((version: number) => open({ asked: version }));
  const changed = (version: number) => {
    const before = versionBefore(versions, version);
    if (before) open({ pair: { from: before.version, to: version } });
  };
  const done = () => {
    open(CLOSED);
    toast({ text: `Version ${asked} restored`, undo: () => void goBack?.run(currentVersion, "").then(() => toast({ text: "Undone" }), () => toast({ text: "The change could not be undone. Restore the version from the list." })) });
    // The windows give the cursor back to the row they were opened from. The
    // new version may have moved that row out of the list.
    toHeading.current = setTimeout(() => { if (document.activeElement === document.body) heading.current?.focus(); }, 100);
  };
  return (
    <>
      {view && <VersionViewDialog file={file} version={view} versions={versions} currentVersion={currentVersion} publishedVersion={publishedVersion} whoOf={whoOf} onCompare={changed} onGoBack={ask} onClose={() => open({ viewed: null })} />}
      {pair && <VersionCompareDialog file={file} contentType={compare.contentType} versions={versions} currentVersion={currentVersion} pair={pair} whoOf={whoOf} onGoBack={ask} onClose={() => open({ pair: null })} />}
      {back && goBack && <GoBackQuestion version={back} next={Math.max(...versions.map((v) => v.version)) + 1} published={publishedVersion} goBack={goBack} onClose={() => open({ asked: null })} onDone={done} />}
    </>
  );
}
