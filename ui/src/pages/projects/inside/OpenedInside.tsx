import { useEffect, useRef } from "react";
import { ArrowLeft, BookOpen, ChevronDown, Download as DownloadIcon, ExternalLink, History, House, Link, Lock, Maximize2, Pencil, Plus } from "lucide-react";

import { toastWithUndo } from "@/api/changes";
import { takeBackItems, useAddItems, useItemsRefresh, useToAdd } from "@/api/portal/hooks/projectItems";
import { ExpandedView } from "@/components/ui/expanded-view";
import { useExpandedView } from "@/components/assetviewer/useExpandedView";
import { DownloadStatus } from "@/components/download/DownloadStatus";
import { saveDownload, useDownload } from "@/components/download/useDownload";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { ActionMenu, type Action } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { toast } from "@/lib/toast";
import { TextMenu } from "../frame/TextMenu";
import { PersonName } from "../parts";
import { actions, type May, type Navigate } from "../words";
import { OpenedContent } from "./OpenedContent";
import type { Opened, Trail } from "./trail";
import { KEPT, useOpened, type OpenedThing, type Thing } from "./useOpened";

const CANNOT = "Item without access";
const short = (name: string) => (name.length > 48 ? `${name.slice(0, 46)}…` : name);
const nameOf = (o: OpenedThing) => (o.thing === null ? CANNOT : (o.thing?.name ?? "…"));

interface InsideProps {
  project: string;
  may: May;
  trail: Trail;
  /** Where the reader started: "Overview", or the name of a page. */
  home: { name: string; icon: "overview" | "page" };
  /** Pages of this project, which are written here. */
  own: (page: string) => boolean;
  /** Who changed the page last that the first link was in. */
  asked?: string;
  onNavigate: Navigate;
}

/**
 * What a link in the project's knowledge led to, with one way back that says
 * where it goes (#3325).
 */
export function OpenedInside(props: InsideProps) {
  const { trail, home } = props;
  const opened = useOpened(trail.trail);
  const last = opened[opened.length - 1]!;
  const before = opened[opened.length - 2];
  const back = before ? nameOf(before) : home.name;
  const title = useRef<HTMLHeadingElement>(null);
  const key = `${last.what.kind}:${last.what.id}`;
  useEffect(() => title.current?.focus({ preventScroll: true }), [key]);
  return (
    <Card role="region" aria-label="Opened items" className="gap-2 px-3.5 py-3">
      <div className="flex min-w-0 flex-wrap items-center gap-x-3">
        <Button type="button" variant="link" className="-ml-1 max-w-full px-1" title={`Back to ${back}`} onClick={() => trail.to(opened.length - 1)}><ArrowLeft aria-hidden /><span className="truncate">Back to {short(back)}</span></Button>
        {opened.length > 1 && <Steps opened={opened} home={home} onGo={trail.to} />}
      </div>
      <One key={key} {...props} last={last} asked={before?.thing ? before.thing.by : props.asked} titleRef={title} />
    </Card>
  );
}

function Steps({ opened, home, onGo }: { opened: OpenedThing[]; home: InsideProps["home"]; onGo: (n: number) => void }) {
  const steps: Action[] = opened.map((o, i) => ({
    id: String(i + 1), label: nameOf(o), icon: o.thing === null ? Lock : KEPT[o.what.kind].icon,
    ...(i === opened.length - 1 && { hint: "Current" }),
    onSelect: () => { if (i < opened.length - 1) onGo(i + 1); },
  }));
  return (
    <TextMenu
      label={`${opened.length} opened items`}
      text={<><History aria-hidden />{opened.length} opened<ChevronDown aria-hidden /></>}
      groups={[[{ id: "0", label: home.name, icon: home.icon === "overview" ? House : BookOpen, hint: "Starting point", onSelect: () => onGo(0) }, ...steps]]}
    />
  );
}

