import type { PromptRow } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { subject } from "../parts/words";
import { ReadAgain, ToRead, useReading, versionsRead } from "./Reading";
import { useBulk } from "./useBulk";
import { personasOf } from "./words";

export type Approval = "approve" | "again";

const WORDS: Record<Approval, { title: string; button: string; busy: string; did: string; now: string }> = {
  approve: { title: "Approve the prompt", button: "Approve", busy: "Approving…", did: "approved", now: "is approved" },
  again: { title: "Use the prompt again", button: "Use it again", busy: "Saving…", did: "in use again", now: "is in use again" },
};

/** Who can run it once it is approved. */
function sayWho(p: PromptRow, personaOf: (name: string) => string): string {
  if (!p.enabled) return "It is turned off. Nobody can run it until you turn it on.";
  if (p.scope === "global") return "Everyone can use it, and it stands in the library.";
  if (p.scope === "persona") return `People with ${personasOf(p.personas, personaOf)} can use it, and it stands in the library.`;
  return `${p.shared_with?.length ? "Its owner and the people it is shared with" : "Only its owner"} can use it.`;
}

/** Shows the text of a prompt before it is approved, or used again after it was outdated or replaced: its owner may have changed it since. */
export function ApproveSheet({ what, row, personaOf, onClose, onDone }: { what: Approval; row: PromptRow; personaOf: (name: string) => string; onClose: () => void; onDone: () => void }) {
  const words = WORDS[what];
  const reading = useReading(row);
  const { run, busy, error, reset } = useBulk(onDone);
  const { prompt } = reading;
  const who = sayWho(prompt ?? row, personaOf);
  const approve = () => void run({ action: what, rows: [row], args: { versions: versionsRead([row], reading) }, did: words.did, said: (on) => `${subject(on)} ${words.now}. ${who}` }).catch(() => {});
  const cancel = <Button type="button" variant="outline" onClick={onClose}>Cancel</Button>;
  const same = { open: true, title: words.title, about: subject([row]), onClose, busy };
  if (reading.newer) return <ReadAgain {...same} footer={cancel} reading={reading} error={error} onGoOn={reset} />;
  return (
    <Sheet
      {...same}
      onSubmit={approve}
      failure={error && `Nothing was changed: ${error.message}`}
      footer={<>{cancel}<Button type="submit" reason={!prompt && "Its text is not here to read yet."} busy={busy && words.busy}>{words.button}</Button></>}
    >
      <p>{who}</p>
      <ToRead reading={reading} />
    </Sheet>
  );
}
