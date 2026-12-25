import { ArrowLeft, TriangleAlert } from "lucide-react";

import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { type May, type Navigate, toProject, toWork } from "../../words";

/** Goes back to the board or the list as it was left, when that is where the reader came from. */
function backToWork(project: string, archive: boolean, onNavigate: Navigate) {
  const from = (window.history.state as { from?: string } | null)?.from?.split(/[?#]/)[0];
  if (from === toProject(project, "/work")) window.history.back();
  else onNavigate(toProject(project, archive ? "/work?view=archive" : "/work"));
}

export const Tag = ({ children }: { children: React.ReactNode }) => <span className="rounded-sm bg-muted px-1.5 text-xs font-medium">{children}</span>;
export const LateTag = () => <span className="inline-flex items-center gap-1 font-medium text-destructive"><TriangleAlert aria-hidden className="size-3.5" />Late</span>;

/** The top of the page of one work item or epic. */
export function ThingHead({ project, reference, title, epic, archived = false, tags, actions, onNavigate }: {
  project: string;
  reference: string;
  title: string;
  /** The epic a work item is in. */
  epic?: { reference: string; title: string };
  archived?: boolean;
  tags: React.ReactNode;
  actions: React.ReactNode;
  onNavigate: Navigate;
}) {
  const up = epic && toWork(project, epic.reference);
  const slash = <span aria-hidden className="text-muted-foreground">/</span>;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <nav aria-label="Where this work is" className="flex min-w-0 flex-wrap items-center gap-x-2">
        <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => backToWork(project, archived, onNavigate)}><ArrowLeft aria-hidden />Back to {archived ? "the archive" : "Work"}</Button>
        {up && <>{slash}<a href={inBase(up)} title={epic.title} onClick={openHere(() => onNavigate(up))} className="flex max-w-80 min-w-0 items-center rounded-sm font-medium text-link outline-none hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:min-h-11"><span className="truncate">{epic.title}</span></a></>}
        {slash}<span className="text-muted-foreground">{reference}</span>
      </nav>
      <div className="flex gap-2 max-md:flex-col md:items-start md:justify-between">
        <div className="grid min-w-0 gap-1">
          <h2 tabIndex={-1} data-focus="thing" className="text-lg font-semibold wrap-anywhere outline-none">{title}</h2>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 empty:hidden">{tags}</div>
        </div>
        <div className="flex shrink-0 items-center gap-1">{actions}</div>
      </div>
    </div>
  );
}

/** The facts of the thing: beside the page where there is room, else above it. */
export function ThingBody({ facts, children }: { facts: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="@container">
      <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 @3xl:grid-cols-[minmax(0,1fr)_14rem]">
        <dl aria-label="Facts" className="group/facts grid grid-cols-[minmax(0,1fr)] divide-y rounded-xl border bg-card px-3.5 py-1 @3xl:col-start-2 @3xl:row-start-1">{facts}</dl>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3 @3xl:col-start-1 @3xl:row-start-1">{children}</div>
      </div>
    </div>
  );
}

/** One fact, with the button that changes it. */
export function Fact({ label, sub, change, children }: { label: string; sub?: React.ReactNode; change?: React.ReactNode; children: React.ReactNode }) {
  return (
    <div className="flex gap-x-3 py-2 @max-3xl:items-baseline @3xl:grid">
      <dt className="text-muted-foreground @max-3xl:w-25 @max-3xl:shrink-0 @3xl:text-xs">{label}</dt>
      <dd className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)]">
        <span className="flex items-center gap-1"><span className="min-w-0 flex-1 wrap-anywhere">{children}</span>{change}</span>
        {sub && <span className="text-xs text-muted-foreground">{sub}</span>}
      </dd>
    </div>
  );
}

/** Said under a page of work that the reader cannot change. */
export const OnlyRead = ({ may }: { may: May }) => !may.write && <p className="text-muted-foreground">You are a Viewer: you can read this and join the discussion. To change it, ask a Lead to make you a Member.</p>;
