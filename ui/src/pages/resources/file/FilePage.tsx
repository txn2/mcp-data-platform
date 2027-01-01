import { useEffect, useState } from "react";
import { Trash2 } from "lucide-react";

import { authHeaders } from "@/api/portal/client";
import type { FileApprovalState } from "@/api/portal/hooks/approvals";
import { contentUrlOfFile } from "@/api/portal/hooks/filePage";
import { markOpened } from "@/api/portal/hooks/fileActions";
import { useAgainRecents } from "@/api/portal/hooks/library";
import { useChangeTrash } from "@/api/portal/hooks/trash";
import { useItemUses } from "@/api/portal/hooks/whoCanOpen";
import { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { useVersionApprovals } from "@/components/FileApproval";
import { MarkReadAbout } from "@/components/feedback/MarkReadAbout";
import { ReadingPage, type ReadingTab } from "@/components/reading/ReadingPage";
import { UsedByCard } from "@/components/reading/UsedByCard";
import type { DocAction } from "@/components/renderers/docActions";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { saveDownload, useDownload } from "@/components/download/useDownload";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { withSession } from "@/lib/desktopApp";
import { useNamedPage } from "@/lib/goBack";
import { toast } from "@/lib/toast";
import type { PageProps } from "@/pages/assets/parts/AssetsFrame";
import { useParams } from "@/pages/automations/parts/useParams";
import { Closed } from "./Closed";
import { Content, FileText, isText } from "./Content";
import { DetailsTab } from "./DetailsTab";
import { Actions, crumbsOfFile, Line, Menu, type FileDoingHere } from "./Head";
import { Notes } from "./Notes";
import { useFileThing, type FileThing } from "./thing";
import { VersionsTab } from "./VersionsTab";
import { Windows, type Open } from "./Windows";

const statusOf = (error: unknown) => (error as { status?: number } | null)?.status;

/** One file: itself, and beside it what is known of it (#3353). */
export function FilePage({ id, base = "/resources", currentPath, onNavigate }: PageProps & { id: string; /** Where Resources stands: an administrator has it among the pages of everybody too. */ base?: string }) {
  const { read, thing } = useFileThing(id, base);
  const [gone, setGone] = useState<string | null>(null);
  const file = thing?.file;
  useNamedPage("Resources", file && { name: file.display_name });
  const there = Boolean(file);
  const again = useAgainRecents();
  // Left unsaid when it does not arrive: the file is only marked as new for longer.
  useEffect(() => { if (there) markOpened(id).then(again, () => {}); }, [there, id, again]);
  if (gone !== null) return <InTrash id={id} name={gone} onBack={() => setGone(null)} onList={() => onNavigate(base)} />;
  if (thing) return <><MarkReadAbout id={id} /><Shown key={id} thing={thing} currentPath={currentPath} onNavigate={onNavigate} onGone={() => setGone(thing.file.display_name)} /></>;
  if ([403, 404].includes(statusOf(read.error) ?? 0)) return <Closed id={id} onNavigate={onNavigate} />;
  if (read.isError) return <div className="py-6"><NotLoaded what="The file" onRetry={() => void read.refetch()} /></div>;
  return <Loading label="Opening the file" />;
}

function InTrash({ id, name, onBack, onList }: { id: string; name: string; onBack: () => void; onList: () => void }) {
  const change = useChangeTrash();
  const restore = () => change.mutate({ action: "restore", ids: [`resource:${id}`] }, {
    onSuccess: ({ applied, skipped }) => {
      toast({ text: applied.length ? `“${name}” was restored` : `The file could not be restored: ${skipped[0]?.reason}` });
      if (applied.length) onBack();
    },
    onError: (e) => toast({ text: `The file could not be restored: ${e.message}` }),
  });
  return (
    <Say icon={Trash2} title={`“${name}” is in Trash`} actions={<><Button type="button" busy={change.isPending && "Restoring…"} onClick={restore}>Restore</Button><Button type="button" variant="outline" onClick={onList}>Go to Resources</Button></>}>
      You can restore the file from Trash for 30 days.
    </Say>
  );
}

interface TabsProps {
  thing: FileThing;
  approvals: Map<number, FileApprovalState>;
  onDo: (what: FileDoingHere) => void;
  onView: (version: number) => void;
  onNavigate: PageProps["onNavigate"];
}

function useTabs(props: TabsProps): ReadingTab[] {
  const { thing, onNavigate } = props;
  const uses = useItemUses("resources", thing.id);
  return [
    { id: "details", label: "Details", content: <DetailsTab {...props} /> },
    { id: "versions", label: "Versions", count: thing.versions?.length, content: <VersionsTab {...props} /> },
    { id: "used", label: "Used by", count: uses.data?.used_by.total, content: <UsedByCard noun="file" read={uses} about="New versions appear in these items immediately." onNavigate={onNavigate} /> },
  ];
}

/** The earlier version that the address asks for. */
const oldVersion = ({ current }: FileThing, asked: number) => (asked > 0 && current !== undefined && asked < current ? asked : undefined);

function useGet(thing: FileThing, url: string) {
  const { file } = thing;
  const name = file.original_filename || file.filename;
  const download = useDownload();
  return { download, get: () => void download.run(name, saveDownload((signal) => withSession(() => fetch(url, { signal, credentials: "include", headers: authHeaders() })), name)) };
}

function Shown({ thing, currentPath, onNavigate, onGone }: PageProps & { thing: FileThing; onGone: () => void }) {
  const { id, file, can } = thing;
  const params = useParams(currentPath, onNavigate);
  const old = oldVersion(thing, Number(params.get("version")));
  const [open, setOpen] = useState<Open>({});
  const [writing, setWriting] = useState(false);
  const [docActions, setDocActions] = useState<DocAction[]>([]);
  const approvals = useVersionApprovals("resource", can ? id : "");
  const full = useExpandedView();
  const url = contentUrlOfFile(id, old);
  const { download, get } = useGet(thing, url);
  const onDo = (doing: FileDoingHere) => setOpen({ doing });
  const show = (version = thing.current) => params.set({ version: version === thing.current ? null : String(version) });
  const tabs = useTabs({ thing, approvals, onDo, onView: show, onNavigate });
  const write = can && !old && isText(file) ? () => setWriting(true) : undefined;

  if (writing) return <><DownloadStatus download={download} /><FileText thing={thing} url={url} onDownload={get} onClose={() => setWriting(false)} /></>;
  return (
    <>
      <ReadingPage
        word="File"
        crumbs={crumbsOfFile(thing, onNavigate)}
        name={file.display_name}
        line={<Line thing={thing} />}
        actions={<Actions thing={thing} old={old} busy={download.busy} onDownload={get} onDo={onDo} />}
        menu={<Menu thing={thing} docActions={docActions} onText={write} onDo={onDo} />}
        notes={<Notes thing={thing} old={old} approvals={approvals} onCurrent={show} onCompare={(pair) => setOpen({ pair })} onGoBack={(back) => setOpen({ back })} onNavigate={onNavigate} />}
        tabs={tabs}
        tab={params.get("tab") ?? ""}
        onTab={(tab) => params.set({ tab: tab || null })}
      >
        <Content key={old ?? "now"} thing={thing} old={old} url={url} full={full} onDocActions={setDocActions} onWrite={write} />
      </ReadingPage>
      <DownloadStatus download={download} />
      <Windows open={open} thing={thing} onClose={() => setOpen({})} onGone={onGone} onCurrent={show} onNavigate={onNavigate} />
    </>
  );
}
