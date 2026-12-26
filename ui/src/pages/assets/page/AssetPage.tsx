import { useState } from "react";
import { Trash2 } from "lucide-react";

import { authHeaders } from "@/api/portal/client";
import { useShares } from "@/api/portal/hooks";
import { useStarAsset } from "@/api/portal/hooks/assetList";
import { contentUrlOfAsset } from "@/api/portal/hooks/assetPage";
import { useChangeTrash } from "@/api/portal/hooks/trash";
import { AssetLinkProvider } from "@/components/assetmarks/AssetLinkProvider";
import { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { useVersionApprovals } from "@/components/FileApproval";
import { MarkReadAbout } from "@/components/feedback/MarkReadAbout";
import { RecordOpen } from "@/components/library/RecordOpen";
import { ReadingPage, type ReadingTab } from "@/components/reading/ReadingPage";
import type { DocAction } from "@/components/renderers/docActions";
import { useStandaloneDownload } from "@/components/StandaloneDownload";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import type { Neighbors } from "@/components/ui/list-sheet";
import { goBack, useNamedPage } from "@/lib/goBack";
import { versionContentURL } from "@/lib/pdfExport";
import { sharedPagePath } from "@/lib/shareLink";
import { toast } from "@/lib/toast";
import { useParams } from "@/pages/automations/parts/useParams";
import { NoAccess } from "@/pages/gate/ItemNoAccess";
import type { PageProps } from "../parts/AssetsFrame";
import { StarButton } from "../parts/StarButton";
import { quoted } from "../parts/words";
import { AssetText, Content, textWord } from "./Content";
import { DataTab } from "./DataTab";
import { DetailsTab } from "./DetailsTab";
import { Actions, CollectionSteps, Line, Menu, type AssetDoingHere } from "./Head";
import { LinksTab } from "./LinksTab";
import { Notes } from "./Notes";
import { useAssetThing, type AssetThing } from "./thing";
import { useAtOnce } from "./useAtOnce";
import { VersionsTab } from "./VersionsTab";
import { Windows, type Open } from "./Windows";

interface Props extends PageProps {
  id: string;
  /** An administrator reads one of everybody's. */
  admin?: boolean;
  /** The collection it was opened from, and its place there. */
  within?: { name: string; path: string; steps?: Neighbors };
}

const statusOf = (error: unknown) => (error as { status?: number } | null)?.status;

const homeOf = (admin: boolean) => (admin ? { name: "All assets", path: "/admin/assets" } : { name: "Assets", path: "/assets" });

/** One asset: itself, and beside it what is known of it (#3363 to #3365). */
export function AssetPage({ id, admin = false, within, currentPath, onNavigate }: Props) {
  const { read, thing } = useAssetThing(id, admin);
  const [gone, setGone] = useState<string | null>(null);
  const from = within ?? homeOf(admin);
  const label = useNamedPage(from.name, thing?.asset);
  const back = { label, onBack: () => goBack(onNavigate, from.path) };
  if (gone !== null) return <InTrash id={id} name={gone} onBack={() => setGone(null)} onList={() => onNavigate(homeOf(admin).path)} />;
  if (thing) {
    return (
      <AssetLinkProvider assetId={id} onNavigate={onNavigate}>
        {!admin && <><RecordOpen kind="asset" id={id} /><MarkReadAbout id={id} /></>}
        <Shown key={id} thing={thing} back={back} within={within} currentPath={currentPath} onNavigate={onNavigate} onGone={() => setGone(thing.asset.name)} />
      </AssetLinkProvider>
    );
  }
  if ([403, 404].includes(statusOf(read.error) ?? 0)) return <NoAccess type="asset" id={id} onNavigate={onNavigate} />;
  if (read.isError) return <div className="py-6"><NotLoaded what="The asset" onRetry={() => void read.refetch()} /></div>;
  return <Loading label="Opening the asset" />;
}

function InTrash({ id, name, onBack, onList }: { id: string; name: string; onBack: () => void; onList: () => void }) {
  const change = useChangeTrash();
  const restore = () => change.mutate({ action: "restore", ids: [`asset:${id}`] }, {
    onSuccess: ({ applied, skipped }) => {
      toast({ text: applied.length ? `${quoted(name)} was restored` : `The asset could not be restored: ${skipped[0]?.reason}` });
      if (applied.length) onBack();
    },
    onError: (e) => toast({ text: `The asset could not be restored: ${e.message}` }),
  });
  return (
    <Say icon={Trash2} title={`${quoted(name)} is in Trash`} actions={<><Button type="button" busy={change.isPending && "Restoring…"} onClick={restore}>Restore</Button><Button type="button" variant="outline" onClick={onList}>Go to Assets</Button></>}>
      You can restore the asset from Trash for 30 days.
    </Say>
  );
}

interface ShownProps extends PageProps {
  thing: AssetThing;
  back: { label: string; onBack: () => void };
  within: Props["within"];
  onGone: () => void;
}

/** The approvals of its versions, for whoever sees the versions. */
const useApprovals = ({ id, can }: AssetThing) => useVersionApprovals("asset", can ? id : "");

function usePublicPage(thing: AssetThing): string | undefined {
  const open = thing.boss && Boolean(thing.who?.link);
  const link = useShares(open ? thing.id : "").data?.find((s) => s.token && !s.revoked && !s.shared_with_email && !s.shared_with_user_id && !s.shared_with_persona);
  return link?.token ? new URL(sharedPagePath(link.token), window.location.origin).href : undefined;
}

function useTabs({ thing, publicPage, onDo, onView, onNavigate }: { thing: AssetThing; publicPage?: string; onDo: (what: AssetDoingHere) => void; onView: (version: number) => void; onNavigate: PageProps["onNavigate"] }): ReadingTab[] {
  const versions = { id: "versions", label: "Versions", count: thing.versions?.length, content: <VersionsTab thing={thing} onView={onView} onDo={onDo} onNavigate={onNavigate} /> };
  return [
    { id: "details", label: "Details", content: <DetailsTab thing={thing} publicPage={publicPage} onDo={onDo} onNavigate={onNavigate} /> },
    { id: "data", label: "Data", content: <DataTab thing={thing} onNavigate={onNavigate} /> },
    ...(thing.history ? [versions] : []),
    { id: "links", label: "Links", content: <LinksTab thing={thing} onNavigate={onNavigate} /> },
  ];
}

function Star({ id, on }: { id: string; on: boolean }) {
  const star = useStarAsset();
  return <StarButton starred={on} onStar={(next, then) => star.mutate({ id, on: next }, then)} />;
}

/** The earlier version that the address asks for, for whoever may see one. */
function oldVersion({ history, asset }: AssetThing, asked: number): number | undefined {
  return history && asked > 0 && asked < asset.current_version ? asked : undefined;
}

function Shown({ thing, back, within, currentPath, onNavigate, onGone }: ShownProps) {
  const { id, admin, asset, can, starred } = thing;
  const params = useParams(currentPath, onNavigate);
  const old = oldVersion(thing, Number(params.get("version")));
  const [open, setOpen] = useState<Open>({});
  const [writing, setWriting] = useState(false);
  const [docActions, setDocActions] = useState<DocAction[]>([]);
  const approvals = useApprovals(thing);
  const full = useExpandedView();
  const publicPage = usePublicPage(thing);
  const download = useStandaloneDownload(authHeaders);
  const once = useAtOnce(thing);
  const contentUrl = versionContentURL(contentUrlOfAsset(id, admin), old);
  const onDo = (doing: AssetDoingHere) => (doing === "unverify" ? once.unverify() : setOpen({ doing }));
  const text = old ? undefined : textWord(asset);
  const writes = can && Boolean(text);
  const get = () => void download.start(contentUrl, asset.name, asset.content_type);
  const write = () => setWriting(true);
  const show = (version = asset.current_version) => params.set({ version: version === asset.current_version ? null : String(version) });
  const tabs = useTabs({ thing, publicPage, onDo, onView: show, onNavigate });

  if (writing) return <>{download.dialog}<AssetText thing={thing} url={contentUrl} onDownload={get} onClose={() => setWriting(false)} /></>;
  return (
    <>
      <ReadingPage
        word="Asset"
        back={back}
        name={asset.name}
        star={!admin && <Star id={id} on={starred} />}
        line={<Line thing={thing} />}
        steps={within?.steps && <CollectionSteps name={within.name} steps={within.steps} />}
        actions={<Actions thing={thing} old={old} busy={download.busy} onDownload={get} onDo={onDo} />}
        menu={<Menu thing={thing} text={text} onText={write} publicPage={publicPage} docActions={docActions} onDo={onDo} />}
        notes={<Notes thing={thing} old={old} approvals={approvals} busy={once.busy} newer={once.newer} onLook={once.look} onDo={onDo} onCurrent={show} onCompare={(pair) => setOpen({ pair })} onGoBack={(version) => setOpen({ back: version })} onReaders={once.readers} onNavigate={onNavigate} />}
        tabs={tabs}
        tab={params.get("tab") ?? ""}
        onTab={(tab) => params.set({ tab: tab || null })}
      >
        <Content key={old ?? "now"} thing={thing} old={old} url={contentUrl} full={full} onDocActions={setDocActions} onWrite={writes ? write : undefined} />
      </ReadingPage>
      {download.dialog}
      <Windows open={open} thing={thing} onClose={() => setOpen({})} onGone={onGone} onBack={show} onNavigate={onNavigate} />
    </>
  );
}
