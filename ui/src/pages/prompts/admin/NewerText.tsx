import { useState } from "react";

import type { ChangedSince } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import type { PromptDetail } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { IN_LINE } from "@/components/ui/in-text";
import { CompareText } from "@/components/ui/compare";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";

/** The text that a request is about: the one that waits, or that of the prompt. */
function askedText(p: PromptDetail) {
  const waits = p.request?.kind === "text" ? p.waiting : undefined;
  return { content: waits?.content ?? p.content, values: waits?.arguments ?? p.arguments };
}

const asked = (p: PromptDetail) => JSON.stringify([askedText(p), p.request?.kind, p.request?.personas]);

type Differ = (read: PromptDetail, now: PromptDetail) => boolean;

const otherRequest: Differ = (read, now) => now.request !== undefined && asked(read) !== asked(now);
/** The text in use is another one, whatever is asked about it. */
export const otherText: Differ = (read, now) => JSON.stringify([read.content, read.arguments]) !== JSON.stringify([now.content, now.arguments]);

/**
 * What the person has in front of them. When the page reads the prompt again
 * and it says something else by then, that stands aside as `newer` until
 * they go on to it: nobody approves a text that changed under their hand.
 */
export function useRead(now: PromptDetail | undefined, other: Differ = otherRequest) {
  const [read, setRead] = useState(now);
  const goesOn = !read || !now || !other(read, now);
  if (goesOn && now && now !== read) setRead(now);
  return { prompt: goesOn ? (now ?? read) : read, newer: goesOn ? undefined : now, goOn: () => setRead(now) };
}

function Since({ by, at, what }: ChangedSince & { what: string }) {
  const name = useName(by) ?? by;
  if (!name) return `There is ${what}.`;
  return <><bdi>{name}</bdi> saved {what}{at && <> <When at={at} className={IN_LINE} /></>}.</>;
}

/** Says that the request or the prompt changed while it was read, and shows what is new. */
export function NewerText({ about = "request", before, now, since, onGoOn }: { about?: "request" | "prompt"; before: PromptDetail; now: PromptDetail; since: ChangedSince | null; onGoOn: () => void }) {
  const [was, is] = about === "request" ? [askedText(before), askedText(now)] : [before, now];
  const newText = was.content !== is.content;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div role="alert">
        <Note tone="warn" title={<Since by={now.waiting?.author} {...since} what={newText ? "a newer text" : `a change of this ${about}`} />}>
          {about === "request" ? "Nothing was decided." : "Nothing was changed."} {newText ? "Read what is new, then decide again." : "Read it again, then decide."}
        </Note>
      </div>
      {newText && (
        <section className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
          <h3 className="font-semibold">What is new since you read it</h3>
          <CompareText label="What is new since you read it" before={was.content} after={is.content} />
        </section>
      )}
      <Button type="button" className="justify-self-start" onClick={onGoOn}>{newText ? "Go on with the newer text" : `Read the ${about} again`}</Button>
    </div>
  );
}
