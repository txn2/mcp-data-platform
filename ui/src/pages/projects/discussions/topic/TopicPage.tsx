import { useMemo } from "react";
import { MessagesSquare } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { useMarkReadAbout } from "@/api/portal/hooks/notifications";
import { isOver, useLiveTopics, useReadTopic, useTopic, type TopicPage as Topic } from "@/api/portal/hooks/projectTopics";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { scanMentions } from "@/lib/mentions";
import type { PartProps } from "../../words";
import { toTopics } from "../topicWords";
import { TopicFacts } from "./TopicFacts";
import { TopicHead } from "./TopicHead";
import { DeleteTopicSheet, EditTopicSheet, MakeItemSheet } from "./TopicSheets";
import { TopicTalk } from "./TopicTalk";
import { useTopicActions } from "./useTopicActions";

/** One topic of the Discussions of a project (#3597). */
export function TopicPage({ topic: id, ...props }: PartProps & { topic: string }) {
  useLiveTopics(props.project.id);
  const { data, error, refetch } = useTopic(props.project.id, id);
  useReadTopic(props.project.id, data);
  useMarkReadAbout(data?.id);
  if (data && !isOver(error)) return <Loaded {...props} topic={data} />;
  if ((error as { status?: number } | null)?.status === 404) return <Missing onList={() => props.onNavigate(toTopics(props.project.id))} />;
  if (error) return <NotLoaded what="The topic" onRetry={() => void refetch()} />;
  return <Card className="px-3.5 py-3"><LoadingRows rows={6} /></Card>;
}

const Missing = ({ onList }: { onList: () => void }) => (
  <Say icon={MessagesSquare} title="This topic does not exist" actions={<Button type="button" onClick={onList}>Show all topics</Button>}>It may have been deleted.</Say>
);

/** Everybody who wrote in it, in the order they came, and everybody it names. */
function peopleIn(t: Topic) {
  const said = t.events.filter((e) => e.event_type === "comment" && !e.deleted_at);
  const writers = [...new Set(said.map((e) => e.author_email))];
  const named = said.flatMap((e) => [...scanMentions(e.body ?? "").map((m) => m.email), ...(e.reactions ?? []).flatMap((r) => r.by)]);
  return { writers, all: [...writers, ...named, ...(t.closed ? [t.closed.email] : [])] };
}

function Loaded({ project: { id: project }, may, topic: t, onNavigate }: PartProps & { topic: Topic }) {
  const acts = useTopicActions(project, t);
  const { writers, all } = useMemo(() => peopleIn(t), [t]);
  const names = useNames(all);
  const shared = { project, topic: t, names, writes: may.write, onNavigate };
  return (
    <>
      <TopicHead project={project} topic={t} writes={may.write} acts={acts} onNavigate={onNavigate} />
      {/* The space below a time holds its dotted line. Without it Chromium leaves the line behind when a name arrives and the time moves. */}
      <div className="@container [&_time]:pb-1">
        <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 @3xl:grid-cols-[minmax(0,1fr)_14rem]">
          <div className="grid grid-cols-[minmax(0,1fr)] gap-3"><TopicTalk {...shared} acts={acts} /></div>
          <TopicFacts {...shared} people={writers} onEdit={acts.edit} />
        </div>
      </div>
      {acts.asking === "edit" && <EditTopicSheet project={project} topic={t} onClose={acts.done} />}
      {acts.asking === "delete" && <DeleteTopicSheet project={project} topic={t} onClose={acts.done} onGone={() => onNavigate(toTopics(project), { replace: true })} />}
      {acts.making && <MakeItemSheet project={project} topic={t} making={acts.making} onClose={acts.done} />}
    </>
  );
}
