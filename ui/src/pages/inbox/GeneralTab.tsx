import { Megaphone, Plus, SearchX } from "lucide-react";

import { useGeneral } from "@/api/portal/hooks/conversations";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { Chips } from "./Chips";
import { ConversationList } from "./ConversationList";
import { chosenOf, countOf, narrowTo, type TabProps } from "./listing";
import { StreamBody, StreamSearch } from "./Stream";

const SHOWS = [["", "All"], ["open", "Open"], ["must", "Must be closed"]] as const;

/** Questions and ideas that are not about one thing, open to everyone who works here (#3308). */
export function GeneralTab({ state, onState, hrefOf, onConversation, onWrite }: TabProps & { onWrite: () => void }) {
  const list = useGeneral(state);
  const none = list.first !== undefined && list.all === 0;
  const words = state.q.trim();
  const empty = none ? (
    <Say icon={Megaphone} title="Nobody has written here yet" actions={<Button type="button" onClick={onWrite}><Plus />Write a post</Button>}>This is the place for questions and ideas that are not about one thing. Everyone who works here can read it.</Say>
  ) : (
    <Say icon={SearchX} title={words ? `No post has “${words}” in it.` : "There is none of these now."} actions={<Button type="button" variant="outline" onClick={() => onState({ ...state, q: "", filters: {}, page: 1 })}>Show all</Button>} />
  );
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5" aria-busy={list.searching || undefined}>
      {!none && <p className="text-soft-foreground">General questions and suggestions that do not concern a specific item. Everyone who works here can read them.</p>}
      {!none && <StreamSearch label="Find a post" value={state.q} onChange={(q) => onState({ ...state, q, page: 1 })} />}
      {list.all > 0 && <Chips label="Show" value={chosenOf(state)} onChange={(v) => onState(narrowTo(state, v))} chips={SHOWS.map(([value, label]) => ({ value, label, count: value ? countOf(list.first, value) : list.all }))} />}
      <StreamBody what="The posts" read={list.read} shown={list.rows.length} total={list.total} step={50} empty={empty}>
        <ConversationList label="Posts" rows={list.rows} find={state.q} hrefOf={hrefOf} onOpen={onConversation} />
      </StreamBody>
    </div>
  );
}
