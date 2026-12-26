import { Megaphone, Plus, SearchX } from "lucide-react";

import { useGeneral } from "@/api/portal/hooks/conversations";
import { Button } from "@/components/ui/button";
import { Say } from "@/components/ui/say";
import { Chips } from "./Chips";
import { ConversationList } from "./ConversationList";
import { chosenOf, countIn, narrowTo, type TabProps } from "./listing";
import { StreamBody, StreamSearch } from "./Stream";

const SHOWS = [["", "All"], ["open", "Open"], ["must", "Resolution required"]] as const;

/** Questions and ideas that are not about one thing, open to everyone who works here (#3308). */
export function GeneralTab({ state, onState, hrefOf, onConversation, onWrite }: TabProps & { onWrite: () => void }) {
  const list = useGeneral(state);
  const none = list.first !== undefined && list.all === 0;
  const words = state.q.trim();
  const empty = none ? (
    <Say icon={Megaphone} title="No posts yet" actions={<Button type="button" onClick={onWrite}><Plus />New post</Button>}>Ask a question or share an idea that is not about a specific item. Everyone in your organization can read it.</Say>
  ) : (
    <Say icon={SearchX} title={words ? `No posts match “${words}”.` : "No posts match this filter."} actions={<Button type="button" variant="outline" onClick={() => onState({ ...state, q: "", filters: {}, page: 1 })}>Show all</Button>} />
  );
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5" aria-busy={list.searching || undefined}>
      {!none && <p className="text-soft-foreground">Questions and suggestions that are not about a specific item. Everyone in your organization can read them.</p>}
      {!none && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <StreamSearch label="Search posts" value={state.q} onChange={(q) => onState({ ...state, q, page: 1 })} />
          <Button type="button" className="max-md:w-full" onClick={onWrite}><Plus aria-hidden />New post</Button>
        </div>
      )}
      {!none && <Chips label="Show" value={chosenOf(state)} onChange={(v) => onState(narrowTo(state, v))} chips={SHOWS.map(([value, label]) => ({ value, label, count: countIn(list, value) }))} />}
      <StreamBody what="The posts" read={list.read} shown={list.rows.length} total={list.total} step={50} empty={empty}>
        <ConversationList label="Posts" rows={list.rows} find={state.q} hrefOf={hrefOf} onOpen={onConversation} />
      </StreamBody>
    </div>
  );
}
