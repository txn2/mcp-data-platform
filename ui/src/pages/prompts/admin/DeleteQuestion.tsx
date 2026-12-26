import { useName } from "@/api/portal/hooks/names";
import type { PromptRow } from "@/api/prompts/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { nameInTitle } from "@/lib/question";
import { plural } from "@/lib/values";
import { sayLastRun } from "../list/columns";
import { PROMPTS, subject, titleOf, titlesIn } from "../parts/words";
import { useBulk } from "./useBulk";
import { personasOf } from "./words";

const forWhom = (p: PromptRow, personaOf: (name: string) => string) => {
  if (p.scope === "personal") return "";
  return ` and is for ${p.scope === "global" ? "everyone" : personasOf(p.personas, titlesIn(p, personaOf))}`;
};

function About({ rows, personaOf }: { rows: PromptRow[]; personaOf: (name: string) => string }) {
  const first = rows[0]!;
  const name = useName(first.owner) ?? first.owner;
  const runs = rows.reduce((n, r) => n + r.runs, 0);
  if (rows.length > 1) return <p>They ran {plural(runs, "time")} in all. Nobody can run them any more. This cannot be undone.</p>;
  return <p>It belongs to <bdi>{name}</bdi>{forWhom(first, personaOf)}. {runs > 0 ? `It ran ${plural(runs, "time")}, last ${sayLastRun(first)}.` : "It never ran."} Nobody can run it any more. This cannot be undone.</p>;
}

/** Asks before prompts of other people are gone. */
export function DeleteQuestion({ rows, personaOf, onClose, onDone }: { rows: PromptRow[]; personaOf: (name: string) => string; onClose: () => void; onDone: () => void }) {
  const { run } = useBulk(onDone);
  const one = rows.length === 1;
  const name = titleOf(rows[0]!);
  const remove = () => run({ action: "delete", rows, did: "deleted", said: (on) => `${subject(on)} ${on.length === 1 ? "is" : "are"} deleted` }).catch((e: Error) => { throw new Error(`Nothing was deleted: ${e.message}`); });
  return (
    <ConfirmDialog
      open
      destructive
      onOpenChange={onClose}
      title={`Delete ${one ? nameInTitle(name, "prompt") : plural(rows.length, ...PROMPTS)}?`}
      name={one ? name : undefined}
      description={<><About rows={rows} personaOf={personaOf} />{rows.some((r) => r.request) && <p>{one ? "The request for it ends too." : "Requests for them end too."}</p>}<p>To keep {one ? "it, turn it off" : "them, turn them off"} instead.</p></>}
      confirmLabel={one ? "Delete the prompt" : `Delete ${plural(rows.length, ...PROMPTS)}`}
      cancelLabel="Cancel"
      onConfirm={remove}
    />
  );
}
