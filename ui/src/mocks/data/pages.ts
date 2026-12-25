import type { KnowledgePageRow, OldPage, PageFacts, PageRef } from "@/api/portal/hooks/pages";
import type { KnowledgePage } from "@/api/portal/types";
import { extractRefUrns } from "@/lib/entityRefs";
import { mockProjectPage } from "../handlers/projectPages";
import { groupViews, valueText } from "./attributeStore";
import { ago, ME, tableOf } from "./insights";
import { mockKnowledgePages, mockPageRefs, resolvePageRef } from "./knowledgePages";
import { store } from "./projectStore";

// What the pages of Knowledge know beside their text (#3334 to #3337): where
// each comes from, who confirmed it, its versions and what it refers to. The
// texts are the ones of data/knowledgePages.

const LENA = "marcus.johnson@example.com";
const DAYS_KEPT = 30;

const page = (id: string, title: string, body: string, more: Partial<KnowledgePage> = {}): KnowledgePage => ({
  id, slug: id.replace(/^kp-/, ""), title, summary: "", body, tags: [], created_by: ME, updated_by: ME, current_version: 1, created_at: ago(400), updated_at: ago(1), ...more,
});

const chapters = Array.from({ length: 40 }, (_, i) => `## Step ${i + 1}\n\nWhat has to be ready before the store opens, who does it, and whom to call when it is late.\n`).join("\n");

const EXTRA: KnowledgePage[] = [
  page("kp-returns", "Returns without a receipt", `We take a purchase back within 60 days. This page says what to do when the customer has no receipt.

## When to say yes

- The label is still on it, and it is one that we sell.
- The customer shows a card with the payment, or gives an email address that we know.

## What to give

A gift card for the lowest price of the last 60 days. The prices are in [the price list](${tableOf("analytics.product_prices").reference}).

| Value | Who decides | What to write down |
|---|---|---|
| Up to 100 dollars | Anyone at the till | The reason |
| 100 to 500 dollars | The store manager | The reason and a name |
| More | Nobody. It needs a receipt | Nothing |

## How it is counted

It lowers the sales of the day it comes back. See [Revenue Definition](mcp:knowledge_page:kp-seed-2). The old rule was in [the returns workbook](mcp:asset:ast-gone).

## Who to ask

The store manager.
`, { summary: "Take it back when the label is still on it, and give a gift card. Above 100 dollars, ask the store manager.", tags: ["stores", "returns"], updated_by: LENA, current_version: 12, updated_at: ago(16) }),
  page("kp-long", `The list for opening day, with everything that has to be ready in the store, in the stockroom, at the tills and on the website before the first customer comes in, and who is asked when one of the forty things is late`.slice(0, 200), chapters, {
    summary: "Forty things, from the keys to the first receipt. ".repeat(38).trim(),
    tags: ["stores", "opening", "checklist", "tills", "stockroom", "website", "people", "keys", "lights", "receipts", "training", "cleaning", "signs", "music", "prices", "labels", "photos", "city permits", "fire safety", "a-tag-that-is-as-long-as-the-longest-one-can-be-50"],
    current_version: 82, updated_at: ago(0.2),
  }),
  page("kp-old", "Prices in spring", "The spring list starts on the first Monday in March.\n\nAsk the buyers before you print it.", { summary: "When the spring list starts, and who prints it.", tags: ["prices"], created_at: ago(700), updated_at: ago(430), updated_by: "rachel.thompson@example.com", current_version: 2 }),
  page("kp-trash", "Opening hours in the holidays", "We open at 10 on December 24.", { summary: "When each store opens between December 20 and January 6.", tags: ["stores"], updated_at: ago(60), deleted_at: ago(12) }),
  page("kp-hidden", "What the portal does", "The portal answers questions about your data.", { builtin: true, tags: ["guide"], updated_at: ago(200), deleted_at: ago(40) }),
  page("kp-empty", "What we call a new customer", "", { tags: ["customers"], updated_at: ago(3) }),
];
if (!mockKnowledgePages.some((p) => p.id === "kp-returns")) mockKnowledgePages.unshift(...EXTRA);

