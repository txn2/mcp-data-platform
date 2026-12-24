import { useDeferredValue, useRef, useState, type RefObject } from "react";

import type { SharePersona } from "@/api/portal/hooks";
import type { Share } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { LoadingRows, Note } from "@/components/ui/say";
import { useRowCursor } from "@/lib/accessCursor";
import { plain } from "@/lib/picker";
import { plural } from "@/lib/values";
import { recipientKey, recipientOf } from "./model";
import { useNamesFound } from "./recipients";
import { GrantRow, OwnerRow, type Reader, type RowActions } from "./ShareRow";

export { usePerson } from "./usePerson";

const MANY = 8;
const FIRST = 6;

interface Props extends RowActions {
  owner: { email: string; you: boolean } | undefined;
  grants: Share[];
  personas: SharePersona[];
  now: number;
  by: Reader;
  /** The ones a change is being saved for, by recipient. */
  busy: Record<string, string>;
  /** What came of the last change that was refused. */
  failure: string;
  /** What to say with nobody added: a link may still let people in. */
  alone: string;
  loading: boolean;
  failed: boolean;
  onRetry: () => void;
}

/**
 * PeopleWithAccess lists who can open the item by name: the owner, then each
 * person and persona in the order they were added, each with what they can do.
 */
export function PeopleWithAccess(props: Props) {
  const { grants, owner, loading, failed } = props;
  const section = useRef<HTMLElement>(null);
  const personas = grants.filter((g) => g.shared_with_persona).length;
  const people = grants.length - personas + (owner ? 1 : 0);
  return (
    <section ref={section} aria-labelledby="share-people-label" className="grid min-w-0 grid-cols-[minmax(0,1fr)] gap-1.5">
      <div className="flex flex-wrap items-baseline justify-between gap-x-2">
        <h3 id="share-people-label" data-access-start tabIndex={-1} className="text-base font-semibold outline-none">People with access</h3>
        {grants.length > 0 && !loading && !failed && (
          <span className="text-xs text-muted-foreground">{[plural(people, "person", "people"), personas > 0 && plural(personas, "persona")].filter(Boolean).join(", ")}</span>
        )}
      </div>
      {loading ? <div role="status" aria-label="Loading people with access"><LoadingRows rows={3} /></div> : failed ? <Unread onRetry={props.onRetry} /> : <People {...props} section={section} />}
    </section>
  );
}

function Unread({ onRetry }: { onRetry: () => void }) {
  return (
    <Note tone="error">
      <p className="mb-2">The list of people could not be loaded, so you cannot see who has access right now. Nobody’s access has changed.</p>
      <Button type="button" variant="outline" onClick={onRetry}>Try again</Button>
    </Note>
  );
}

/** usePeopleFound is the grants whose person, persona or address fits a text. The names are the directory's. */
function usePeopleFound(grants: Share[], personas: SharePersona[], text: string): Share[] {
  const typed = plain(useDeferredValue(text));
  const named = useNamesFound(typed);
  if (!typed) return grants;
  const persona = (name: string) => personas.find((p) => p.name === name)?.display_name ?? "";
  return grants.filter((g) => plain(`${recipientOf(g)} ${persona(g.shared_with_persona ?? "")}`).includes(typed) || named.has(recipientOf(g).toLowerCase()));
}

function Nobody({ text, alone }: { text: string; alone: string }) {
  return <p role="status" className="py-2 text-muted-foreground">{text ? `Nobody with access matches “${text.slice(0, 60)}”. A person may still have access through a persona.` : alone}</p>;
}

/** A long list starts with a few and a box to find the others in. */
function useShown(grants: Share[], personas: SharePersona[]) {
  const [text, setText] = useState("");
  const [all, setAll] = useState(false);
  const found = usePeopleFound(grants, personas, text);
  const big = grants.length > MANY || text !== "";
  const short = big && !all && !text;
  return { text, setText, setAll, found, big, short, rows: short ? found.slice(0, FIRST) : found };
}

function People(props: Props & { section: RefObject<HTMLElement | null> }) {
  const { owner, grants, personas, busy, failure, alone, section } = props;
  const { text, setText, setAll, found, big, short, rows } = useShown(grants, personas);
  const mark = useRowCursor(section, found.map(recipientKey), busy);
  const showAll = () => {
    setAll(true);
    section.current?.querySelector<HTMLElement>("input")?.focus();
  };
  return (
    <>
      {big && <Input type="search" aria-label="Find someone who has access" placeholder="Find someone who has access" value={text} onChange={(e) => setText(e.target.value)} />}
      {failure && <Note tone="error" title="It was not saved.">{failure}</Note>}
      <ul className="grid min-w-0 grid-cols-[minmax(0,1fr)]">
        {owner && !text && <OwnerRow {...owner} />}
        {rows.map((g) => <Row key={recipientKey(g)} {...props} share={g} mark={mark} />)}
      </ul>
      {found.length === 0 && <Nobody text={text} alone={alone} />}
      {short && <Button type="button" variant="link" className="justify-self-start px-0" onClick={showAll}>Show all {grants.length + (owner ? 1 : 0)}</Button>}
    </>
  );
}

/** A row that remembers where the cursor was before it changes or goes. */
function Row({ share, mark, personas, now, by, busy, onRole, onRemove }: Props & { share: Share; mark: (key: string) => void }) {
  const key = recipientKey(share);
  const marked = <A extends unknown[]>(run: (...args: A) => void) => (...args: A) => {
    mark(key);
    run(...args);
  };
  return <GrantRow {...{ share, personas, now, by }} busy={key in busy} onRole={marked(onRole)} onRemove={marked(onRemove)} />;
}
