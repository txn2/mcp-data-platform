import { MessagesSquare, Plus, SearchX } from "lucide-react";

import { useLiveTopics, useTopics, type Topic } from "@/api/portal/hooks/projectTopics";
import { useNames } from "@/api/portal/hooks/names";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import type { ListState } from "@/lib/list";
import { useListAddress } from "@/lib/useListAddress";
import { plural } from "@/lib/values";
import { StreamBody } from "@/pages/inbox/Stream";
import { useAsked } from "../frame/useAsked";
import type { PartProps } from "../words";
import { ChatOrTopics } from "./ChatOrTopics";
import { NewTopicSheet } from "./NewTopicSheet";
import { TopicRow } from "./TopicRow";
import { TopicTools } from "./TopicTools";
import { askedFor, choose, showOf, tagOf, toTopic } from "./topicWords";

const STEP = 50;

/** What the people of a project talk about, by topic (#3597). */
export function DiscussionsPage({ project, location, onNavigate }: PartProps) {
  const [state, onState] = useListAddress(location, onNavigate);
  const { asked, open, close } = useAsked(location, onNavigate);
  const list = useTopics(project.id, askedFor(state));
  useLiveTopics(project.id);
  const start = () => open("topic");
  const none = list.first !== undefined && list.all === 0;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3" aria-busy={list.searching || undefined}>
      <ChatOrTopics project={project} value="topics" onNavigate={onNavigate} />
      {!none && <TopicTools project={project.id} state={state} counts={list.first?.filters} onState={onState} onNew={start} />}
      <StreamBody what="The topics" read={list.read} shown={list.rows.length} total={list.total} step={STEP} empty={none ? <NoTopics onNew={start} /> : <NoMatch state={state} closed={countOf(list.first?.filters["show"], "closed")} onState={onState} />}>
        <Topics project={project.id} rows={list.rows} onOpen={(id) => onNavigate(toTopic(project.id, id))} />
      </StreamBody>
      {asked === "topic" && <NewTopicSheet project={project.id} onClose={close} onPosted={(id) => { close(); onNavigate(toTopic(project.id, id)); }} />}
    </div>
  );
}

const countOf = (values: { value: string; count: number }[] | undefined, value: string) => values?.find((v) => v.value === value)?.count ?? 0;

function Topics({ project, rows, onOpen }: { project: string; rows: Topic[]; onOpen: (id: string) => void }) {
  const names = useNames(rows.flatMap((t) => [t.started.email, ...(t.last ? [t.last.email] : [])]));
  return (
    <ul aria-label="Topics" className="grid grid-cols-[minmax(0,1fr)] rounded-xl border bg-card">
      {rows.map((t) => <TopicRow key={t.id} topic={t} names={names} to={toTopic(project, t.id)} onOpen={() => onOpen(t.id)} />)}
    </ul>
  );
}

function NoTopics({ onNew }: { onNew: () => void }) {
  return (
    <Say icon={MessagesSquare} title="No topics yet" actions={<Button type="button" onClick={onNew}><Plus aria-hidden />New topic</Button>}>
      Ask a question or propose something that is not about one work item. Everyone who can open this project can read it and reply, and you can make a work item from any message.
    </Say>
  );
}

const NOTHING = { open: "No open topics", new: "You have read everything", mine: "You have not started a topic", closed: "No closed topics" };

/** What was searched for, or the tag that was chosen, as the title names it. */
function soughtIn(state: ListState) {
  const words = state.q.trim();
  if (words) return `“${words}”`;
  return tagOf(state) && `the tag “${tagOf(state)}”`;
}

/** Nothing fits what was chosen, and where there is something. */
function NoMatch({ state, closed, onState }: { state: ListState; closed: number; onState: (state: ListState) => void }) {
  const show = showOf(state);
  const sought = soughtIn(state);
  const all = <Button type="button" variant="outline" onClick={() => onState({ ...state, q: "", filters: {}, page: 1 })}>Show all open topics</Button>;
  if (!sought) return <Say icon={MessagesSquare} title={NOTHING[show]} actions={show !== "open" && all} />;
  const elsewhere = show !== "closed" && closed > 0;
  const which = show === "closed" || (show === "open" && elsewhere) ? `${show} ` : "";
  return (
    <Say
      icon={SearchX}
      title={`No ${which}topics match ${sought}`}
      actions={<>{elsewhere && <Button type="button" onClick={() => onState(choose(state, "show", "closed"))}>Show {plural(closed, "closed topic")}</Button>}{all}</>}
    >
      The search looks in the titles, the tags and everything that was written.
    </Say>
  );
}
