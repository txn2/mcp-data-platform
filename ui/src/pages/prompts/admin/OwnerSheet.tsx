import { useState } from "react";

import { useName } from "@/api/portal/hooks/names";
import type { PromptRow } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { usePeopleSource } from "@/lib/pickerPeople";
import { quoted, subject } from "../parts/words";
import { useBulk } from "./useBulk";

/** The people who would lose a prompt of their own with its owner. */
const losing = (rows: PromptRow[]) => [...new Set(rows.filter((r) => r.scope === "personal" && !r.owner_left).map((r) => r.owner))];

/** Gives prompts to somebody else, who looks after them from then on. */
export function OwnerSheet({ rows, onClose, onDone }: { rows: PromptRow[]; onClose: () => void; onDone: () => void }) {
  const [to, setTo] = useState<PickItem | null>(null);
  const [keep, setKeep] = useState(true);
  const { run, busy, error } = useBulk(onDone);
  const one = rows.length === 1;
  const people = usePeopleSource();
  const lose = losing(rows);
  const items = people.items?.map((p) => (rows.every((r) => r.owner.toLowerCase() === p.id) ? { ...p, reason: "Owner now" } : p));
  const save = () => {
    if (!to) return;
    const args = { owner: to.id, keep_access: keep };
    void run({ action: "owner", rows, args, did: one ? "changed" : "given to the new owner", said: (on) => `${subject(on)} ${on.length === 1 ? "belongs" : "belong"} to ${quoted(to.name)} now` }).catch(() => {});
  };
  return (
    <Sheet
      open
      kind="small"
      title="Change the owner"
      about={subject(rows)}
      onClose={onClose}
      dirty={to !== null}
      busy={busy}
      onSubmit={save}
      failure={error && `The owner was not changed: ${error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Changing…"}>Change the owner</Button></>}
    >
      <PickOneField label="New owner" required missing="Choose a person." help={`The owner looks after ${one ? "it" : "them"} and can change ${one ? "it" : "them"}.`} source={{ ...people, items }} value={to?.id ?? null} onChange={(_, item) => setTo(item)} />
      {lose.length > 0 && <Keep owners={lose} one={one} value={keep} onChange={setKeep} />}
    </Sheet>
  );
}

function Keep({ owners, one, value, onChange }: { owners: string[]; one: boolean; value: boolean; onChange: (keep: boolean) => void }) {
  const name = useName(owners[0]) ?? owners[0];
  return <CheckField label={owners.length === 1 ? `${name} can still run ${one ? "it" : "them"}` : "The present owners can still run them"} help="It is shared with them. Without this, they lose it." value={value} onChange={onChange} />;
}