const REFS: Record<string, string[]> = {
  "kp-returns": [tableOf("sales.returns_by_store").reference, "mcp:glossary_term:t2", "mcp:domain:d1", "mcp:asset:ast-deck", "mcp:connection:acme-warehouse"],
  "kp-long": Array.from({ length: 24 }, (_, i) => `mcp:asset:ast-0${String(i + 10)}`),
};
Object.assign(mockPageRefs, { ...REFS, ...mockPageRefs });
const GONE_REFS = new Set(["mcp:asset:ast-gone"]);
const NAMES: Record<string, string> = { "mcp:asset:ast-gone": "Returns workbook", "mcp:asset:ast-deck": "Regional review deck" };

const comesFrom = (p: KnowledgePage) => (p.vendor_catalog ? `vendor:${p.vendor_catalog}` : p.builtin ? "builtin" : p.project_id ? "project" : "here");

/** Those of the projects the reader is in are found here too. */
const projectPages = () => [...store.values()].flatMap((s) => s.pages).flatMap((p) => mockProjectPage(p.id) ?? []);
export const everyPage = () => [...mockKnowledgePages, ...projectPages()];
export const livePages = () => everyPage().filter((p) => !p.deleted_at);
export const pageAt = (address: string) => everyPage().find((p) => p.id === address || p.slug === address);

const projectsOf = (p: KnowledgePage) =>
  [...store.values()].filter((s) => s.summary.id === p.project_id || s.links.some((l) => l.kind === "knowledge_page" && l.item === p.id)).map((s) => ({ id: s.summary.id, name: s.summary.name }));

const feedback: Record<string, number> = { "kp-seed-2": 2, "kp-seed-5": 1, "kp-long": 4 };
const attributesOf = (id: string) => groupViews("knowledge_page", id).flatMap((g) => g.attributes.map((a) => ({ filter: `attr.${g.key}.${a.key}`, label: a.label, values: a.values.map((v) => v.text ?? (v.id && valueText(v.id)) ?? "") })));

