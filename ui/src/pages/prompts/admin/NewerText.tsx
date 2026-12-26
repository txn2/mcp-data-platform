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
  if (!name) return `${what} is available.`;
  return <><bdi>{name}</bdi> saved {what.charAt(0).toLowerCase() + what.slice(1)}{at && <> <When at={at} className={IN_LINE} /></>}.</>;
}

/** Says that the request or the prompt changed while it was read, and shows what is new. */
export function NewerText({ about = "request", before, now, since, onGoOn }: { about?: "request" | "prompt"; before: PromptDetail; now: PromptDetail; since: ChangedSince | null; onGoOn: () => void }) {
  const [was, is] = about === "request" ? [askedText(before), askedText(now)] : [before, now];
  const newText = was.content !== is.content;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div role="alert">
        <Note tone="warn" title={<Since by={now.waiting?.author} {...since} what={newText ? "A newer version" : `A newer version of this ${about}`} />}>
          {about === "request" ? "Your decision was not saved." : "Your change was not saved."} {newText ? "Review the changes, then decide again." : "Review it, then decide again."}
        </Note>
      </div>
      {newText && (
        <section className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
          <h3 className="font-semibold">Changes since you opened it</h3>
          <CompareText label="Changes since you opened it" before={was.content} after={is.content} />
        </section>
      )}
      <Button type="button" className="justify-self-start" onClick={onGoOn}>{newText ? "Continue with the new version" : `Reload the ${about}`}</Button>
    </div>
  );
}
