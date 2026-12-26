import { useMemo } from "react";

import { useNames } from "@/api/portal/hooks/names";
import { useItemTalk, type ItemTalk } from "@/api/portal/hooks/itemTalk";
import type { Epic, WorkChange } from "@/api/portal/hooks/work";
import { MarkReadAbout } from "@/components/feedback/MarkReadAbout";
import { useNamed } from "@/components/feedback/MentionTextarea";
import type { Talk } from "@/components/ui/discussion";
import { History } from "@/components/ui/history";
import { usePortalAccess } from "@/hooks/usePortalAccess";
import type { Actor, HistoryEntry } from "@/lib/discussion";
import { scanMentions } from "@/lib/mentions";
import { compareOrdinal } from "@/lib/sortByName";
import { useMe } from "../usePeople";
import { changesOf, talkOf } from "./story";

interface StoryProps {
  id: string;
  epic?: boolean;
  history?: WorkChange[];
  epics: Epic[];
  /** Settles any conversation. Everybody settles their own. */
  can: boolean;
  /** Why nobody can write here now. */
  closed?: string;
  onPutBack?: (entry: HistoryEntry) => Promise<void>;
  current?: (what: string) => string | undefined;
}

const KINDS = [{ value: "state", label: "State" }, { value: "field", label: "Days, people and text" }];
const TALK_KINDS = [{ value: "talk", label: "Comments" }, ...KINDS];

/** What was changed and what people say about it. Without Feedback, only what was changed. */
export function ItemStory(props: StoryProps) {
  const { feedback } = usePortalAccess();
  return feedback ? <WithTalk {...props} /> : <Story {...props} />;
}

function WithTalk(props: StoryProps) {
  const talk = useItemTalk(props.id);
  return <><MarkReadAbout id={props.id} /><Story {...props} talk={talk} /></>;
}

const byTime = (a: HistoryEntry, b: HistoryEntry) => compareOrdinal(b.at, a.at);

function peopleIn(history: WorkChange[], talk?: ItemTalk): string[] {
  const changed = history.flatMap((c) => [c.actor, c.from, c.to].filter((v) => v.includes("@")));
  const said = talk?.conversations.flatMap((c) => c.events.flatMap((e) => [e.author_email, ...scanMentions(e.body ?? "").map((m) => m.email)])) ?? [];
  return [...changed, ...said];
}

/** Everything that happened to it, the newest first. */
function useEntries({ id, epic = false, history = NO_CHANGES, epics }: StoryProps, names: Record<string, string>, said?: ItemTalk["conversations"]): HistoryEntry[] {
  const me = useMe();
  const known = JSON.stringify(names);
  return useMemo(() => {
    const byAddress = JSON.parse(known) as Record<string, string>;
    const whoIs = (email: string, agent = false): Actor => ({ email, name: byAddress[email.toLowerCase()], ...(agent ? { kind: "assistant" as const } : { you: email.toLowerCase() === me }) });
    return [...changesOf(history, { id, epic, epics, whoIs }), ...talkOf(said ?? [], whoIs)].sort(byTime);
  }, [known, me, history, id, epic, epics, said]);
}

const NO_CHANGES: WorkChange[] = [];

function Story(props: StoryProps & { talk?: ItemTalk }) {
  const { id, history = NO_CHANGES, can, closed, onPutBack, current, talk } = props;
  const me = useMe();
  const names = useNames(peopleIn(history, talk));
  const naming = useNamed({ type: "knowledge_page", id });
  const entries = useEntries(props, names, talk?.conversations);
  const about = { entries, none: "Nothing has happened yet.", onPutBack, current };
  if (!talk) return <History title="History" kinds={KINDS} {...about} />;
  const said: Talk = {
    onPost: (text, conversation) => (conversation ? talk.answer(conversation, text) : talk.start(text)),
    onResolve: talk.settle,
    mayResolve: (e) => can || e.who.email?.toLowerCase() === me,
    naming,
    names,
  };
  return (
    <>
      <History
        title="Comments and history"
        kinds={TALK_KINDS}
        {...about}
        loading={talk.loading}
        failed={talk.failed && talk.conversations.length === 0}
        onRetry={talk.again}
        older={talk.more ? async () => talk.showMore() : undefined}
        talk={closed ? undefined : said}
      />
      {closed && <p className="text-muted-foreground">{closed}</p>}
    </>
  );
}
