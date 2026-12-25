import { useState } from "react";
import { ArrowLeft, Bot, ChevronRight, Undo2 } from "lucide-react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { savePage, useOldPage, usePagesRefresh, usePageVersions, writeOf, type OldPage, type PageText, type PageVersion } from "@/api/portal/hooks/pages";
import { useName } from "@/api/portal/hooks/names";
import type { KnowledgePage } from "@/api/portal/types";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { sayWhen } from "@/lib/values";
import { messageOf } from "../parts/sending";
import { authorOf } from "./words";

const STILL = "The page itself is right.";
const PER_READ = 50;

/** Everything of a page that a version keeps, as one text to compare. */
const wholeText = (p: PageText) => [p.title, p.summary, p.tags?.length ? `Tags: ${p.tags.join(", ")}` : "", p.body].filter(Boolean).join("\n\n");

interface VersionsProps {
  page: KnowledgePage;
  /** The reader may go back to one of them. */
  writes: boolean;
  onClose: () => void;
}

/** What every version of a page changed, and the way back to one (#3336). */
export function Versions(props: VersionsProps) {
  const [at, setAt] = useState<PageVersion | null>(null);
  if (at) return <OneVersion {...props} version={at} onBack={() => setAt(null)} />;
  return <AllVersions {...props} onOpen={setAt} />;
}

function AllVersions({ page, onClose, onOpen }: VersionsProps & { onOpen: (version: PageVersion) => void }) {
  const [offset, setOffset] = useState(0);
  const list = usePageVersions(page.id, offset);
  const versions = list.data?.versions ?? [];
  const total = list.data?.total ?? 0;
  return (
    <Sheet open wide title="Versions" about={page.title} dirty={false} onClose={onClose}>
      {list.isError && <NotLoaded small what="The versions" still={STILL} onRetry={() => void list.refetch()} />}
      {list.isPending && <LoadingRows rows={4} />}
      <ul aria-label="Versions" className="divide-y" aria-busy={list.isPlaceholderData}>{versions.map((v) => <VersionLine key={v.version} version={v} onOpen={() => onOpen(v)} />)}</ul>
      {total === 1 && <p className="text-muted-foreground">This is the first version. When someone changes the page, you can see here what changed, and go back.</p>}
      {total > PER_READ && (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" disabled={offset === 0} onClick={() => setOffset(offset - PER_READ)}>Newer</Button>
          <Button type="button" variant="outline" disabled={offset + versions.length >= total} onClick={() => setOffset(offset + PER_READ)}>Older</Button>
          <span role="status" className="text-muted-foreground">{offset + 1} to {offset + versions.length} of {total}</span>
        </div>
      )}
    </Sheet>
  );
}

function VersionLine({ version: v, onOpen }: { version: PageVersion; onOpen: () => void }) {
  return (
    <li className="flex items-center gap-2 py-2">
      <span className="grid min-w-0 flex-1 gap-0.5">
        <span className="flex flex-wrap items-center gap-1.5 font-medium">Version {v.version}{v.current && <Badge>Now</Badge>}{v.by_agent && <Badge variant="secondary"><Bot aria-hidden />By an assistant</Badge>}</span>
        <Made version={v} />
      </span>
      <Button type="button" variant="outline" aria-label={`Open version ${v.version}`} onClick={onOpen}>Open<ChevronRight aria-hidden /></Button>
    </li>
  );
}

function Made({ version: v }: { version: PageVersion }) {
  const name = useName(v.created_by);
  return <span className="text-muted-foreground wrap-anywhere"><bdi>{authorOf({ updated_by: v.created_by }, name)}</bdi>, {sayWhen(new Date(v.created_at))}{v.change_summary && <>. {v.change_summary}</>}</span>;
}

/** Writes an old version over the one people read now, as a new version. */
function useGoBack(page: KnowledgePage, onDone: () => void) {
  const refresh = usePagesRefresh();
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const go = async (old: OldPage) => {
    setBusy(true);
    setFailure("");
    try {
      const now = await savePage(page.id, page.current_version, { ...writeOf(old), change_summary: `Back to version ${old.version}` });
      onDone();
      await refresh();
      toastWithUndo(
        `People read version ${old.version} again, as version ${now.current_version}`,
        () => savePage(page.id, now.current_version, { ...writeOf(page), change_summary: `Back to version ${page.current_version}` }),
        () => void refresh(),
        `People read version ${page.current_version} again`,
      );
    } catch (error) {
      setFailure(changedSince(error) ? "Somebody changed the page meanwhile. Close this, and look at it again." : messageOf(error));
      setBusy(false);
    }
  };
  return { busy, failure, go: (old: OldPage) => void go(old) };
}

function OneVersion({ page, writes, version, onBack, onClose }: VersionsProps & { version: PageVersion; onBack: () => void }) {
  const old = useOldPage(page.id, version.version);
  const { busy, failure, go } = useGoBack(page, onClose);
  const now = version.version === page.current_version;
  return (
    <Sheet
      open
      wide
      title={`Version ${version.version}`}
      about={<Made version={version} />}
      dirty={false}
      busy={busy}
      onClose={onClose}
      failure={failure && <Note tone="error" title="Nothing was changed.">{failure}</Note>}
      footer={<>
        <Button type="button" variant="outline" disabled={busy} onClick={onBack}><ArrowLeft aria-hidden />All versions</Button>
        {writes && !now && old.data && <Button type="button" busy={busy && "Going back…"} onClick={() => go(old.data)}><Undo2 aria-hidden />Go back to version {version.version}</Button>}
      </>}
    >
      {old.isError && <NotLoaded small what="This version" still={STILL} onRetry={() => void old.refetch()} />}
      {old.isPending && <LoadingRows rows={5} />}
      {old.data && (now
        ? <p>This is the version people read now.</p>
        : <><h3 className="font-semibold">What changed from then to now</h3><CompareText label="What changed from then to now" before={wholeText(old.data)} after={wholeText(page)} /></>)}
    </Sheet>
  );
}
