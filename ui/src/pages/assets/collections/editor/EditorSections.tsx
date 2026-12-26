import { useState } from "react";
import { CircleAlert } from "lucide-react";

import type { AssetRow } from "@/api/portal/hooks/assetList";
import { contentTypeIcon } from "@/components/ContentTypeBadge";
import { Sections, type SectionChanges, type SectionItem } from "@/components/ui/board-sections";
import { TextField } from "@/components/ui/text-field";
import type { Move } from "@/lib/boardMoves";
import { inside, put } from "@/lib/boardOrder";
import { toastWithUndo } from "@/api/changes";
import { plural } from "@/lib/values";
import { AssetThumb } from "../../parts/AssetThumb";
import { kindWord, statusWord } from "../../parts/words";
import { titleOf } from "../sizes";
import { AddAssets } from "./AddAssets";
import { insertAt, MOST, newId, type Draft, type DraftItem, type DraftSection } from "./draft";
import { TextPart } from "./TextPart";

type Change = (change: (draft: Draft) => Draft) => void;

interface Props {
  draft: Draft;
  onDraft: Change;
  /** Who else can open the collection, or "". */
  reach: string;
  onLook: (item: string) => void;
  onSave: () => void;
}

const about = (a: AssetRow) => [kindWord(a.kind_label), a.status && a.status.value !== "published" && statusWord(a.status.value), !a.mine && a.owner_email].filter(Boolean).join(" · ");

const itemOf = ({ id, in: where, asset }: DraftItem): SectionItem => {
  if (!asset) return { id, in: where, title: "Asset not available", kind: "It was deleted or is not shared with you.", icon: CircleAlert, closed: true };
  return { id, in: where, title: asset.name, kind: about(asset), icon: contentTypeIcon(asset.content_type), picture: <AssetThumb asset={asset} className="aspect-16/9 w-16 shrink-0 rounded-sm border [&>svg]:size-4" /> };
};

/** The changes to the order. Each is done at once in the draft, and can be taken back. */
function changesOf({ sections, items }: Draft, onDraft: Change, onAdd: (section: string) => void): SectionChanges {
  const move = async ({ id, to }: Move) => {
    const item = items.find((x) => x.id === id);
    if (item && item.in !== to.in && inside(items, to.in).some((x) => x.asset_id === item.asset_id)) throw new Error("This asset is already in that section.");
    onDraft((d) => ({ ...d, items: put(d.items, id, to) }));
  };
  return {
    addWord: "Add assets",
    most: { sections: MOST.sections, items: MOST.items },
    onAdd,
    onMove: move,
    onMoveSection: async ({ id, to }) => onDraft((d) => ({ ...d, sections: put(d.sections.map((s) => ({ ...s, in: "" })), id, to).map(({ in: _, ...s }) => s) })),
    onAddSection: (after) => {
      const id = newId();
      const next = after && sections[sections.findIndex((s) => s.id === after) + 1]?.id;
      onDraft((d) => ({ ...d, sections: insertAt(d.sections, { id, title: "", description: "" }, next) }));
      return id;
    },
    onTakeOut: async (id) => {
      const at = items.findIndex((x) => x.id === id);
      const [item, next] = [items[at]!, items[at + 1]?.id];
      onDraft((d) => ({ ...d, items: d.items.filter((x) => x.id !== id) }));
      return () => onDraft((d) => ({ ...d, items: insertAt(d.items, item, next) }));
    },
    onRemoveSection: async (id) => {
      const at = sections.findIndex((s) => s.id === id);
      const [section, next, held] = [sections[at]!, sections[at + 1]?.id, inside(items, id)];
      onDraft((d) => ({ ...d, sections: d.sections.filter((s) => s.id !== id), items: d.items.filter((x) => x.in !== id) }));
      return () => onDraft((d) => ({ ...d, sections: insertAt(d.sections, section, next), items: [...d.items, ...held] }));
    },
  };
}

function Fields({ section, name, onChange, onSave }: { section: DraftSection; name: string; onChange: (part: Partial<DraftSection>) => void; onSave: () => void }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-2 pb-1">
      <TextField label="Section title" max={MOST.title} value={section.title} onChange={(title) => onChange({ title })} />
      <TextPart label="Section description" noun="text" of={name} value={section.description} max={MOST.text} onChange={(description) => onChange({ description })} onSave={onSave} />
    </div>
  );
}

/** The sections of a collection and the assets in them, for whoever puts them in order. */
export function EditorSections({ draft, onDraft, reach, onLook, onSave }: Props) {
  const [adding, setAdding] = useState<string | null>(null);
  const named = draft.sections.map((s, i) => ({ section: s, title: titleOf({ title: s.title.trim() }, i) }));
  const target = named.find((n) => n.section.id === adding);
  const add = (assets: AssetRow[]) => {
    const added = assets.map((asset): DraftItem => ({ id: newId(), in: adding!, asset_id: asset.id, asset }));
    onDraft((d) => ({ ...d, items: [...d.items, ...added] }));
    setAdding(null);
    const ids = new Set(added.map((x) => x.id));
    toastWithUndo(`${plural(added.length, "asset")} added to “${target!.title}”`, async () => onDraft((d) => ({ ...d, items: d.items.filter((x) => !ids.has(x.id)) })), () => {});
  };
  return (
    <>
      <Sections
        heading="Sections"
        sections={named.map(({ section, title }) => ({
          id: section.id,
          title,
          body: <Fields section={section} name={title} onSave={onSave} onChange={(part) => onDraft((d) => ({ ...d, sections: d.sections.map((s) => (s.id === section.id ? { ...s, ...part } : s)) }))} />,
        }))}
        items={draft.items.map(itemOf)}
        onOpen={onLook}
        changes={changesOf(draft, onDraft, setAdding)}
      />
      {target && <AddAssets section={target.title} here={new Set(inside(draft.items, target.section.id).map((x) => x.asset_id))} reach={reach} onAdd={add} onClose={() => setAdding(null)} />}
    </>
  );
}
