import type { CollectionRow } from "@/api/portal/hooks/collectionList";
import type { SharedWith } from "@/api/portal/hooks/assetList";
import type { Collection, CollectionSection, SharePermission } from "@/api/portal/types";
import { ago, allAssets, assetNamed, factsFor, kindOf, ME, PEOPLE } from "./assetStore";
import { mockAllCollections, mockSharedCollections } from "./collections";

// Every collection of the mock portal, one object each: what a route changes,
// all of them show.

const HOUR = 3_600_000;
const NAMES = ["Monday pack", "Store opening", "Returns", "Regional review", "Photos of the stores", "Board meeting", "Stock check", "Spring sale"];
const LONGEST = "Everything the regional managers asked for before the meeting in Harbor Street: weekly sales, returns, stock, visits and the plan of each store, with the numbers of the same weeks of the two years before";

const item = (section: string, asset: string, position: number) => ({ id: `${section}-i${position}`, section_id: section, asset_id: asset, position, created_at: ago(200 * HOUR) });

function made(i: number): Collection {
  const mine = i % 3 !== 1;
  const id = `col-gen-${String(i).padStart(2, "0")}`;
  const size = i === 5 ? 0 : i === 6 ? 180 : 3 + (i % 9);
  const gen = allAssets.filter((a) => a.id.startsWith("gen-"));
  const titles = ["Sales", "Stores", "Stock"].slice(0, 1 + (i % 3));
  const sections: CollectionSection[] = titles.map((title, s) => {
    const section = `${id}-s${s}`;
    const items = Array.from({ length: size }, (_, n) => n).filter((n) => n % titles.length === s).map((n, at) => item(section, gen[(i * 5 + n) % gen.length]!.id, at));
    return { id: section, collection_id: id, title, description: s === 0 ? "The numbers of the last full week." : "", position: s, items, created_at: ago(300 * HOUR) };
  });
  return {
    id,
    owner_id: mine ? "user-sarah" : `user-${i}`,
    owner_email: mine ? ME : PEOPLE[i % PEOPLE.length]!,
    name: i === 3 ? LONGEST : `${NAMES[i % NAMES.length]}${i >= NAMES.length ? `, ${2026 - Math.floor(i / NAMES.length)}` : ""}`,
    description: i % 3 === 0 ? "" : "What the meeting on Monday needs, in the order it is discussed.",
    config: { thumbnail_size: "medium" },
    sections,
    created_at: ago((i + 30) * 26 * HOUR),
    updated_at: ago((i + 3) * 17 * HOUR),
  };
}

const shared = mockSharedCollections.map((s) => s.collection);
const others = mockAllCollections.filter((c) => !/^col-0/.test(c.id));

export const allCollections: Collection[] = [...mockAllCollections, ...shared, ...Array.from({ length: 58 }, (_, i) => made(i))];

export interface CollectionFacts {
  mine: boolean;
  permission: "owner" | SharePermission;
  starred: boolean;
  shared?: SharedWith;
  owner_state: "person" | "left" | "key";
  projects: { id: string; name: string }[];
  /** To the signed-in person it is closed: only administrators read it. */
  closed: boolean;
}

function factsOf(c: Collection, i: number): CollectionFacts {
  const given = mockSharedCollections.find((s) => s.collection.id === c.id)?.permission;
  const closed = others.includes(c);
  const mine = !closed && !given && (c.owner_email === ME || /^col-0/.test(c.id));
  const people = [0, 1, 4, 0][i % 4]!;
  return {
    mine,
    closed,
    permission: mine ? "owner" : (given ?? (i % 2 ? "editor" : "viewer")),
    starred: c.id === "col-001",
    shared: mine ? { people, personas: 0, signed_in: false, link: i % 7 === 3, person: people === 1 ? PEOPLE[1] : undefined } : undefined,
    owner_state: closed ? "key" : mine ? "person" : i % 11 === 0 ? "left" : "person",
    projects: i % 5 === 1 ? [{ id: "prj_report", name: "Quarterly reporting" }] : [],
  };
}

const facts = new Map(allCollections.map((c, i) => [c.id, factsOf(c, i)]));

export function collectionFacts(c: Collection): CollectionFacts {
  const known = facts.get(c.id);
  if (known) return known;
  const fresh: CollectionFacts = { mine: true, closed: false, permission: "owner", starred: false, shared: { people: 0, personas: 0, signed_in: false, link: false }, owner_state: "person", projects: [] };
  facts.set(c.id, fresh);
  return fresh;
}

export const collectionNamed = (id: string) => allCollections.find((c) => c.id === id && !c.deleted_at);
export const collectionOwner = (c: Collection) => (collectionFacts(c).mine ? ME : c.owner_email);
export const itemsOf = (c: Collection) => c.sections.flatMap((s) => s.items);

function firstOf(c: Collection): CollectionRow["first"] {
  return itemsOf(c).flatMap((i) => assetNamed(i.asset_id) ?? []).slice(0, 4).map((a) => ({
    id: a.id,
    name: a.name,
    kind: kindOf(a.content_type)[0],
    content_type: a.content_type,
    thumbnail_version: a.thumbnail_version ?? 0,
    thumbnail_dark_version: a.thumbnail_dark_version ?? 0,
    has_thumbnail: Boolean(a.thumbnail_s3_key),
  }));
}

/** A collection as the list answers with it. */
export function collectionRow(c: Collection): CollectionRow {
  const { closed: _closed, ...more } = collectionFacts(c);
  const inside = itemsOf(c).flatMap((i) => assetNamed(i.asset_id)?.tags ?? []);
  return {
    id: c.id,
    name: c.name,
    owner_email: collectionOwner(c),
    description: c.description ?? "",
    updated_at: c.updated_at,
    created_at: c.created_at,
    sections: c.sections.length,
    assets: itemsOf(c).length,
    first: firstOf(c),
    tags: [...new Set(inside)].sort(),
    ...more,
    may_change: more.permission !== "viewer",
    attributes: [],
  };
}

/** Whether the signed-in person can open an asset of a collection: one stays closed, to show what that looks like. */
export const closedInside = (assetId: string) => assetId === "gen-009" || !assetNamed(assetId) || factsFor(assetNamed(assetId)!) === undefined;
