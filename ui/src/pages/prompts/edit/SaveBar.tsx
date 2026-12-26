import { Copy } from "lucide-react";

import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { copyText } from "@/lib/copyLink";
import type { About, PromptWriting } from "./usePromptWriting";

const NOTHING = "No changes";

function sayState({ busy, dirty }: PromptWriting, fresh: boolean): string {
  if (busy) return "";
  if (dirty) return "Unsaved changes. A copy is kept in this browser";
  return fresh ? "" : NOTHING;
}

/** Who can use a new prompt of an administrator once it is made. */
function sayUse({ value: { scope, enabled } }: PromptWriting): string {
  if (!enabled) return "The prompt will be turned off.";
  if (scope === "personal") return "Available only to the owner.";
  return scope === "global" ? "Available to everyone immediately." : "Available to people with the selected personas immediately.";
}

function sayButton({ failure }: PromptWriting, fresh: boolean): string {
  if (failure) return "Try again";
  return fresh ? "Create prompt" : "Save";
}

function NotSaved({ failure }: PromptWriting) {
  if (!failure) return null;
  return <Note tone="error" title="Your changes could not be saved">{failure.refused ? "You no longer have permission to edit this prompt. Copy your text before you leave." : <>{failure.why} Your text is kept.</>}</Note>;
}

/** The main button. Not while something is asked first, and not where the answer would be no again. */
function Main({ writing, fresh }: { writing: PromptWriting; fresh: boolean }) {
  const { failure, clash, busy, value } = writing;
  if (failure?.refused) return <Button type="button" variant="outline" onClick={() => copyText(value.text, "The text")}><Copy aria-hidden />Copy text</Button>;
  return clash ? null : <Button type="submit" reason={!fresh && !writing.dirty ? NOTHING : undefined} busy={busy && "Saving…"}>{sayButton(writing, fresh)}</Button>;
}

/** Save and Cancel, which stay in view under a long text. */
export function SaveBar({ about: { saved, admin }, writing }: { about: About; writing: PromptWriting }) {
  const fresh = !saved;
  return (
    <div data-slot="save-bar" className="sticky -bottom-3 z-10 -mx-3 grid gap-2 border-t bg-background px-3 py-2.5 sm:-bottom-6">
      <NotSaved {...writing} />
      <div className="flex flex-wrap items-center gap-2">
        <Main writing={writing} fresh={fresh} />
        <Button type="button" variant="outline" onClick={writing.cancel}>Cancel</Button>
        <span role="status" className="text-muted-foreground max-md:text-xs">{sayState(writing, fresh)}</span>
        {fresh && admin && !writing.busy && <span className="text-muted-foreground max-md:text-xs">{sayUse(writing)}</span>}
      </div>
    </div>
  );
}
