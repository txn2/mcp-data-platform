import type { Asset, AssetStatusValue, SharePermission } from "@/api/portal/types";
import { mockAssets, mockSharedWithMe } from "./assets";
import { mockCollections } from "./collections";

// The assets that the signed-in person of the mock portal can open: the ones
// written by hand, those shared with them, and enough others to fill pages.

export const ME = "sarah.chen@example.com";
export const PEOPLE = ["lisa.chang@example.com", "marcus.johnson@example.com", "david.park@example.com", "priya.patel@example.com", "emily.watson@example.com"];

const HOUR = 3_600_000;
const DAY = 24 * HOUR;
export const ago = (ms: number) => new Date(Date.now() - ms).toISOString();

interface Shared {
  people: number;
  personas: number;
  signed_in: boolean;
  link: boolean;
  person?: string;
}

/** What the list knows of an asset besides the asset. */
export interface AssetFacts {
  mine: boolean;
  permission: "owner" | SharePermission;
  starred: boolean;
  incomplete: boolean;
  shared?: Shared;
  opens: number;
  last_opened?: string;
  owner_state: "person" | "left" | "key";
  projects: { id: string; name: string }[];
  collections: { id: string; name: string }[];
}

const KINDS: [kind: string, label: string, types: string[]][] = [
  ["web", "Web page", ["text/html"]],
  ["app", "Interactive page", ["text/jsx"]],
  ["csv", "Table (CSV)", ["text/csv", "text/tab-separated-values"]],
  ["book", "Excel workbook", ["application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"]],
  ["parquet", "Data file (Parquet)", ["application/vnd.apache.parquet"]],
  ["ndjson", "Records (NDJSON)", ["application/x-ndjson"]],
  ["doc", "Text page (Markdown)", ["text/markdown"]],
  ["pdf", "PDF", ["application/pdf"]],
  ["svg", "Drawing (SVG)", ["image/svg+xml"]],
  ["picture", "Picture", ["image/png", "image/jpeg", "image/webp"]],
  ["chart", "Chart", ["application/vnd.vega-lite+json"]],
  ["board", "Whiteboard (Excalidraw)", ["application/vnd.excalidraw+json"]],
  ["audio", "Audio", ["audio/mpeg"]],
  ["json", "JSON", ["application/json"]],
  ["text", "Plain text", ["text/plain"]],
];

export const kindOf = (type: string) => KINDS.find(([, , types]) => types.includes(type.split(";")[0]!)) ?? (["other", "File", []] as [string, string, string[]]);

const SUBJECTS = ["Visits by hour", "Price changes", "Returns", "Stock count", "Delivery times", "Loyalty sign-ups", "Staff schedule", "Weekly sales"];
const PLACES = ["Harbor Street", "Old Mill", "North", "South"];
const TYPES = KINDS.map(([, , types]) => types[0]!);
const TAGS = ["sales", "stores", "weekly", "returns", "board", "finance", "visits"];
/** Some people write a tag in their own way. */
const WRITTEN: Record<string, Record<number, string>> = { weekly: { 3: "Weekly", 7: "WEEKLY" }, finance: { 5: "Finance" } };
const PROJECTS = [{ id: "prj_report", name: "Quarterly reporting" }, { id: "prj_acme", name: "Northwind" }, { id: "prj_web", name: "Northwind website" }];

const LONGEST = "Weekly sales by store, region and product line, with returns, discounts and the loyalty program, compared with the same week of the two years before, for the board meeting in Harbor Street.csv";

function made(i: number): Asset {
  const mine = i % 3 !== 0;
  const at = ago((i + 6) * 9 * HOUR);
  return {
    id: `gen-${String(i).padStart(3, "0")}`,
    owner_id: mine ? "user-sarah" : `user-${i % PEOPLE.length}`,
    owner_email: mine ? ME : PEOPLE[i % PEOPLE.length]!,
    name: i === 4 ? LONGEST : `${SUBJECTS[i % SUBJECTS.length]}, ${PLACES[i % PLACES.length]}, week ${50 - (i % 48)} of 2026`,
    description: i % 4 === 0 ? "" : `${SUBJECTS[i % SUBJECTS.length]} for the store meeting.`,
    content_type: TYPES[i % TYPES.length]!,
    s3_bucket: "portal-assets",
    s3_key: `assets/gen-${i}`,
    thumbnail_version: 0,
    thumbnail_dark_version: 0,
    size_bytes: 900 + ((i * 7919) % 900_000),
    tags: [...TAGS.filter((_, t) => (i + t) % 4 === 0).map((t) => WRITTEN[t]?.[i % 11] ?? t), ...(i === 9 ? ["retuns"] : [])],
    session_id: "",
    current_version: 1 + (i % 4),
    created_at: ago((i + 20) * 11 * HOUR),
    updated_at: at,
    ...statusOf(i, at),
  };
}

