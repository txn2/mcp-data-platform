import { useState } from "react";

import { useProjectAbout } from "@/api/portal/hooks/projectItems";
import { useOwnPage, usePageList, type PageList } from "@/api/portal/hooks/projectPages";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { useAsked } from "../frame/useAsked";
import { OpenedInside } from "../inside/OpenedInside";
import { useTrail, type Trail } from "../inside/trail";
import { PageEditor } from "../knowledge/PageEditor";
import { nodesOf } from "../knowledge/pageWords";
import { toProject, type PartProps } from "../words";
import { AddSheet, type Partly } from "./AddSheet";
import { SecretsHere, SubProjects, UsedHere } from "./Beside";
import { Brief } from "./Brief";
import { NotAll } from "./NotAll";
import { Progress } from "./Progress";
import { ThingList } from "./ThingList";

/** The progress of a project, what it is about, and its related items (#3317). What a link in the brief opens takes the place of all of it (#3325). */
export function OverviewPage(props: PartProps) {
  const trail = useTrail(toProject(props.project.id), props.location, props.onNavigate);
  return trail.trail.length ? <Inside {...props} trail={trail} /> : <Parts {...props} onFollow={trail.follow} />;
}

function Inside({ project, may, onNavigate, trail }: PartProps & { trail: Trail }) {
  const list = usePageList(project.id);
  const about = useProjectAbout(project.id);
  const last = trail.trail[trail.trail.length - 1]!;
  const own = (id: string) => Boolean(list.data?.own.some((p) => p.id === id));
  if (trail.editing && last.kind === "knowledge_page" && own(last.id) && may.write) return <WriteInside project={project.id} id={last.id} list={list.data!} onDone={trail.edited} />;
  return <OpenedInside project={project.id} may={may} trail={trail} home={{ name: "Overview", icon: "overview" }} own={own} asked={about.data?.brief?.updated_by} onNavigate={onNavigate} />;
}

function WriteInside({ project, id, list, onDone }: { project: string; id: string; list: PageList; onDone: () => void }) {
  const page = useOwnPage(project, id);
  if (!page.data) return page.isError ? <NotLoaded what="The page" onRetry={() => void page.refetch()} /> : <LoadingRows rows={6} />;
  return <PageEditor project={project} page={page.data} nodes={nodesOf(list.own)} brief={id === list.brief_page_id} onDone={onDone} />;
}

function Parts(props: PartProps & { /** Opens what a link in the brief leads to. */ onFollow: PartProps["onNavigate"] }) {
  const { project, may, location, onNavigate, onFollow } = props;
  const form = useAsked(location, onNavigate);
  const [partly, setPartly] = useState<Partly | null>(null);
  const about = useProjectAbout(project.id);
  return (
    <div className="@container">
      <div className="flex flex-col gap-3 @4xl:flex-row @4xl:items-start">
        <div className="grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)] gap-3">
          {partly && <NotAll partly={partly} onHide={() => setPartly(null)} />}
          <Progress {...props} />
          <Brief project={project.id} about={about.data} failed={about.isError} may={may} onAgain={() => void about.refetch()} onFollow={onFollow} onNavigate={onNavigate} />
          <ThingList {...props} onAdd={() => form.open("thing")} />
        </div>
        <div className="grid grid-cols-[minmax(0,1fr)] gap-3 empty:hidden @4xl:w-72 @4xl:shrink-0">
          <SubProjects {...props} />
          <UsedHere {...props} />
          <SecretsHere {...props} />
        </div>
      </div>
      {form.asked === "thing" && may.write && <AddSheet project={project} onClose={form.close} onPartly={setPartly} />}
    </div>
  );
}
