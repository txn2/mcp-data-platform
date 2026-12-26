import { useState } from "react";
import { MessageSquareText } from "lucide-react";

import { findPrompts } from "@/api/prompts/prompts";
import type { PromptRow } from "@/api/prompts/types";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import { sayPerson } from "@/lib/person";
import type { PickItem, PickSource } from "@/lib/picker";
import { quoted, STATUS, subject, titleOf } from "../parts/words";
import { useBulk } from "./useBulk";
import { sayPeople } from "./words";

/** Why a prompt cannot take the place of the old one. */
function whyNot(old: PromptRow, p: PromptRow): string | undefined {
  if (p.id === old.id) return "This is the prompt being replaced";
  if (p.status !== "approved") return `${STATUS[p.status]}. Select an approved prompt`;
  if (!p.enabled) return "Turned off";
  return p.scope === "personal" && !(old.scope === "personal" && old.owner === p.owner) ? "Available only to its owner" : undefined;
}

const source = (old: PromptRow, personaOf: (name: string) => string): PickSource => ({
  word: ["prompt", "prompts"],
  placeholder: "Search prompts",
  search: async (text, signal) => {
    const { items, total } = await findPrompts(text, true, signal);
    const mine = items.filter((p) => !p.system);
    return { total: total - (items.length - mine.length), items: mine.map((p) => ({ id: p.id, name: titleOf(p), detail: `${sayPerson("", p.owner)}, ${sayPeople(p, personaOf)}`, icon: MessageSquareText, reason: whyNot(old, p) })) };
  },
});

/** Names the prompt that takes the place of this one. */
export function ReplaceSheet({ row, personaOf, onClose, onDone }: { row: PromptRow; personaOf: (name: string) => string; onClose: () => void; onDone: () => void }) {
  const [by, setBy] = useState<PickItem | null>(null);
  const { run, busy, error } = useBulk(onDone);
  const save = () => {
    if (by) void run({ action: "replace", rows: [row], args: { by: by.id }, did: "replaced", said: (on) => `${subject(on)} was replaced by ${quoted(by.name)}` }).catch(() => {});
  };
  const help = `${row.scope === "personal" ? "The old prompt links to the new one." : "The old prompt is removed from the library and links to the new one."}${row.request ? " Its open request is closed." : ""}`;
  return (
    <Sheet
      open
      kind="small"
      title="Replace prompt"
      about={subject([row])}
      onClose={onClose}
      dirty={by !== null}
      busy={busy}
      onSubmit={save}
      failure={error && `The prompt could not be replaced: ${error.message}`}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Saving…"}>Replace</Button></>}
    >
      <PickOneField label="Replacement" required missing="Select a prompt." help={help} source={source(row, personaOf)} value={by?.id ?? null} onChange={(_, item) => setBy(item)} />
    </Sheet>
  );
}
