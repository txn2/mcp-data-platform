import { useEffect, useRef, useState } from "react";
import { BookOpen, List, Pencil, X } from "lucide-react";

import { makePage, useChangePages, useOwnPage, usePageList, type PageList, type PageRow } from "@/api/portal/hooks/projectPages";
import { useKnowledgePage } from "@/api/portal/hooks/knowledge-pages";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, Note, NotLoaded, Say } from "@/components/ui/say";
import { TreeMove } from "@/components/ui/tree-move";
import { useIsMobile } from "@/hooks/useIsMobile";
import { askToLeave } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";
import type { TreeNode } from "@/lib/treeOrder";

import { useAsked } from "../frame/useAsked";
import { OpenedInside } from "../inside/OpenedInside";
import { returnTo, useTrail, type Trail } from "../inside/trail";
import { toPage, type Navigate, type PartProps } from "../words";
import { PageEditor } from "./PageEditor";
import { LinkedReading, OwnReading, PageGone, PageLoading, PageNotLoaded } from "./PageReading";
import { DeletePageSheet, LinkPagesSheet, NewPageSheet, TakePageOutSheet } from "./PageSheets";
import { PageSide } from "./PageSide";
import { PageVersions } from "./PageVersions";
import { BRIEF_START, nodesOf } from "./pageWords";
import { useMovePage } from "./usePageMoves";

const NOUN = { one: "page", many: "pages" };

/** What is open over the page. The Add menu of the project opens a new page through the address. */
type Open = { what: "new"; under: string } | { what: "link" } | { what: "delete" | "out" | "move"; page: PageRow };

/** What the project knows: its pages, and the ones it uses that others keep (#3323, #3324). */
export function KnowledgePage(props: PartProps & { page: string }) {
  const { project, location } = props;
  const list = usePageList(project.id);
  if (list.data) {
    const { own, linked } = list.data;
    return own.length + linked.length === 0 && !props.page ? <NoPages {...props} /> : <Pages {...props} list={list.data} />;
  }
  // A page that was named is shown while the list is not.
  if (props.page && !location.includes("edit=1")) return <ListMissing failed={list.isError} onRetry={() => void list.refetch()}><Alone {...props} /></ListMissing>;
  if (list.isError) return <NotLoaded what="The pages" still="Nothing has changed." onRetry={() => void list.refetch()} />;
  return <Beside side={<SideLoading />}><PageLoading /></Beside>;
}

const SideLoading = () => <Card className="px-2.5 py-2.5"><LoadingRows rows={5} /></Card>;

function Beside({ side, children }: { side: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 md:grid-cols-[15rem_minmax(0,1fr)] xl:grid-cols-[18rem_minmax(0,1fr)]">
      <div className="max-md:hidden">{side}</div>
      <div className="min-w-0">{children}</div>
    </div>
  );
}

function ListMissing({ failed, onRetry, children }: { failed: boolean; onRetry: () => void; children: React.ReactNode }) {
  return <Beside side={failed ? <Card className="px-3 py-2"><NotLoaded small what="The list of pages" still="The page you are reading is right." onRetry={onRetry} /></Card> : <SideLoading />}>{children}</Beside>;
}

/** The page, before it is known what the reader may do with it. */
function Alone({ project, page, onNavigate }: PartProps & { page: string }) {
  const own = useOwnPage(project.id, page);
  if (own.data) return <OwnReading project={project.id} page={own.data} brief write={false} asks={NO_ASKS} onFollow={onNavigate} />;
  return own.isError ? <PageNotLoaded onRetry={() => void own.refetch()} /> : <PageLoading />;
}

const nothing = () => {};
const NO_ASKS = { onEdit: nothing, onAdd: nothing, onMove: nothing, onDelete: nothing, onVersions: nothing };

function useWriteBrief({ project, onNavigate }: Pick<PartProps, "project" | "onNavigate">) {
  return useChangePages(project.id, async () => {
    const made = await makePage(project.id, { title: "Brief", body: BRIEF_START, brief: true });
    onNavigate(toPage(project.id, made.id, true));
  });
}

function NoPages(props: PartProps) {
  const { project, may, location, onNavigate } = props;
  const [link, setLink] = useState(false);
  const form = useAsked(location, onNavigate);
  const brief = useWriteBrief(props);
  const list: PageList = { own: [], linked: [], hidden: 0, can_write: may.write, can_arrange: may.lead };
  return (
    <>
      <Say
        icon={BookOpen}
        title={may.write ? "Write down what this project is for" : "Nobody has written anything yet"}
        actions={may.write && <><Button type="button" busy={brief.isPending && "Creating…"} onClick={() => brief.mutate(undefined)}><Pencil aria-hidden />Write the brief</Button><Button type="button" variant="outline" onClick={() => setLink(true)}>Add a page from Knowledge</Button></>}
      >
        {may.write ? "The first page is the brief: the goal, where the project stands, and what was decided. People read it first, and assistants get it when they open the project." : "When the team writes a page, you can read it here."}
      </Say>
      {brief.isError && <Note tone="error" title="It was not created">{brief.error.message}</Note>}
      {link && <LinkPagesSheet project={project.id} list={list} onClose={() => setLink(false)} onAdded={(id) => onNavigate(toPage(project.id, id))} />}
      {form.asked === "page" && may.write && <NewPageSheet project={project.id} nodes={[]} under="" onClose={form.close} onMade={(id) => onNavigate(toPage(project.id, id, true), { replace: true })} />}
    </>
  );
}

