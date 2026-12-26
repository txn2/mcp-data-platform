import { MessageSquare, SearchX } from "lucide-react";

import { useRecent } from "@/api/portal/hooks/conversations";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import type { ListState } from "@/lib/list";
import { Chips } from "./Chips";
import { ConversationList } from "./ConversationList";
import { countOf, narrowTo, chosenOf, type TabProps } from "./listing";
import { StreamBody, StreamSearch } from "./Stream";

const SHOWS = [["", "All"], ["new", "New to you"], ["must", "Must be closed"], ["mine", "With you in it"]] as const;

/** Every conversation about something the reader can open (#3307). */
export function RecentTab({ state, onState, hrefOf, onConversation }: TabProps) {
  const list = useRecent(state);
  const chosen = chosenOf(state);
  const none = list.all === 0;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5" aria-busy={list.searching || undefined}>
      {!(none && list.first) && <StreamSearch label="Search text, people or items" value={state.q} onChange={(q) => onState({ ...state, q, page: 1 })} />}
      {list.all > 0 && <Chips label="Show" value={chosen} onChange={(v) => onState(narrowTo(state, v))} chips={SHOWS.map(([value, label]) => ({ value, label, count: value ? countOf(list.first, value) : list.all }))} />}
      <StreamBody what="The conversations" read={list.read} shown={list.rows.length} total={list.total} step={50} empty={<NoConversations none={none} state={state} onState={onState} />}>
        <ConversationList label="Conversations" rows={list.rows} find={state.q} hrefOf={hrefOf} onOpen={onConversation} />
      </StreamBody>
    </div>
  );
}

function NoConversations({ none, state, onState }: { none: boolean; state: ListState; onState: TabProps["onState"] }) {
  if (none) return <Say icon={MessageSquare} title="No conversations yet">Comments and questions about items you can open appear here.</Say>;
  return (
    <Say icon={SearchX} title={state.q.trim() ? `No conversation has “${state.q.trim()}” in it.` : "There is none of these now."} actions={<Button type="button" variant="outline" onClick={() => onState({ ...state, q: "", filters: {}, page: 1 })}>Show all</Button>} />
  );
}