function One({ last, titleRef, asked, ...props }: InsideProps & { last: OpenedThing; titleRef: React.Ref<HTMLHeadingElement> }) {
  const { thing, failed, again } = last;
  const hidden = (text: string) => <h2 ref={titleRef} tabIndex={-1} className="sr-only">{text}</h2>;
  if (failed) return <>{hidden("The item could not be loaded")}<NotLoaded what="This item" still="Go back, or try again." onRetry={again} /></>;
  if (thing === undefined) return <>{hidden("Loading")}<LoadingRows rows={7} /></>;
  if (thing === null) {
    return (
      <>
        {hidden("You do not have access to this item")}
        <Say icon={Lock} title="You do not have access to this item">
          It was deleted, or it is not shared with you.{asked && <> <PersonName email={asked} /> last edited the page with this link and may be able to help.</>}
        </Say>
      </>
    );
  }
  return <Read {...props} what={last.what} thing={thing} titleRef={titleRef} />;
}

function Read({ what, thing, titleRef, project, may, trail, own, onNavigate }: InsideProps & { what: Opened; thing: Thing; titleRef: React.Ref<HTMLHeadingElement> }) {
  const mine = what.kind === "knowledge_page" && own(what.id);
  const kept = KEPT[what.kind];
  const download = useDownload();
  const file = thing.file;
  const full = useExpandedView();
  return (
    <>
      <div className="flex gap-2 max-md:flex-col md:items-start md:justify-between">
        <div className="grid min-w-0 gap-0.5">
          <h2 ref={titleRef} tabIndex={-1} className="text-lg font-semibold wrap-anywhere outline-none">{thing.name}</h2>
          <About thing={thing} place={mine ? "" : [kept.place, thing.folder].filter(Boolean).join(" › ")} />
        </div>
        <div className="flex shrink-0 flex-wrap items-center gap-1">
          {mine && may.write && <Button type="button" variant="outline" onClick={trail.edit}><Pencil aria-hidden />Edit</Button>}
          {file && <Button type="button" variant="outline" disabled={download.busy} onClick={() => void download.run(thing.name, saveDownload(file, thing.resource?.filename ?? thing.name))}><DownloadIcon aria-hidden />Download</Button>}
          {!mine && <Button type="button" variant="outline" onClick={() => onNavigate(kept.path(what.id))}><ExternalLink aria-hidden />Open in {kept.place}</Button>}
          <More project={project} what={what} mine={mine} may={may} onFull={file && full.expand} />
        </div>
      </div>
      <DownloadStatus download={download} />
      <ExpandedView expanded={full.expanded} title={thing.name} onClose={full.close}>
        <OpenedContent thing={thing} fill={full.expanded} onFollow={trail.follow} />
      </ExpandedView>
      {what.kind !== "resource" && <div className="border-t pt-1.5"><FeedbackButton words target={{ type: what.kind, id: what.id }} canModerate={mine && may.write} /></div>}
    </>
  );
}

function About({ thing, place }: { thing: Thing; place: string }) {
  return (
    <p className="text-muted-foreground">
      {thing.about && `${thing.about} · `}{place && `Stored in ${place}. `}<PersonName email={thing.by} /> {thing.did} <When at={thing.at} />{thing.page && ` · version ${thing.page.current_version}`}
    </p>
  );
}

/** Things that are not needed often. */
function More({ project, what, mine, may, onFull }: { project: string; what: Opened; mine: boolean; may: May; onFull?: () => void }) {
  const { data } = useToAdd(project);
  const add = useAddItems(project);
  const refresh = useItemsRefresh(project);
  const item = { kind: what.kind, item: what.id };
  const here = data?.here.some((h) => h.kind === what.kind && h.id === what.id);
  const put = () => add.mutate([item], {
    onSuccess: ({ skipped }) => {
      if (skipped[0]) toast({ text: `The item could not be added: ${skipped[0].reason}` });
      else toastWithUndo("Added to this project", () => takeBackItems(project, [item]), () => void refresh(), "Removed from the project");
    },
    onError: (e) => toast({ text: `The item could not be added: ${e.message}` }),
  });
  return (
    <ActionMenu
      label="More actions for this item"
      groups={[actions(
        { id: "link", label: "Copy link", hint: "Link to the original item", icon: Link, onSelect: () => copyLink(inBase(KEPT[what.kind].path(what.id))) },
        onFull && { id: "full", label: "Full screen", icon: Maximize2, onSelect: onFull },
        !mine && may.write && data !== undefined && { id: "add", label: "Add to this project", icon: Plus, reason: here ? "Already in this project" : undefined, onSelect: put },
      )]}
    />
  );
}
