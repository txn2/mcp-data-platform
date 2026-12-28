import { useRef, useState } from "react";
import { EyeOff, History, Link, Pencil, Trash2, Waypoints } from "lucide-react";

import { useOnePage, usePageFacts, type PageFacts } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import { FeedbackButton } from "@/components/feedback/FeedbackButton";
import { RecordOpen } from "@/components/library/RecordOpen";
import { StarOf } from "@/components/library/StarOf";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import { copyLink } from "@/lib/copyLink";
import { inBase } from "@/lib/inApp";
import { refOf } from "@/lib/refScheme";
import { toPage } from "@/pages/projects/words";
import { graphPath } from "../graph/address";
import type { KnowledgePageProps, Navigate } from "../parts/KnowledgeFrame";
import { listOf } from "../parts/listOf";
import { MentionedIn } from "../parts/MentionedIn";
import { loadOf, ThingPage, upTo, type Up } from "../parts/ThingPage";
import { editPagePath, pagePath, PAGES_PATH } from "./address";
import { ChangedLine, OldNote } from "./HowCurrent";
import { NotHere } from "./NotHere";
import { AboutPage, BasedOn, OnThisPage } from "./PageAbout";
import { RefsCard } from "./RefsCard";
import { RemovePage } from "./RemovePage";
import { bodyOf, TextCard } from "./TextCard";
import { Versions } from "./Versions";

/** Where the page is changed: here, in its project, or nowhere. */
function EditButton({ page, writes, onNavigate }: { page: KnowledgePage; writes: boolean; onNavigate: Navigate }) {
  if (!writes || page.builtin || page.vendor_catalog) return null;
  if (page.project_id) {
    const { project_id: project, id } = page;
    return <Button type="button" onClick={() => onNavigate(toPage(project, id, true))}><Pencil aria-hidden />Edit in project</Button>;
  }
  // An empty page asks for its text where the text will be.
  return <Button type="button" variant={bodyOf(page).trim() ? "default" : "outline"} onClick={() => onNavigate(editPagePath(page.id))}><Pencil aria-hidden />Edit</Button>;
}

type Asked = "versions" | "remove" | null;

interface ShownProps extends KnowledgePageProps {
  page: KnowledgePage;
  facts?: PageFacts;
  up: Up;
}

/** What a reader is offered for the page. The server refuses the rest, so it is not drawn. */
function useAllowed(page: KnowledgePage, facts?: PageFacts) {
  const { knowledge, feedback } = usePortalAccess();
  const writes = knowledge === "write";
  return { edits: writes && facts?.may_edit !== false, writes, feedback, deletes: writes && facts?.may_delete === true, ours: !page.builtin && !page.vendor_catalog };
}

function Shown({ page, facts, up, onNavigate }: ShownProps) {
  const [asked, setAsked] = useState<Asked>(null);
  const shown = useRef<HTMLDivElement>(null);
  const talk = useRef<HTMLSpanElement>(null);
  const can = useAllowed(page, facts);
  const body = bodyOf(page);
  const reference = refOf("knowledge_page", page.id);
  const close = () => setAsked(null);
  return (
    <>
      <RecordOpen kind="page" id={page.id} />
      <ThingPage
        up={up}
        word="page"
        name={page.title}
        marks={<StarOf kind="page" id={page.id} />}
        onAgain={() => undefined}
        gone={{ text: "", go: "" }}
        split={["Text", "Details"]}
        line={<ChangedLine page={page} facts={facts} onVersions={() => setAsked("versions")} />}
        actions={<>
          <EditButton page={page} writes={can.edits} onNavigate={onNavigate} />
          <span ref={talk} className="contents"><FeedbackButton target={{ type: "knowledge_page", id: page.id }} canModerate={can.edits} /></span>
          <ActionMenu
            label="More actions"
            groups={[[
              { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(pagePath(page.id))) },
              { id: "versions", label: "Versions", icon: History, onSelect: () => setAsked("versions") },
              { id: "graph", label: "View in graph", icon: Waypoints, onSelect: () => onNavigate(graphPath(reference)) },
            ]]}
            destructive={can.deletes ? [can.ours ? { id: "delete", label: "Delete…", icon: Trash2, onSelect: () => setAsked("remove") } : { id: "hide", label: "Hide for everyone…", icon: EyeOff, onSelect: () => setAsked("remove") }] : []}
          />
        </>}
        first={(narrow) => <>
          <OldNote page={page} facts={facts} writes={can.edits} onAsk={can.feedback ? () => talk.current?.querySelector("button")?.click() : undefined} />
          {narrow && <OnThisPage folded text={body} shown={shown} />}
          <TextCard page={page} body={body} shown={shown} writes={can.edits} onNavigate={onNavigate} />
        </>}
        top={(narrow) => !narrow && <OnThisPage text={body} shown={shown} />}
        side={<>
          <AboutPage page={page} onNavigate={onNavigate} />
          <RefsCard page={page} writes={can.edits && can.ours} onNavigate={onNavigate} />
          <MentionedIn reference={reference} onNavigate={onNavigate} act={<Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => onNavigate(graphPath(reference))}><Waypoints aria-hidden />View in graph</Button>} />
          {can.writes && <BasedOn page={page.id} onNavigate={onNavigate} />}
        </>}
      />
      {asked === "versions" && <Versions page={page} writes={can.edits && can.ours} onClose={close} />}
      {asked === "remove" && <RemovePage page={{ id: page.id, title: page.title, from: facts?.from ?? "here", vendor: page.vendor }} onClose={close} onDone={up.onOpen} />}
    </>
  );
}

/** One page of Knowledge: what it says, how current it is, and what it belongs to (#3336). */
export function ReadPage({ id, currentPath, onNavigate }: KnowledgePageProps & { id: string }) {
  const { data: page, error, refetch } = useOnePage(id);
  const facts = usePageFacts(id);
  const up = upTo(onNavigate, "Pages", listOf(PAGES_PATH, currentPath));
  const load = loadOf(Boolean(page), error);
  if (load === "gone" && !facts.isPending) return <NotHere facts={facts.data} up={up} onNavigate={onNavigate} />;
  if (!page) return <ThingPage up={up} word="page" name="" load={load === "failed" ? "failed" : "loading"} onAgain={() => void refetch()} gone={{ text: "", go: "" }} />;
  return <Shown key={page.id} page={page} facts={facts.data} up={up} currentPath={currentPath} onNavigate={onNavigate} />;
}