const paramsOf = (location: string) => new URLSearchParams(location.split("?")[1]?.split("#")[0] ?? "");

function Pages(props: PartProps & { page: string; list: PageList }) {
  const { project, may, location, onNavigate, list } = props;
  const phone = useIsMobile();
  const [made, setMade] = useState("");
  const nodes = nodesOf(list.own);
  const first = firstOf(list);
  const at = props.page || first;
  const base = toPage(project.id, at);
  const trail = useTrail(base, location, onNavigate);
  const write = may.write && list.can_write;
  const { asked, setOpen, close } = useOpen(location, onNavigate, write);
  const move = useMovePage(project.id);
  const { q, edit, list: listAsked } = lookOf(location);
  const showList = phone && listAsked;
  const root = useRef<HTMLDivElement>(null);
  useTitleFocus(root, `${at}:${edit}:${showList}`);

  // Beside the page the search stays as it is.
  const go = (id: string, write = false) => onNavigate(phone || write ? toPage(project.id, id, write) : withFind(toPage(project.id, id), q));
  const create = (under: string) => askToLeave(() => setOpen({ what: "new", under }));
  const side = (
    <PageSide
      project={project.id}
      list={list}
      nodes={nodes}
      current={trail.trail.length ? shownIn(list, trail) : at}
      write={write}
      q={q}
      onFind={(text) => onNavigate(withFind(base, text, showList), { replace: true })}
      onOpen={(id) => go(id)}
      onAdd={create}
      onEdit={(id) => go(id, true)}
      onDelete={(page) => setOpen({ what: "delete", page })}
      onLink={() => setOpen({ what: "link" })}
      onTakeOut={(page) => setOpen({ what: "out", page })}
    />
  );
  const reading = <div key={`${at}:${trail.trail.length}`} className="min-w-0"><Reading {...props} id={at} nodes={nodes} write={write} trail={trail} base={base} fresh={made === at} editing={trail.editing || edit} first={first} onAsk={setOpen} onOpen={go} onAdd={create} /></div>;
  return (
    <div ref={root}>
      {phone
        ? <OnPhone side={side} showList={showList} plain={!edit && !trail.trail.length} count={list.own.length + list.linked.length} onOpen={() => onNavigate(`${base}?list=1`)} onClose={() => returnTo(base, onNavigate)}>{reading}</OnPhone>
        : <Beside side={side}>{reading}</Beside>}
      {asked && <Asked open={asked} project={project.id} list={list} nodes={nodes} onClose={close} onMove={(id, where) => { close(); void move({ id, to: { in: where } }).then(() => toast({ text: "Moved" }), (e: Error) => toast({ text: `It did not move. ${e.message}` })); }} onOpen={(id, edit) => { close(); if (edit) setMade(id); onNavigate(toPage(project.id, id, edit)); }} at={at} />}
    </div>
  );
}

const NEW_PAGE: Open = { what: "new", under: "" };
const firstOf = (list: PageList) => (list.own[0] ?? list.linked[0])?.id ?? "";

/** On a phone the list and the page take turns. */
function OnPhone({ side, showList, plain, count, onOpen, onClose, children }: { side: React.ReactNode; showList: boolean; /** Nothing is being written, and nothing was opened from the page. */ plain: boolean; count: number; onOpen: () => void; onClose: () => void; children: React.ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2">
      {showList && <Button type="button" variant="outline" className="justify-self-start" onClick={onClose}><X aria-hidden />Close the list</Button>}
      {!showList && plain && <Button type="button" variant="outline" data-focus="all-pages" className="justify-self-start max-md:w-full max-md:justify-start" onClick={onOpen}><List aria-hidden />All pages <span className="font-normal text-muted-foreground">{count}</span></Button>}
      {showList ? side : children}
    </div>
  );
}

/** What is being done to the pages: chosen here, or asked for by the address. */
function useOpen(location: string, onNavigate: Navigate, write: boolean) {
  const [open, setOpen] = useState<Open | null>(null);
  const form = useAsked(location, onNavigate);
  const close = () => {
    setOpen(null);
    if (form.asked) form.close();
  };
  return { asked: open ?? (form.asked === "page" && write ? NEW_PAGE : null), setOpen, close };
}

function lookOf(location: string) {
  const params = paramsOf(location);
  return { q: params.get("q") ?? "", edit: params.get("edit") === "1", list: params.get("list") === "1" };
}

function withFind(path: string, q: string, list = false): string {
  const s = new URLSearchParams({ ...(list && { list: "1" }), ...(q && { q }) }).toString();
  return s ? `${path}?${s}` : path;
}