const PASSAGE = 160;
function passageOf(body: string, words: string): string | undefined {
  const text = body.replace(/\[([^\]]*)\]\([^)]*\)/g, "$1").replace(/[#*`|>]|---/g, " ").replace(/\s+/g, " ");
  const at = words ? text.toLowerCase().indexOf(words.toLowerCase()) : -1;
  return at < 0 ? undefined : text.slice(Math.max(0, at - 40), at + PASSAGE).trim();
}

export const rowOf = (p: KnowledgePage, words = ""): KnowledgePageRow => ({
  id: p.id, slug: p.slug, title: p.title, summary: p.summary, tags: p.tags, passage: passageOf(p.body, words), from: comesFrom(p), vendor: p.vendor,
  project: projectsOf(p).find((x) => x.id === p.project_id), projects: projectsOf(p), attributes: attributesOf(p.id), open_feedback: feedback[p.id] ?? 0,
  updated_by: p.builtin ? "" : (p.updated_by ?? ""), updated_at: p.updated_at, version: p.current_version,
});

const confirmed = new Map<string, { at: string; by: string }>();
const YEAR = 365;

export function confirmMockPage(id: string): () => void {
  const was = confirmed.get(id);
  confirmed.set(id, { at: new Date().toISOString(), by: ME });
  return () => void (was ? confirmed.set(id, was) : confirmed.delete(id));
}

export const purgeAt = (p: KnowledgePage) => new Date(Date.parse(p.deleted_at!) + DAYS_KEPT * 86_400_000).toISOString();

export function factsOf(p: KnowledgePage, writes: boolean): PageFacts {
  const said = confirmed.get(p.id);
  const base = { id: p.id, title: p.title, from: comesFrom(p), vendor: p.vendor };
  if (p.deleted_at) return { ...base, state: p.builtin ? "hidden" : "trash", deleted_at: p.deleted_at, purge_at: p.builtin ? undefined : purgeAt(p), may_edit: writes };
  const last = said && said.at > p.updated_at ? said.at : p.updated_at;
  return {
    ...base, state: "live", version: p.current_version, updated_at: p.updated_at, updated_by: p.builtin ? "" : p.updated_by, confirmed_at: said?.at, confirmed_by: said?.by,
    old: !p.builtin && last < ago(YEAR), open_feedback: feedback[p.id] ?? 0, may_edit: writes, may_delete: writes && !p.project_id,
  };
}

/** What a page refers to: the links in its text, then what somebody added. */
export function refsOf(p: KnowledgePage): PageRef[] {
  const named = (urn: string, source: string): PageRef => ({ ...resolvePageRef(urn, source), exists: !GONE_REFS.has(urn), ...(NAMES[urn] && { label: NAMES[urn] }) });
  const inText = extractRefUrns(p.body).filter((urn) => urn !== `mcp:knowledge_page:${p.id}`);
  return [...inText.map((urn) => named(urn, "inline")), ...(mockPageRefs[p.id] ?? []).filter((urn) => !inText.includes(urn)).map((urn) => named(urn, "manual"))];
}

export const pagesNaming = (urn: string) =>
  livePages().filter((p) => p.id !== urn.slice("mcp:knowledge_page:".length) && refsOf(p).some((r) => r.urn === urn)).map((p) => ({ id: p.id, slug: p.slug ?? "", title: p.title }));

const former = new Map<string, OldPage[]>();
const NOTES = ["First draft", "", "Gift card instead of cash", "New limits", "Who to ask"];

const asVersion = (p: KnowledgePage, more: Partial<OldPage> = {}): OldPage => ({ version: p.current_version, title: p.title, summary: p.summary, tags: p.tags, body: p.body, created_by: p.updated_by ?? ME, created_at: p.updated_at, ...more });

/** Every text a page has had, the newest first. */
export function versionsOf(p: KnowledgePage): OldPage[] {
  const lines = p.body.split("\n");
  const old = former.get(p.id) ?? Array.from({ length: p.current_version - 1 }, (_, i) => asVersion(p, {
    version: i + 1, body: lines.slice(0, Math.max(3, lines.length - 2 * (p.current_version - 1 - i))).join("\n"), tags: i ? p.tags : p.tags.slice(0, 1),
    change_summary: NOTES[i % NOTES.length], created_by: i % 3 ? ME : LENA, created_at: new Date(Date.parse(p.updated_at) - 86_400_000 * 3 * (p.current_version - i)).toISOString(), by_agent: i % 4 === 2,
  }));
  former.set(p.id, old);
  return [asVersion(p, { current: true }), ...[...old].reverse()];
}

/** Writes a text over the one people read. The one before is kept. */
export function writePage(p: KnowledgePage, change: Partial<KnowledgePage>): KnowledgePage {
  versionsOf(p);
  former.get(p.id)!.push(asVersion(p));
  return Object.assign(p, change, { current_version: p.current_version + 1, updated_by: ME, updated_at: new Date().toISOString() });
}

export function addPage(sent: Partial<KnowledgePage>): KnowledgePage {
  const made = page(`kp-new-${mockKnowledgePages.length}`, sent.title ?? "", sent.body ?? "", { summary: sent.summary, tags: sent.tags ?? [], created_at: new Date().toISOString(), updated_at: new Date().toISOString() });
  mockKnowledgePages.unshift(made);
  return made;
}

const wordsOf = (title: string) => new Set(title.toLowerCase().match(/[a-z0-9]{4,}/g) ?? []);

/** Pages whose title has a longer word in common with this one. */
export function alikeTo(title: string, except = ""): KnowledgePage[] {
  const words = wordsOf(title);
  return livePages().filter((p) => p.id !== except && [...wordsOf(p.title)].some((w) => words.has(w))).slice(0, 3);
}

/** Remembers the pages as they are, and gives the way back to them. */
export function pagesNow(): () => void {
  const pages = structuredClone(mockKnowledgePages);
  const refs = structuredClone(mockPageRefs);
  return () => {
    mockKnowledgePages.splice(0, mockKnowledgePages.length, ...pages);
    for (const id of Object.keys(mockPageRefs)) delete mockPageRefs[id];
    Object.assign(mockPageRefs, refs);
    former.clear();
    confirmed.clear();
  };
}
