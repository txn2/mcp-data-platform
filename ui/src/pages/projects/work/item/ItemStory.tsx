import { useMemo, useState } from "react";

import { useNames } from "@/api/portal/hooks/names";
import { useItemTalk, type ItemTalk } from "@/api/portal/hooks/itemTalk";
import type { Epic, WorkChange } from "@/api/portal/hooks/work";
import { Discussion } from "@/components/discussion/Discussion";
import { MarkReadAbout } from "@/components/feedback/MarkReadAbout";
import { History } from "@/components/ui/history";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import type { Actor, HistoryEntry } from "@/lib/discussion";
import { inBase } from "@/lib/inApp";
import { scanMentions } from "@/lib/mentions";
import { compareOrdinal } from "@/lib/sortByName";
import { toWork, type Navigate } from "../../words";
import { NewItemSheet } from "../NewItemSheet";
import { useMe } from "../usePeople";
import { isShut } from "../workWords";
import { changesOf } from "./story";

interface StoryProps {
  id: string;
  project: string;
  reference: string;
  epic?: boolean;
  history?: WorkChange[];
  epics: Epic[];
  /** Makes work items here. */
  writes: boolean;
  /** Why nobody can write here now. */
  closed?: string;
  onPutBack?: (entry: HistoryEntry) => Promise<void>;
  current?: (what: string) => string | undefined;
  onNavigate: Navigate;
}

const KINDS = [{ value: "state", label: "Status" }, { value: "field", label: "Details" }];
const NO_CHANGES: WorkChange[] = [];

/** What was changed and what people say about it. Without Feedback, only what was changed. */
export function ItemStory(props: StoryProps) {
  const { feedback } = usePortalAccess();
  return feedback ? <WithTalk {...props} /> : <Alone {...props} />;
}

function peopleIn(history: WorkChange[], talk?: ItemTalk): string[] {
  const changed = history.flatMap((c) => [c.actor, c.from, c.to].filter((v) => v.includes("@")));
  const said = talk?.conversations.flatMap((c) => c.events.flatMap((e) => [e.author_email, ...(e.reactions ?? []).flatMap((r) => r.by), ...scanMentions(e.body ?? "").map((m) => m.email)])) ?? [];
  return [...changed, ...said];
}

/** Everything that was changed, the newest first. */
function useChanges({ id, epic = false, history = NO_CHANGES, epics }: StoryProps, names: Record<string, string>): HistoryEntry[] {
  const me = useMe();
  const known = JSON.stringify(names);
  return useMemo(() => {
    const byAddress = JSON.parse(known) as Record<string, string>;
    const whoIs = (email: string, agent = false): Actor => ({ email, name: byAddress[email.toLowerCase()], ...(agent ? { kind: "assistant" as const } : { you: email.toLowerCase() === me }) });
    return changesOf(history, { id, epic, epics, whoIs }).sort((a, b) => compareOrdinal(b.at, a.at));
  }, [known, me, history, id, epic, epics]);
}

function Alone(props: StoryProps) {
  const changes = useChanges(props, useNames(peopleIn(props.history ?? NO_CHANGES)));
  return <History title="History" kinds={KINDS} entries={changes} none="No changes yet." onPutBack={props.onPutBack} current={props.current} />;
}

function WithTalk(props: StoryProps) {
  const { id, project, reference, epic, epics, writes, closed, onPutBack, current, onNavigate } = props;
  const talk = useItemTalk(id);
  const names = useNames(peopleIn(props.history ?? NO_CHANGES, talk));
  const changes = useChanges(props, names);
  const [making, setMaking] = useState<string | null>(null);
  const into = epic && epics.some((e) => e.id === id && !isShut(e)) ? { epic: id } : {};
  return (
    <>
      <MarkReadAbout id={id} />
      <Discussion
        page={id}
        talk={talk}
        names={names}
        history={changes}
        kinds={KINDS}
        onPutBack={onPutBack}
        current={current}
        closed={closed}
        href={inBase(toWork(project, reference))}
        onMakeItem={writes ? setMaking : undefined}
      />
      {making !== null && <NewItemSheet project={project} epics={epics} start={{ text: making, ...into }} onClose={() => setMaking(null)} onMade={(made) => onNavigate(toWork(made.project, made.reference))} />}
    </>
  );
}
