import { useState } from "react";

import type { SharePersona } from "@/api/portal/hooks";
import type { PickItem } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { EMPTY_DRAFT, type Draft } from "./AddingPeople";
import { sharedWith, tooMany } from "./model";
import { idOf, itemFrom, recipientFrom } from "./recipients";
import { because } from "./usePeopleChanges";
import type { ShareData } from "./useShareData";

/** What would be lost by leaving, in words, or "" while it is little enough to do again. */
function losing({ chips, message }: Draft): string {
  const written = message.trim() !== "";
  if (chips.length < 2 && !written) return "";
  const one = chips[0]?.kind === "group" ? "persona" : "person";
  const chosen = chips.length === 0 ? "" : `the ${chips.length === 1 ? one : `${chips.length} people and personas`} you selected`;
  const all = [chosen, written && "your message"].filter(Boolean).join(" and ");
  return `${all.charAt(0).toUpperCase()}${all.slice(1)} will be lost.`;
}

/** useAdding is the people and personas being added, and the Share that adds them. */
export function useAdding(data: ShareData, personas: SharePersona[], { viewersOnly, onDone }: { viewersOnly: boolean; onDone: () => void }) {
  const [draft, setDraft] = useState<Draft>(EMPTY_DRAFT);
  const [busy, setBusy] = useState(false);
  const { chips } = draft;

  async function share() {
    if (busy || chips.length === 0 || tooMany(chips.length)) return;
    setBusy(true);
    const results = await Promise.all(
      chips.map((c) =>
        data
          .grant({
            ...(c.kind === "group" ? { shared_with_persona: c.persona } : { shared_with_email: c.email }),
            permission: c.kind === "guest" || viewersOnly ? "viewer" : draft.permission,
            notify: draft.notify,
            message: draft.message.trim(),
          })
          .then(() => ({ chip: c, error: "" }), (e: unknown) => ({ chip: c, error: because(e) })),
      ),
    );
    setBusy(false);
    const refused = results.filter((r) => r.error);
    const added = sharedWith(results.filter((r) => !r.error).map((r) => r.chip.name));
    if (added) toast({ text: added + (draft.notify ? ". They were notified." : "") });
    if (refused.length === 0) {
      setDraft(EMPTY_DRAFT);
      onDone();
      return;
    }
    setDraft({ ...draft, chips: refused.map((r) => r.chip), refused: Object.fromEntries(refused.map((r) => [r.chip.key, r.error])) });
  }

  return {
    draft, setDraft, busy, share,
    losing: busy ? "" : losing(draft),
    ids: chips.map((c) => idOf(c.key)),
    items: chips.map((c) => itemFrom(c, personas)),
    /** An address that was pasted or typed fast turns out to be someone with an account. */
    know: (key: string, name: string) => setDraft((d) => ({ ...d, chips: d.chips.map((c) => (c.key === key ? { ...c, kind: "person", name: name || c.name } : c)) })),
    pick: (items: PickItem[]) => setDraft((d) => ({ ...d, chips: items.map((i) => chips.find((c) => idOf(c.key) === i.id) ?? recipientFrom(i, personas)) })),
    drop: () => setDraft(EMPTY_DRAFT),
    failed: chips.some((c) => draft.refused[c.key]),
  };
}

export type AddingState = ReturnType<typeof useAdding>;
