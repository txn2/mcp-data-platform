import { useMemo, useState, type ReactNode } from "react";
import { Boxes, Copy, ListFilter, Pencil, Share2, Star, Trash2 } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";

import { changedSince, toastWithUndo } from "@/api/changes";
import { useAssetList } from "@/api/portal/hooks/assetList";
import { useFilterGroups } from "@/api/portal/hooks/attributes";
import { useNames } from "@/api/portal/hooks/names";
import { againViews, questionOf, saveView, useOneView, useSaveView, useStarView, type ViewRow } from "@/api/portal/hooks/viewList";
import { termColumns } from "@/components/attributes/termList";
import { RecordOpen } from "@/components/library/RecordOpen";
import { PageHeader } from "@/components/patterns/PageHeader";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button, IconButton } from "@/components/ui/button";
import { DetailPage } from "@/components/ui/detail";
import { ListPage } from "@/components/ui/list";
import { FiltersInUse } from "@/components/ui/list-filters";
import { Note, Say } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import type { Nouns } from "@/lib/list";
import { toast } from "@/lib/toast";
import { cn } from "@/lib/utils";
import { RemovedFilters } from "../list/AssetsPage";
import { assetColumns } from "../list/columns";
import { useAssetRows } from "../list/useAssetRows";
import type { PageProps } from "../parts/AssetsFrame";
import { ChoiceMenu } from "../parts/ChoiceMenu";
import { quoted } from "../parts/words";
import { askOf, useViewLook, type LookOfView, type ViewLook } from "./useViewLook";
import { useBoard, ViewBoard } from "./ViewBoard";
import { isShared, type ViewDraft } from "./ViewForm";
import { CONTAINS, LAYOUTS, saysFilters, whoHas } from "./viewWords";
import { ViewWindow, type ViewDoing } from "./ViewWindows";

const HERE = "/views";
/** Two people see different assets in the same view. */
const OPENS: Nouns = ["asset you have access to", "assets you have access to"];
const pathOf = (id: string) => `${HERE}/${encodeURIComponent(id)}`;

/** One saved view: the assets that match its filters now (#3359). */
export function ViewPage({ id, currentPath, onNavigate }: PageProps & { id: string }) {
  const read = useOneView(id);
  const crumbs = [{ label: "Views", onOpen: () => onNavigate(HERE) }];
  if (read.data) {
    return (
      <>
        <RecordOpen kind="view" id={id} />
        <OpenView key={id} view={read.data} {...{ currentPath, onNavigate, crumbs }} />
      </>
    );
  }
  const status = (read.error as { status?: number } | null)?.status;
  if (status === 404) return <DetailPage crumbs={crumbs} name="View not found" word="view" gone={{ kind: "unknown", why: "The view was deleted, or it is no longer shared with you." }} />;
  return <DetailPage crumbs={crumbs} name="View" word="view" load={read.isError ? "failed" : "loading"} onAgain={() => void read.refetch()} />;
}

type Crumbs = { label: string; onOpen: () => void }[];

/** Whose the view is and who has it, in one line. */
function Whose({ view }: { view: ViewRow }) {
  const names = useNames([view.owner_email]);
  if (!view.mine) {
    const owner = names[view.owner_email.toLowerCase()] ?? view.owner_email;
    return <>{owner} shared this view with you. You can {view.permission === "viewer" ? "open and duplicate it." : "edit its name and filters."}</>;
  }
  const who = whoHas(view);
  return <>{who === "Only you" ? "Only you can open this view" : `Shared with ${who.replace("Everyone", "everyone")}`}</>;
}

function Head({ view, crumbs, onDo }: { view: ViewRow; crumbs: Crumbs; onDo: (what: Exclude<ViewDoing["what"], "new">) => void }) {
  const star = useStarView();
  const mine = view.permission === "owner";
  const edits = view.permission !== "viewer";
  const copy = { id: "copy", label: "Duplicate…", icon: Copy, onSelect: () => onDo("duplicate") };
  return (
    <PageHeader
      crumbs={crumbs}
      title={view.name}
      marks={(
        <IconButton label={view.starred ? "Remove from favorites" : "Add to favorites"} aria-pressed={view.starred} onClick={() => star.mutate({ id: view.id, on: !view.starred }, { onError: (e) => toast({ text: `Your favorites could not be updated. ${e.message}` }) })}>
          <Star aria-hidden className={cn(view.starred ? "fill-current text-foreground" : "text-muted-foreground")} />
        </IconButton>
      )}
      subtitle={<>{view.description && <p className="max-w-[78ch] text-foreground">{view.description}</p>}<p><Whose view={view} /></p></>}
      actions={(
        <>
          {mine && <Button type="button" variant="outline" onClick={() => onDo("share")}><Share2 aria-hidden />Share</Button>}
          {edits && <Button type="button" variant="outline" onClick={() => onDo("filters")}><ListFilter aria-hidden />Edit filters</Button>}
          {!edits && <Button type="button" variant="outline" onClick={() => onDo("duplicate")}><Copy aria-hidden />Duplicate</Button>}
          {edits && (
            <ActionMenu
              label="More actions"
              groups={[[{ id: "rename", label: "Rename…", icon: Pencil, onSelect: () => onDo("rename") }, copy]]}
              destructive={mine ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: () => onDo("delete") }] : []}
            />
          )}
        </>
      )}
    />
  );
}

