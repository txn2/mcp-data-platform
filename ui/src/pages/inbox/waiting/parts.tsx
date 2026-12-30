import { useState, type ReactNode } from "react";
import { CircleCheck, Info } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { MessageText } from "@/components/ui/discussion";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { withoutMarks } from "@/lib/discussion";
import { scanMentions } from "@/lib/mentions";
import type { Done, First } from "./useAnswer";

// The parts every row of "Waiting for you" is made of.

/** The sentence that says who wants what. The name stands out. */
export const Why = ({ who, agent = false, children }: { who: string; agent?: boolean; children: ReactNode }) => (
  <p className="wrap-anywhere">{agent && "An assistant of "}<b className="font-semibold"><bdi>{who}</bdi></b> {children}</p>
);

const LONG = 220;

/** What somebody wrote: three lines, and the rest on request. */
export function Words({ text: written }: { text: string }) {
  const text = withoutMarks(written);
  const [all, setAll] = useState(false);
  const long = text.length > LONG || text.split("\n").length > 3;
  const names = useNames(scanMentions(text).map((m) => m.email));
  return (
    <div className="grid justify-items-start">
      <blockquote className={`w-full border-l-3 pl-3 whitespace-pre-wrap wrap-anywhere text-soft-foreground ${long && !all ? "line-clamp-3" : ""}`}><MessageText text={text} names={names} /></blockquote>
      {long && <Button type="button" variant="link" className="px-0" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show less" : "Show more"}</Button>}
    </div>
  );
}

/** The start of a message in a sentence, with names in place of addresses. */
export function Quote({ text }: { text: string }) {
  const names = useNames(scanMentions(text).map((m) => m.email));
  return <>“<MessageText text={withoutMarks(text).split("\n")[0]!.slice(0, 160)} names={names} />”</>;
}

export const Small = ({ children }: { children: ReactNode }) => <p className="text-xs wrap-anywhere text-muted-foreground">{children}</p>;

export const Actions = ({ children }: { children: ReactNode }) => <div className="mt-1 flex flex-wrap items-center gap-2">{children}</div>;

/** That an answer was not saved, or that somebody else did something first. */
export function Trouble({ failure, first }: { failure: string; first: First | null }) {
  if (failure) return <Note tone="error"><b>This could not be saved.</b> {failure}</Note>;
  if (!first) return null;
  return (
    <Note tone="warn" title={first.text}>
      {first.said && <p className="whitespace-pre-wrap">“{first.said}”</p>}
      Your change was not saved. Check the latest message, then try again if needed.
    </Note>
  );
}

/** What became of a row, and the way back while there is one. */
export function Outcome({ done, onBack, onRemove }: { done: Done; onBack: () => void; onRemove: () => void }) {
  const [state, setState] = useState<"" | "busy" | string>("");
  const Icon = done.other ? Info : CircleCheck;
  const undo = () => {
    if (!done.undo || state === "busy") return;
    setState("busy");
    done.undo().then(onBack, (e: Error) => setState(e.message));
  };
  const failed = state !== "" && state !== "busy";
  return (
    <div className="grid gap-1">
      <div className="flex flex-wrap items-center gap-x-2">
        <p role="status" className="flex min-w-0 items-start gap-1.5 wrap-anywhere"><Icon aria-hidden className={`mt-0.5 size-4 shrink-0 ${done.other ? "text-muted-foreground" : "text-ok"}`} />{done.text}</p>
        {done.undo && <Button type="button" variant="link" busy={state === "busy" && "Undoing…"} onClick={undo}>Undo</Button>}
        {done.other && <Button type="button" variant="link" onClick={onRemove}>Remove from this list</Button>}
      </div>
      {failed && <p role="alert" className="text-destructive">Could not be undone: {state}</p>}
    </div>
  );
}
