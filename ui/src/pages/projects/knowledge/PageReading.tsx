import { useRef } from "react";
import { ArrowRight, ChevronRight, ExternalLink, Link, Pencil, Plus, Trash2, X } from "lucide-react";

import type { OwnPage, PageRow } from "@/api/portal/hooks/projectPages";
import type { KnowledgePage } from "@/api/portal/types";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { IN_TEXT } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inApp, inBase } from "@/lib/inApp";
import { cn } from "@/lib/utils";
import { PageText } from "../inside/PageText";
import { LinkTo, PersonName } from "../parts";
import { actions, toPage, toProject, type Navigate } from "../words";
import { headingsOf, keptIn } from "./pageWords";

export const PageCard = ({ children }: { children: React.ReactNode }) => <Card role="region" aria-label="Page" className="gap-3 px-3.5 py-3">{children}</Card>;

export function PageLoading() {
  return <PageCard><h2 className="sr-only">Loading</h2><LoadingRows rows={8} /></PageCard>;
}

export function PageNotLoaded({ onRetry }: { onRetry: () => void }) {
  return <PageCard><NotLoaded what="The page" still="The list is right." onRetry={onRetry} /></PageCard>;
}

export function PageGone({ onFirst }: { onFirst?: () => void }) {
  return (
    <PageCard>
      <Say title={<h2 tabIndex={-1} data-focus="page" className="outline-none">This page is not here</h2>} actions={onFirst && <Button type="button" onClick={onFirst}>Go to the first page</Button>}>
        This page was deleted, or you do not have access. Choose another one from the list, or look for a word.
      </Say>
    </PageCard>
  );
}

const LONG = 3;
const HEADINGS = "h1, h2, h3";

/** The headings of a long page, each of which leads there. */
function OnThisPage({ text, body }: { text: string; body: React.RefObject<HTMLDivElement | null> }) {
  const heads = headingsOf(text);
  if (heads.length <= LONG) return null;
  const go = (i: number) => {
    const at = body.current?.querySelectorAll<HTMLElement>(HEADINGS)[i];
    if (!at) return;
    at.tabIndex = -1;
    at.focus({ preventScroll: true });
    at.scrollIntoView({ block: "start" });
  };
  return (
    <details className="group/heads rounded-md border px-2.5">
      <summary className="flex min-h-control cursor-pointer items-center gap-1.5 font-medium max-md:min-h-11"><ChevronRight aria-hidden className="size-4 group-open/heads:rotate-90" />On this page</summary>
      <ul className="pb-1.5">{heads.map((h, i) => <li key={i}><Button type="button" variant="link" wrap className="-ml-1 px-1 text-left" onClick={() => go(i)}>{h}</Button></li>)}</ul>
    </details>
  );
}

function Head({ title, about, children }: { title: string; about: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="flex gap-2 max-md:flex-col md:items-start md:justify-between">
      <div className="grid min-w-0 gap-0.5">
        <h2 tabIndex={-1} data-focus="page" className="text-lg font-semibold wrap-anywhere outline-none">{title}</h2>
        <p className="flex flex-wrap items-center gap-x-1 text-muted-foreground">{about}</p>
      </div>
      <div className="flex shrink-0 items-center gap-1">{children}</div>
    </div>
  );
}

const Comments = ({ page, lead }: { page: string; lead: boolean }) => <div className="border-t pt-1.5"><FeedbackButton words target={{ type: "knowledge_page", id: page }} canModerate={lead} /></div>;

/** The work that names this page in its text. */
const UsedBy = ({ project, items = [], onFollow }: { project: string; items?: OwnPage["used_by"]; onFollow: Navigate }) => items.length > 0 && (
  <p className="border-t pt-2.5 text-muted-foreground">
    Used by {items.map((i, n) => <span key={i.id}>{n > 0 && ", "}<LinkTo to={toProject(project, `/work/${encodeURIComponent(i.reference)}`)} onNavigate={onFollow} className={cn("inline text-link wrap-anywhere", IN_TEXT)}>{i.reference} {i.title}</LinkTo></span>)}
  </p>
);

