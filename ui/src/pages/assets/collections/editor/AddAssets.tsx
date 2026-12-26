import { useState } from "react";

import { findAssets, type AssetRow } from "@/api/portal/hooks/assetList";
import { contentTypeIcon } from "@/components/ContentTypeBadge";
import { Button } from "@/components/ui/button";
import { PickManyField } from "@/components/ui/picker";
import { Sheet } from "@/components/ui/sheet";
import type { PickItem } from "@/lib/picker";
import { plural, sayWhen } from "@/lib/values";
import { kindWord } from "../../parts/words";
import { MOST } from "./draft";

interface Found extends PickItem {
  asset: AssetRow;
}

const itemOf = (asset: AssetRow, here: Set<string>): Found => ({
  id: asset.id,
  name: asset.name,
  detail: [kindWord(asset.kind_label), asset.projects?.[0]?.name, asset.mine ? "Yours" : asset.owner_email, sayWhen(new Date(asset.updated_at))].filter(Boolean).join(" · "),
  icon: contentTypeIcon(asset.content_type),
  reason: here.has(asset.id) ? "Already in this section" : undefined,
  asset,
});

/** Finds assets, several at once, and puts them into one section. */
export function AddAssets({ section, here, reach, onAdd, onClose }: {
  section: string;
  /** The assets that are in it now. */
  here: Set<string>;
  /** Who else can open the collection, and so the assets that are added: "5 people". */
  reach: string;
  onAdd: (assets: AssetRow[]) => void;
  onClose: () => void;
}) {
  const [chosen, setChosen] = useState<Found[]>([]);
  const room = MOST.items - here.size;
  const over = chosen.length - room;
  return (
    <Sheet
      open
      title="Add assets"
      about={`To “${section}”`}
      dirty={chosen.length > 0}
      onClose={onClose}
      onSubmit={() => onAdd(chosen.map((c) => c.asset))}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" reason={over > 0 && `There is room for ${plural(room, "more asset")}.`}>Add to section</Button></>}
    >
      <PickManyField
        label="Assets"
        required
        missing="Choose an asset."
        error={over > 0 ? `A section can have ${MOST.items} assets. There is room for ${room} more.` : undefined}
        source={{
          word: ["asset", "assets"],
          placeholder: "Search assets by name, project or tag",
          search: async (text, signal) => {
            const found = await findAssets(text, signal);
            return { items: found.items.map((a) => itemOf(a, here)), total: found.total };
          },
        }}
        known={chosen}
        value={chosen.map((c) => c.id)}
        onChange={(_, items) => setChosen(items as Found[])}
      />
      {reach && <p className="text-muted-foreground">{reach} can open this collection. After you save, they can also open the assets you add.</p>}
    </Sheet>
  );
}