/** The four ways to show the assets. A phone has one box for them. */
function Layouts({ now, onLayout }: { now: ViewLook["layout"]; onLayout: (layout: ViewLook["layout"]) => void }) {
  const phone = useIsMobile();
  if (phone) return <ChoiceMenu label="layout" value={now} options={LAYOUTS} onChange={onLayout} />;
  return <SegmentedControl label="Layout" value={now} onChange={onLayout} options={LAYOUTS.map((l) => ({ ...l, text: l.label }))} />;
}

const SAVE: Record<string, string> = { true: "Save for everyone", false: "Save" };

const draftFrom = (view: ViewRow, { filters: { [CONTAINS]: words = [], ...filters }, sort, layout }: ViewLook): ViewDraft => ({ name: view.name, purpose: view.description, q: words.join(" "), filters, sort, layout });

/** How the changes stand: not saved, refused, or overtaken by somebody else's. */
function sayChanged(error: Error | null, shared: boolean): { tone: "warn" | "error" | "plain"; title: string; text: string } {
  const still = shared ? "Other people still see the saved version." : "The saved view is not changed.";
  const first = changedSince(error);
  if (first) return { tone: "warn", title: `${first.by || "Someone else"} changed this view since you opened it.`, text: "Saving overwrites their changes." };
  if (error) return { tone: "error", title: `Your changes could not be saved. ${error.message}`, text: still };
  return { tone: "plain", title: "You have unsaved changes to this view.", text: still };
}

/** What the reader changed for themselves, and what can be done with it. */
function Changed({ view, look, onCopy }: { view: ViewRow; look: LookOfView; onCopy: () => void }) {
  const qc = useQueryClient();
  const save = useSaveView();
  const edits = view.permission !== "viewer";
  const shared = isShared(view);
  const send = (over = false) => {
    const { q, filters, sort, layout } = draftFrom(view, look.look);
    const { list, layout: before } = view;
    save.mutate({ id: view.id, list: questionOf({ q, filters, sort }), layout, since: over ? undefined : view.updated_at }, {
      onSuccess: () => {
        look.onDiscard();
        toastWithUndo(`View ${quoted(view.name)} saved`, () => saveView({ id: view.id, list, layout: before }), () => againViews(qc));
      },
    });
  };
  if (!look.changed) return null;
  const { tone, title, text } = sayChanged(save.error, shared);
  const over = tone === "warn";
  return (
    <Note tone={tone} title={title}>
      {text}
      <div className="mt-2 flex flex-wrap gap-2">
        {edits && <Button type="button" busy={save.isPending && "Saving…"} onClick={() => send(over)}>{over ? "Overwrite" : SAVE[String(shared)]}</Button>}
        {!edits && <Button type="button" onClick={onCopy}>Save as new view</Button>}
        <Button type="button" variant="outline" disabled={save.isPending} onClick={() => { save.reset(); look.onDiscard(); }}>Discard changes</Button>
      </div>
    </Note>
  );
}

function Shows({ view, look, nameOf }: { view: ViewRow; look: LookOfView; nameOf: (email: string) => string }): ReactNode {
  const groups = useFilterGroups("asset").data;
  const { filters } = look.look;
  const items = saysFilters(filters, { nameOf, names: view.list?.names, groups });
  if (items.length === 0) return <p className="text-muted-foreground">Shows all assets you have access to.</p>;
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span className="text-muted-foreground">Shows</span>
      <FiltersInUse items={items.map(({ id, text }) => ({ id, label: text, onRemove: () => look.onLook({ filters: Object.fromEntries(Object.entries(filters).filter(([f]) => f !== id)) }) }))} />
    </div>
  );
}

/** The view asks only for collections that the reader cannot open. */
const isClosed = (view: ViewRow, { filters: { collection = [] } }: ViewLook) =>
  collection.length > 0 && (view.list?.hidden_collections ?? 0) > 0 && !collection.some((c) => view.list?.names?.[c]);

