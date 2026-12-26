import { useMemo, useState } from "react";

import { toastWithUndo } from "@/api/changes";
import { changePageRefs, usePagesRefresh } from "@/api/portal/hooks/pages";
import { PickManyField } from "@/components/ui/picker";
import { plural } from "@/lib/values";
import { itemSource } from "../graph/itemSource";
import { SmallForm } from "../parts/sending";

/** Adds what the page is about and does not say in its text. */
export function AddRefs({ page, has, room, onClose }: { page: string; has: Set<string>; room: number; onClose: () => void }) {
  const [chosen, setChosen] = useState<string[]>([]);
  const refresh = usePagesRefresh();
  const own = `mcp:knowledge_page:${page}`;
  const source = useMemo(() => itemSource((ref) => (ref === own ? "This page" : has.has(ref) ? "Here already" : undefined)), [has, own]);
  const send = async () => {
    if (chosen.length === 0) throw new Error("Choose what it refers to first.");
    const done = await changePageRefs(page, { add: chosen });
    await refresh();
    toastWithUndo(`${plural(done.add.length, "reference")} added`, () => changePageRefs(page, { remove: done.add }), () => void refresh());
  };
  return (
    <SmallForm title="What does it refer to?" about="Links in the text are listed automatically. Add other related items here." dirty={chosen.length > 0} label="Add" doing="Adding…" failed="It was not added" onSend={send} onClose={onClose}>
      <PickManyField label="Tables, assets, pages and more" required empty="Choose what it refers to" max={room} source={source} value={chosen} onChange={setChosen} />
    </SmallForm>
  );
}