/** The page, or what a link in it opened, unless that is a page being written. */
function Reading(props: ShownProps) {
  const { id, list, trail, project, may, onNavigate } = props;
  if (trail.trail.length === 0) return <Shown {...props} />;
  if (trail.editing && isOwn(list, lastOf(trail))) return <Shown {...props} id={lastOf(trail)} />;
  const from = rowOf(list, id);
  return <OpenedInside project={project.id} may={may} trail={trail} home={{ name: from?.title ?? "Knowledge", icon: "page" }} own={(page) => isOwn(list, page)} asked={from?.updated_by} onNavigate={onNavigate} />;
}

const rowOf = (list: PageList, id: string) => [...list.own, ...list.linked].find((p) => p.id === id);
const isOwn = (list: PageList, id: string) => list.own.some((p) => p.id === id);
const lastOf = ({ trail }: Trail) => trail[trail.length - 1]!.id;
/** What the list marks while something else is open beside it. */
const shownIn = (list: PageList, trail: Trail) => rowOf(list, lastOf(trail))?.id ?? "";

/** Puts the cursor at the title where the thing it was on has gone, such as the list on a phone. */
function useTitleFocus(root: React.RefObject<HTMLElement | null>, what: string) {
  const was = useRef(what);
  useEffect(() => {
    if (was.current === what) return;
    was.current = what;
    if (document.activeElement && document.activeElement !== document.body) return;
    root.current?.querySelector<HTMLElement>("[data-focus=page]")?.focus({ preventScroll: true });
  }, [root, what]);
}

interface ShownProps extends PartProps {
  id: string;
  list: PageList;
  nodes: TreeNode[];
  write: boolean;
  trail: Trail;
  base: string;
  editing: boolean;
  fresh: boolean;
  first?: string;
  onAsk: (open: Open) => void;
  onOpen: (id: string, edit?: boolean) => void;
  onAdd: (under: string) => void;
}

function Shown(props: ShownProps) {
  const { id, list, first, onOpen } = props;
  if (isOwn(list, id)) return <Own {...props} />;
  const row = list.linked.find((p) => p.id === id);
  return row ? <Linked {...props} row={row} takes={list.can_arrange} /> : <PageGone onFirst={first ? () => onOpen(first) : undefined} />;
}

function Own({ project, id, list, nodes, write, trail, base, editing, fresh, onNavigate, onAsk, onOpen, onAdd }: ShownProps) {
  const page = useOwnPage(project.id, id);
  const [versions, setVersions] = useState(false);
  const row = rowOf(list, id)!;
  const brief = id === list.brief_page_id;
  if (!page.data) return page.isError ? <PageNotLoaded onRetry={() => void page.refetch()} /> : <PageLoading />;
  if (editing && write) return <PageEditor key={id} project={project.id} page={page.data} nodes={nodes} brief={brief} fresh={fresh} onDone={() => (trail.trail.length ? trail.edited() : returnTo(base, onNavigate))} />;
  return (
    <>
      <OwnReading
        project={project.id}
        page={page.data}
        brief={brief}
        write={write}
        onFollow={trail.follow}
        asks={{ onEdit: () => onOpen(id, true), onAdd: () => onAdd(id), onMove: () => onAsk({ what: "move", page: row }), onDelete: () => onAsk({ what: "delete", page: row }), onVersions: () => setVersions(true) }}
      />
      {versions && <PageVersions project={project.id} page={page.data} write={write} onClose={() => setVersions(false)} />}
    </>
  );
}

function Linked({ row, takes, trail, onNavigate, onAsk }: ShownProps & { row: PageRow; takes: boolean }) {
  const page = useKnowledgePage(row.id);
  if (!page.data) return page.isError ? <PageNotLoaded onRetry={() => void page.refetch()} /> : <PageLoading />;
  return <LinkedReading row={row} page={page.data} takes={takes} onTakeOut={() => onAsk({ what: "out", page: row })} onFollow={trail.follow} onNavigate={onNavigate} />;
}

/** The form or question that is open. */
function Asked({ open, project, list, nodes, at, onClose, onMove, onOpen }: { open: Open; project: string; list: PageList; nodes: TreeNode[]; at: string; onClose: () => void; onMove: (id: string, where: string) => void; onOpen: (id: string, edit?: boolean) => void }) {
  if (open.what === "new") return <NewPageSheet project={project} nodes={nodes} under={open.under} onClose={onClose} onMade={(id) => onOpen(id, true)} />;
  if (open.what === "link") return <LinkPagesSheet project={project} list={list} onClose={onClose} onAdded={onOpen} />;
  const { page, what } = open;
  // What was read is gone, so the page above it, or the first one, takes its place.
  const leave = () => {
    const next = page.parent_page_id || [...list.own, ...list.linked].find((p) => p.id !== page.id)?.id;
    onClose();
    if (page.id === at && next) onOpen(next);
  };
  if (what === "delete") return <DeletePageSheet project={project} page={page} nodes={nodes} onClose={onClose} onGone={leave} />;
  if (what === "out") return <TakePageOutSheet project={project} page={page} onClose={onClose} onOut={leave} />;
  return <TreeMove nodes={nodes} node={nodes.find((n) => n.id === page.id)!} noun={NOUN} onClose={onClose} onMove={(where) => onMove(page.id, where)} />;
}

