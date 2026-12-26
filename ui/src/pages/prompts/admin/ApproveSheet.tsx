import type { PromptRow } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { subject } from "../parts/words";
import { ReadAgain, ToRead, useReading, versionsRead } from "./Reading";
import { useBulk } from "./useBulk";
import { personasOf } from "./words";

export type Approval = "approve" | "again";

const WORDS: Record<Approval, { title: string; button: string; busy: string; did: string; now: string }> = {
  approve: { title: "Approve prompt", button: "Approve", busy: "Approving…", did: "approved", now: "was approved" },
  again: { title: "Reactivate prompt", button: "Reactivate", busy: "Saving…", did: "reactivated", now: "was reactivated" },
};

/** Who can run it once it is approved. */
function sayWho(p: PromptRow, personaOf: (name: string) => string): string {
  if (!p.enabled) return "The prompt is turned off. It cannot be run until you turn it on.";
  if (p.scope === "global") return "It is available to everyone in the library.";
  if (p.scope === "persona") return `It is available in the library to people with ${personasOf(p.personas, personaOf)}.`;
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
      failure={error && `The change could not be saved: ${error.message}`}
      footer={<>{cancel}<Button type="submit" reason={!prompt && "The text is still loading."} busy={busy && words.busy}>{words.button}</Button></>}
    >
      <p>{who}</p>
      <ToRead reading={reading} />
    </Sheet>
  );
}
