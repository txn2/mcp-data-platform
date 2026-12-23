import type { CollectionConfig, CollectionSection } from "@/api/portal/types";

export interface SectionDraft {
  id: string;
  title: string;
  description: string;
  items: ItemDraft[];
}

export interface ItemDraft {
  id: string;
  asset_id: string;
  assetName?: string;
  assetContentType?: string;
}

let draftIdCounter = 0;
export function draftId() {
  return `draft-${++draftIdCounter}`;
}

/** sectionDrafts is the stored sections as the editor holds them. */
export function sectionDrafts(sections: CollectionSection[] | undefined): SectionDraft[] {
  return (sections ?? []).map((s) => ({
    id: s.id || draftId(),
    title: s.title,
    description: s.description,
    items: (s.items ?? []).map((item) => ({
      id: item.id || draftId(),
      asset_id: item.asset_id,
      assetName: item.asset_name,
      assetContentType: item.asset_content_type,
    })),
  }));
}

/** collectionBody is what one save of the editor sends: every part of it. */
export function collectionBody(form: { name: string; description: string; config: CollectionConfig; sections: SectionDraft[] }) {
  return {
    name: form.name,
    description: form.description,
    config: form.config,
    sections: form.sections.map((s) => ({
      title: s.title,
      description: s.description,
      items: s.items.map((item) => ({ asset_id: item.asset_id })),
    })),
  };
}
