import type { CollectionDraft, CollectionPageAnswer, PlacedAsset } from "@/api/portal/hooks/collectionList";
import type { AssetRow } from "@/api/portal/hooks/assetList";
import { inside, type Placed } from "@/lib/boardOrder";
import { sizeOf, titleOf, type PictureSize } from "../sizes";

/** The most of each that the server takes. */
export const MOST = { name: 255, introduction: 50_000, title: 255, text: 10_000, sections: 50, items: 100 };

export interface DraftSection {
  id: string;
  title: string;
  description: string;
}

export interface DraftItem extends Placed {
  asset_id: string;
  /** Left out where the asset is gone, or closed to the reader. */
  asset?: AssetRow;
}

/** A collection as it is being changed. Readers see none of it before it is saved. */
export interface Draft {
  name: string;
  description: string;
  size: PictureSize;
  sections: DraftSection[];
  items: DraftItem[];
}

export const draftOf = (page: CollectionPageAnswer, placed: PlacedAsset[]): Draft => ({
  name: page.name,
  description: page.description,
  size: sizeOf(page.config.thumbnail_size),
  sections: page.sections.map(({ id, title, description }) => ({ id, title, description })),
  items: placed.map((p) => ({ id: p.id, in: p.section_id, asset_id: p.asset_id, asset: p.asset })),
});

/** What is sent when it is saved: all of it, in one request. */
export const toSave = (d: Draft): CollectionDraft => ({
  name: d.name.trim(),
  description: d.description,
  config: { thumbnail_size: d.size },
  sections: d.sections.map(({ id, title, description }) => ({ title: title.trim(), description, items: inside(d.items, id).map(({ asset_id }) => ({ asset_id })) })),
});

export const isChanged = (a: Draft, b: Draft) => JSON.stringify(toSave(a)) !== JSON.stringify(toSave(b));

const characters = (text: string) => Array.from(text).length;

/** Which text is too long to be saved, by its name, or "". */
export function tooLong(d: Draft): string {
  if (characters(d.description) > MOST.introduction) return "The introduction";
  const at = d.sections.findIndex((s) => characters(s.description) > MOST.text);
  return at < 0 ? "" : `The text of “${titleOf(d.sections[at]!, at)}”`;
}

let made = 0;
/** An id for what the server has not seen yet. */
export const newId = () => `new-${++made}`;

/** With `item` where it was: before the one that followed it, if that is still there. */
export function insertAt<T extends { id: string }>(all: T[], item: T, next?: string): T[] {
  const at = next === undefined ? -1 : all.findIndex((x) => x.id === next);
  return at < 0 ? [...all, item] : [...all.slice(0, at), item, ...all.slice(at)];
}
