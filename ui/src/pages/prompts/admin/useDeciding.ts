import { useState } from "react";

import { changedSince, type ChangedSince } from "@/api/changes";
import { useReadNames } from "@/api/portal/hooks/names";
import { decidedFirst, decidePrompt, readPrompt, useChangePrompt } from "@/api/prompts/prompts";
import type { PromptDetail } from "@/api/prompts/types";
import { toast } from "@/lib/toast";
import { quoted, titleOf } from "../parts/words";
import { sayStopped } from "./words";

interface Answer {
  prompt: PromptDetail;
  approve: boolean;
  reason?: string;
}

const versionOf = (p: PromptDetail) => (p.request?.kind === "text" ? (p.request.version ?? p.waiting?.version) : undefined);

function sayDone({ prompt: p, approve }: Answer): string {
  const name = quoted(titleOf(p));
  if (!approve) return `The request for ${name} is refused`;
  const stopped = sayStopped(p);
  if (p.request?.kind === "text") return stopped ? `The new text of ${name} is approved. ${stopped}` : `The new text of ${name} is in use`;
  return `${name} is in the library${stopped && `. ${stopped}`}`;
}

/**
 * Who changed the prompt since it was read, when that is why an answer was
 * refused. The text that was read may also be settled with nobody named, while
 * another one waits in its place.
 */
async function changedNow(error: unknown, id: string): Promise<ChangedSince | null> {
  const since = changedSince(error);
  const first = decidedFirst(error);
  if (since || !first || first.by) return since;
  return (await readPrompt(id, true).catch(() => undefined))?.request ? {} : null;
}

/** Answers requests, one after another. `onDone` goes to the next and says whether there was one. */
export function useDeciding(onDone: (id: string) => boolean) {
  const [failed, setFailed] = useState("");
  const [since, setSince] = useState<ChangedSince | null>(null);
  const readNames = useReadNames();
  const decide = useChangePrompt(({ prompt, approve, reason }: Answer) => decidePrompt(prompt.id, { approve, reason, version: versionOf(prompt) }, prompt.base_version));
  const finish = (id: string, said: string) => toast({ text: `${said}. ${onDone(id) ? "This is the next request." : "No more requests in this list."}` });
  const answer = async (a: Answer) => {
    setFailed("");
    setSince(null);
    try {
      await decide.mutateAsync(a);
      finish(a.prompt.id, sayDone(a).replace(/\.$/, ""));
    } catch (error) {
      const changed = await changedNow(error, a.prompt.id);
      setSince(changed);
      const first = decidedFirst(error);
      if (changed || !first) throw error;
      const by = first.by ?? "";
      const who = (await readNames(by ? [by] : []))[by.toLowerCase()] ?? (by || "Somebody");
      finish(a.prompt.id, `${who} ${first.approved ? "approved" : "refused"} ${quoted(titleOf(a.prompt))} a moment ago, before you${a.reason ? ". Your reason was not sent" : ""}`);
    }
  };
  return {
    busy: decide.isPending,
    failed,
    /** Who changed the prompt while its request was read, when that is why an answer was refused. */
    since,
    clear: () => { setFailed(""); setSince(null); },
    approve: (prompt: PromptDetail) => void answer({ prompt, approve: true }).catch((e: Error) => setFailed(e.message)),
    refuse: (prompt: PromptDetail, reason: string) => answer({ prompt, approve: false, reason }),
  };
}

export type Deciding = ReturnType<typeof useDeciding>;