function statusOf(i: number, at: string): Pick<Asset, "status" | "verification"> {
  const value = ([undefined, "published", "draft", "published", undefined, "deprecated"] as (AssetStatusValue | undefined)[])[i % 6];
  return {
    ...(value ? { status: { value, set_by: ME, set_at: at, ...(value === "deprecated" ? { note: "Counted again after the stock check." } : {}) } } : {}),
    ...(i % 7 === 1 ? { verification: { verified_by: PEOPLE[0]!, verified_at: at, verified_version: 1 + (i % 4), changed_since_verified: false } } : {}),
  };
}

const HOW_MANY = 124;

/** Every asset, one object each: what a route changes, all of them show. */
export const allAssets: Asset[] = [...mockAssets, ...mockSharedWithMe.map((s) => s.asset), ...Array.from({ length: HOW_MANY }, (_, i) => made(i))];

const given = new Map(mockSharedWithMe.map((s) => [s.asset.id, s.permission]));

const SHARES: Shared[] = [
  { people: 0, personas: 0, signed_in: false, link: false },
  { people: 1, personas: 0, signed_in: false, link: false, person: PEOPLE[1] },
  { people: 5, personas: 0, signed_in: false, link: false },
  { people: 0, personas: 0, signed_in: false, link: true },
  { people: 0, personas: 0, signed_in: true, link: false },
  { people: 2, personas: 1, signed_in: false, link: false },
];

const inCollections = (id: string) =>
  mockCollections.filter((c) => c.sections?.some((s) => s.items.some((x) => x.asset_id === id))).map(({ id: c, name }) => ({ id: c, name }));

function factsOf(a: Asset, i: number): AssetFacts {
  const mine = a.id.startsWith("gen-") ? a.owner_email === ME : !given.has(a.id);
  const permission = mine ? "owner" : (given.get(a.id) ?? (i % 2 ? "editor" : "viewer"));
  return {
    mine,
    permission,
    starred: ["ast-001", "ast-004", "gen-007"].includes(a.id),
    incomplete: a.id === "ast-008" || a.id === "gen-022",
    shared: mine ? { ...SHARES[i % SHARES.length]! } : undefined,
    opens: i % 5 === 4 ? 0 : (i * 13) % 90,
    last_opened: i % 5 === 4 ? undefined : ago((i % 200) * DAY),
    owner_state: mine ? "person" : i % 11 === 0 ? "left" : i % 13 === 0 ? "key" : "person",
    projects: i % 4 === 1 ? [PROJECTS[i % PROJECTS.length]!] : [],
    collections: inCollections(a.id),
  };
}

const facts = new Map(allAssets.map((a, i) => [a.id, factsOf(a, i)]));

export function factsFor(a: Asset): AssetFacts {
  const known = facts.get(a.id);
  if (known) return known;
  const fresh = { ...factsOf(a, 0), mine: true, permission: "owner" as const };
  facts.set(a.id, fresh);
  return fresh;
}

export const liveAssets = () => allAssets.filter((a) => !a.deleted_at);
export const assetNamed = (id: string) => allAssets.find((a) => a.id === id && !a.deleted_at);
/** The address of an asset's owner. The ones written by hand belong to the signed-in person. */
export const ownerOf = (a: Asset) => (factsFor(a).mine ? ME : a.owner_email);

/** The permission of the signed-in person on assets of other people. */
export const sharedPermissions = new Map(allAssets.filter((a) => !factsFor(a).mine).map((a) => [a.id, factsFor(a).permission as SharePermission]));

export type AssetListRow = Asset & AssetFacts & { kind: string; kind_label: string; may_change: boolean; attributes: { filter: string; label: string; values: string[] }[] };

/** An asset as the list answers with it. */
export function rowOf(a: Asset, attributes: AssetListRow["attributes"] = []): AssetListRow {
  const more = factsFor(a);
  const [kind, kind_label] = kindOf(a.content_type);
  const { provenance: _provenance, ...asset } = a;
  return { ...asset, ...more, owner_email: ownerOf(a), kind, kind_label, may_change: more.permission !== "viewer", attributes };
}

export { PROJECTS as assetProjects };