function OpenView({ view, currentPath, crumbs, onNavigate }: { view: ViewRow; crumbs: Crumbs } & PageProps) {
  const look = useViewLook(view, currentPath, onNavigate);
  const [doing, setDoing] = useState<ViewDoing | null>(null);
  const closed = isClosed(view, look.look);
  const from = draftFrom(view, look.look);
  const onDo = (what: Exclude<ViewDoing["what"], "new">) => setDoing(what === "filters" || what === "duplicate" ? { what, view, from } : { what, view });
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-3">
      <Head view={view} crumbs={crumbs} onDo={onDo} />
      {closed ? <Closed view={view} look={look} /> : <Matching {...{ view, look, onNavigate, onDo }} />}
      {doing && (
        <ViewWindow
          doing={doing}
          onClose={() => setDoing(null)}
          onSaved={(v, made) => {
            setDoing(null);
            if (made) onNavigate(pathOf(v.id));
            else onNavigate(pathOf(v.id), { replace: true });
          }}
          onDeleted={() => onNavigate(HERE)}
        />
      )}
    </div>
  );
}

function Closed({ view, look }: { view: ViewRow; look: LookOfView }) {
  const names = useNames([]);
  return (
    <>
      <Shows view={view} look={look} nameOf={(e) => names[e] ?? e} />
      <Note tone="warn" title="This view shows a collection you do not have access to.">Request access from the owner of the collection.</Note>
      <div className="rounded-lg border bg-card px-5"><Say icon={Boxes} title="No assets match this view">Matching assets appear here when you have access to the collection.</Say></div>
    </>
  );
}

/** A board has its own answer, so it says itself that the next is read. */
const loadOf = (load: ReturnType<typeof useAssetList>["load"], board: ReturnType<typeof useBoard>) => (board.isPlaceholderData ? "searching" : load);
const BOARDS: Record<string, "status" | "tag" | undefined> = { board_status: "status", board_tag: "tag" };

function Matching({ view, look, onNavigate, onDo }: { view: ViewRow; look: LookOfView; onNavigate: PageProps["onNavigate"]; onDo: (what: "filters" | "duplicate") => void }) {
  const asked = askOf(look.look, look.state);
  const list = useAssetList(asked);
  const names = useNames(look.look.filters.owner ?? []);
  const groups = useFilterGroups("asset").data;
  const rows = useAssetRows({ list, state: asked, open: look.open, path: "/assets/list", toAsset: (a) => `/assets/${encodeURIComponent(a.id)}`, onNavigate });
  const columns = useMemo(() => {
    const c = assetColumns(list.nameOf);
    return [c.kind!, c.owner!, c.status!, c.updated!, c.access!, c.tags!, c.collections!, c.project!, c.size!, c.created!, ...termColumns(groups, "asset")];
  }, [groups, list.nameOf]);
  const { layout } = look.look;
  const by = BOARDS[layout] ?? null;
  const board = useBoard(by, asked);
  const edits = view.permission !== "viewer";
  const typed = look.state.q.trim() !== "";
  return (
    <>
      <Shows view={view} look={look} nameOf={(e) => names[e.toLowerCase()] ?? e} />
      <Changed view={view} look={look} onCopy={() => onDo("duplicate")} />
      <ListPage
        {...list}
        load={loadOf(list.load, board)}
        all={typed ? undefined : list.all}
        rows={rows.rows}
        total={rows.total}
        title="Assets in this view"
        within="bar"
        layouts={<Layouts now={layout} onLayout={(l) => look.onLook({ layout: l })} />}
        nouns={OPENS}
        icon={Boxes}
        state={look.state}
        onState={look.onState}
        startSort={{ key: "updated", dir: "desc" }}
        columns={columns}
        rowOf={rows.rowOf}
        open={look.open.id}
        searchLabel="Search this view"
        pictures
        selection={by ? undefined : rows.selection}
        drawing={by && <ViewBoard key={by} by={by} read={board} name={view.name} nameOf={list.nameOf} onOpen={(id) => onNavigate(`/assets/${encodeURIComponent(id)}`)} onLook={look.open.onOpen} onDo={rows.onDo} />}
        notes={<>{rows.left}<RemovedFilters removed={list.query.data?.removed_filters ?? []} onHide={() => look.onLook({ filters: Object.fromEntries(Object.entries(look.look.filters).filter(([f]) => !list.query.data?.removed_filters?.includes(f))) })} /></>}
        emptyTitle="No assets match this view"
        empty={<>New assets that match the filters appear here automatically. {edits && <>You can also edit the filters.<span className="mt-3 block"><Button type="button" onClick={() => onDo("filters")}>Edit filters</Button></span></>}</>}
      />
      {rows.windows}
    </>
  );
}

