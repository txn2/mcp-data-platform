import { ArrowLeft, SquareCheck } from "lucide-react";

import type { TopicPage } from "@/api/portal/hooks/projectTopics";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import type { Navigate } from "../../words";
import { TopicMarks } from "../TopicMarks";
import { toTopics } from "../topicWords";
import type { TopicActions } from "./useTopicActions";

/** Goes back to the list as it was left, when that is where the reader came from. */
export function backToTopics(project: string, onNavigate: Navigate) {
  const from = (window.history.state as { from?: string } | null)?.from?.split(/[?#]/)[0];
  if (from === toTopics(project)) window.history.back();
  else onNavigate(toTopics(project));
}

export function TopicHead({ project, topic: t, writes, acts, onNavigate }: { project: string; topic: TopicPage; /** Makes work items here. */ writes: boolean; acts: TopicActions; onNavigate: Navigate }) {
  const first = t.events[0];
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <nav aria-label="Breadcrumb"><Button type="button" variant="link" className="-ml-1 px-1" onClick={() => backToTopics(project, onNavigate)}><ArrowLeft aria-hidden />Back to Discussions</Button></nav>
      <div className="flex items-start gap-x-2 gap-y-2.5 max-md:flex-wrap">
        <div className="grid min-w-0 flex-1 gap-1">
          <h2 tabIndex={-1} data-focus="thing" className="text-lg font-semibold wrap-anywhere outline-none">{t.title}</h2>
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1 empty:hidden"><TopicMarks topic={{ ...t, new: false }} /></div>
        </div>
        {/* On a phone the button stands under the title. */}
        {writes && first && <div className="max-md:order-last max-md:w-full"><Button type="button" variant="outline" onClick={() => acts.make({ event: first.id, text: first.body ?? "" })}><SquareCheck aria-hidden />Make a work item</Button></div>}
        <ActionMenu label="More actions for this topic" groups={acts.groups} destructive={acts.destructive} />
      </div>
    </div>
  );
}
