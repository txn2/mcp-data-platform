import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { findVersions } from "@/api/automations/versions";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount, sayDateAndHour } from "@/lib/values";
import type { One } from "../page/useOne";
import { sayChange } from "./versionWords";

/** Chooses any version to compare with. */
export function AnotherSheet({ one: { id }, not, onChoose, onClose }: { one: One; not: number; onChoose: (version: number) => void; onClose: () => void }) {
  const [item, setItem] = useState<PickItem | null>(null);
  const qc = useQueryClient();
  const source: PickSource = {
    word: ["version", "versions"],
    placeholder: "Search by words, person, day or number",
    search: async (q, signal) => {
      const found = await findVersions(qc, id, q, signal);
      return {
        items: found.items.filter((v) => v.version !== not).map((v) => ({ id: String(v.version), name: `Version ${sayCount(v.version)}`, detail: `${sayDateAndHour(new Date(v.saved_at))}. ${sayChange(v)}` })),
        total: found.total,
      };
    },
  };
  const send = () => {
    if (!item) return;
    onClose();
    onChoose(Number(item.id));
  };
  return (
    <Sheet open kind="small" title="Compare with another version" about={`Version ${sayCount(not)}`} dirty={false} onClose={onClose} onSubmit={send} footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit">Compare</Button></>}>
      <PickOneField label="Version" required missing="Choose a version." source={source} known={item ? [item] : []} value={item?.id ?? null} onChange={(_, chosen) => setItem(chosen)} />
    </Sheet>
  );
}