/** What can be asked for a page of the project. */
export interface PageAsks {
  onEdit: () => void;
  onAdd: () => void;
  onMove: () => void;
  onDelete: () => void;
  onVersions: () => void;
}

function PageMenu({ path, brief, write, asks }: { path: string; brief: boolean; write: boolean; asks: PageAsks }) {
  const others = write ? actions({ id: "add", label: "Add a page under it…", icon: Plus, onSelect: asks.onAdd }, !brief && { id: "to", label: "Move to…", icon: ArrowRight, onSelect: asks.onMove }) : [];
  return (
    <ActionMenu
      label="More for this page"
      groups={[[{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(path)) }], others]}
      destructive={write && !brief ? [{ id: "delete", label: "Delete…", icon: Trash2, onSelect: asks.onDelete }] : []}
    />
  );
}

/** A page the project keeps itself. */
export function OwnReading({ project, page, brief, write, asks, onFollow }: { project: string; page: OwnPage; brief: boolean; write: boolean; asks: PageAsks; onFollow: Navigate }) {
  const body = useRef<HTMLDivElement>(null);
  const empty = !page.body.trim();
  return (
    <PageCard>
      <Head
        title={page.title}
        about={<>
          <span><PersonName email={page.updated_by ?? ""} /> changed it <When at={page.updated_at} /></span><span aria-hidden>·</span>
          <Button type="button" variant="link" className="-ml-1 px-1 font-normal md:h-6.5" title="See what changed, and go back" aria-label={`Version ${page.version}. See what changed, and go back`} onClick={asks.onVersions}>version {page.version}</Button>
        </>}
      >
        {write && <Button type="button" variant="outline" data-focus="edit" onClick={asks.onEdit}><Pencil aria-hidden />Edit</Button>}
        <PageMenu path={toPage(project, page.id)} brief={brief} write={write} asks={asks} />
      </Head>
      <OnThisPage text={page.body} body={body} />
      {empty ? <p className="text-muted-foreground">Nothing is written here yet.</p> : <div ref={body}><PageText body={page.body} onFollow={onFollow} /></div>}
      {empty && write && <Button type="button" className="self-start justify-self-start" onClick={asks.onEdit}><Pencil aria-hidden />Write it</Button>}
      <UsedBy project={project} items={page.used_by} onFollow={onFollow} />
      <Comments page={page.id} lead={write} />
    </PageCard>
  );
}

/** A page that is kept elsewhere. It is read here and changed there. */
export function LinkedReading({ row, page, takes, onTakeOut, onFollow, onNavigate }: { row: PageRow; page: KnowledgePage; takes: boolean; onTakeOut: () => void; onFollow: Navigate; onNavigate: Navigate }) {
  const body = useRef<HTMLDivElement>(null);
  const path = inApp(row.path) || `/knowledge/pages/${encodeURIComponent(row.id)}`;
  return (
    <PageCard>
      <Head title={page.title} about={<span><span className="wrap-anywhere">Kept in {keptIn(row)}.</span> <PersonName email={page.updated_by ?? ""} /> changed it <When at={page.updated_at} /> · version {page.current_version}</span>}>
        <Button type="button" variant="outline" onClick={() => onNavigate(path)}><ExternalLink aria-hidden />Open in Knowledge</Button>
        <ActionMenu
          label="More for this page"
          groups={[[{ id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(path)) }]]}
          destructive={takes ? [{ id: "out", label: "Take out of this project…", icon: X, onSelect: onTakeOut }] : []}
        />
      </Head>
      <OnThisPage text={page.body} body={body} />
      {page.body.trim() ? <div ref={body}><PageText body={page.body} vendor={Boolean(page.vendor_catalog)} onFollow={onFollow} /></div> : <p className="text-muted-foreground">Nothing is written here yet.</p>}
      <Comments page={page.id} lead={false} />
    </PageCard>
  );
}
