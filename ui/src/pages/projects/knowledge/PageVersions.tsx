import { useState } from "react";
import { ArrowLeft, Bot, ChevronRight, Undo2 } from "lucide-react";

import { changedSince, toastWithUndo } from "@/api/changes";
import { savePage, useChangePages, usePagesRefresh, usePageVersion, usePageVersions, type OldPage, type OwnPage, type PageVersion } from "@/api/portal/hooks/projectPages";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { LoadingRows, Note, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { sayWhen } from "@/lib/values";
import { PersonName } from "../parts";

const asText = (p: Pick<OldPage, "title" | "summary" | "body">) => [p.title, p.summary, p.body].filter(Boolean).join("\n\n");
const writeOf = (p: Pick<OldPage, "title" | "summary" | "body" | "tags">) => ({ title: p.title, summary: p.summary ?? "", body: p.body, tags: p.tags ?? [] });

/** Every version of a page: what changed in each, and the way back to it. */
export function PageVersions({ project, page, write, onClose }: { project: string; page: OwnPage; write: boolean; onClose: () => void }) {
  const [at, setAt] = useState<number | null>(null);
  const [offset, setOffset] = useState(0);
  const list = usePageVersions(project, page.id, offset);
  const versions = list.data?.versions ?? [];
  const total = list.data?.total ?? 0;
  if (at !== null) return <OneVersion project={project} page={page} version={at} write={write} onBack={() => setAt(null)} onClose={onClose} />;
  return (
    <Sheet open wide title="Versions" about={page.title} dirty={false} onClose={onClose}>
      {list.isError && <NotLoaded small what="The versions" still="The page itself is fine." onRetry={() => void list.refetch()} />}
      {list.isPending && <LoadingRows rows={4} />}
      <ul className="divide-y" aria-busy={list.isPlaceholderData}>
        {versions.map((v) => (
          <li key={v.version}>
            <Button type="button" variant="ghost" wrap onClick={() => setAt(v.version)} className="min-h-14 w-full gap-3 px-0 font-normal">
              <span className="grid min-w-0 flex-1 gap-0.5"><VersionName version={v} /><Made version={v} /></span>
              <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground" />
            </Button>
          </li>
        ))}
      </ul>
      {total > versions.length && (
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="outline" disabled={offset === 0} onClick={() => setOffset(offset - versions.length)}>Newer</Button>
          <Button type="button" variant="outline" disabled={offset + versions.length >= total} onClick={() => setOffset(offset + versions.length)}>Older</Button>
          <span role="status" className="text-muted-foreground">{offset + 1} to {offset + versions.length} of {total}</span>
        </div>
      )}
    </Sheet>
  );
}

const VersionName = ({ version: v }: { version: PageVersion }) => <span className="flex flex-wrap items-center gap-1.5 font-medium">Version {v.version}{v.current && <Badge>Current</Badge>}{v.by_agent && <Badge variant="secondary"><Bot aria-hidden />By an assistant</Badge>}</span>;

const Made = ({ version: v }: { version: PageVersion }) => <span className="text-muted-foreground wrap-anywhere">{v.change_summary && `${v.change_summary} · `}<PersonName email={v.created_by} />, {sayWhen(new Date(v.created_at))}</span>;

function OneVersion({ project, page, version, write, onBack, onClose }: { project: string; page: OwnPage; version: number; write: boolean; onBack: () => void; onClose: () => void }) {
  const it = usePageVersion(project, page.id, version);
  const before = usePageVersion(project, page.id, version > 1 ? version - 1 : null);
  const back = useChangePages(project, (old: OldPage) => savePage(project, page.id, page.version, { ...writeOf(old), change_summary: `Back to version ${version}` }));
  const refresh = usePagesRefresh(project);
  const go = () => back.mutate(it.data!, {
    onSuccess: (now) => {
      onClose();
      toastWithUndo(`It is version ${version} again`, () => savePage(project, page.id, now.version, writeOf(page)), () => void refresh());
    },
  });
  const again = write && version !== page.version;
  return (
    <Sheet
      open
      wide
      title={`Version ${version}`}
      about={page.title}
      dirty={false}
      busy={back.isPending}
      onClose={onClose}
      failure={back.isError && <Note tone="error" title="Nothing was changed">{changedSince(back.error) ? "Somebody changed the page meanwhile. Close this and look at it again." : back.error.message}</Note>}
      footer={<>
        <Button type="button" variant="outline" disabled={back.isPending} onClick={onBack}><ArrowLeft aria-hidden />All versions</Button>
        {again && it.data && <Button type="button" busy={back.isPending && "Going back…"} onClick={go}><Undo2 aria-hidden />Go back to this version</Button>}
      </>}
    >
      <WhatChanged it={it} before={before} version={version} />
      {again && <p className="text-muted-foreground">Going back makes a new version from this one. Every version in between is kept.</p>}
    </Sheet>
  );
}

type OldPageRead = ReturnType<typeof usePageVersion>;

function WhatChanged({ it, before, version }: { it: OldPageRead; before: OldPageRead; version: number }) {
  const first = version === 1;
  const again = () => {
    void it.refetch();
    if (!first) void before.refetch();
  };
  if (it.isError || before.isError) return <NotLoaded small what="This version" still="The page itself is fine." onRetry={again} />;
  if (!it.data || !(first || before.data)) return <LoadingRows rows={5} />;
  return (
    <>
      <Made version={it.data} />
      <div className="rounded-md border p-3">
        <CompareText label={first ? "The first version" : `From version ${version - 1} to version ${version}`} before={before.data ? asText(before.data) : ""} after={asText(it.data)} />
      </div>
    </>
  );
}
