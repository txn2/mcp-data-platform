import type { ChangePart, KnowledgeChangeDetail } from "@/api/portal/hooks/knowledgeChanges";
import type { Target } from "@/api/portal/hooks/insights";
import { ago, ME, tableOf } from "./insights";

// Knowledge changesets of every kind and in every state (#3340).

const [LISA, DAVID, EMILY] = ["lisa.chang@example.com", "david.park@example.com", "emily.watson@example.com"] as const;

const text = (label: string, before: string, after: string, heading?: string): ChangePart => ({ label, heading, before, after, words: false });
const words = (label: string, removed: string[], added: string[], kept: string[]): ChangePart => ({ label, before: "", after: "", words: true, removed, added, kept });
const table = (path: string): Target => ({ ...tableOf(path), kind: "table" });
const page = (id: string, name: string): Target => ({ reference: `mcp:knowledge_page:${id}`, kind: "page", name });
const term = (key: string, name: string): Target => ({ reference: `mcp:glossary_term:${key}`, kind: "term", name });

let made = 0;

type Extra = Partial<KnowledgeChangeDetail>;

function change(target: Target, how: string, days: number, by: string, parts: ChangePart[], insight: string, more: Extra = {}): KnowledgeChangeDetail {
  return {
    id: `change-${++made}`, name: target.name, kind: target.kind, more: 0, how, at: ago(days), changed_by: by, approved_by: LISA, status: "in_place", targets: [target],
    insights: [{ id: `insight-${made + 7}`, name: insight, status: "applied", gone: false }], undoing: "restore", parts: parts.slice(0, 5), parts_total: parts.length, ...more,
  };
}

const SALE = "A sale counts on the day it is ordered. Gift cards count when they are sold.\n\nA return lowers the sales of the day it comes back.";
const SALE_NOW = "A sale counts on the day it is paid, not on the day it is collected. Gift cards count when they are used.\n\nA return lowers the sales of the day it comes back.";
const HEADINGS = ["Opening a store", "Closing a store", "Prices", "Staff", "Deliveries", "Returns", "Safety", "Holidays"];
const passages = Array.from({ length: 34 }, (_, i) => text("Text", `The manager checks the list every morning. The list stays in the office. It is signed by one person.`, `The manager checks the list every morning. The list is kept in the portal. It is signed by two people.`, `${HEADINGS[i % 8]}, part ${Math.floor(i / 8) + 1}`));

const changes = [
  change(table("retail.receipts_daily"), "Description of amount changed", 0.13, LISA, [text("Description of the column amount", "The price a customer paid.", "The price before tax, in US dollars. Add tax for what the customer paid.")], "The column amount in receipts_daily holds the price before tax"),
  change(page("kp-seed-1", "How we count a sale"), "Text changed", 1.1, LISA, [text("Text", SALE, SALE_NOW)], "A sale counts on the day it is paid, not on the day it is collected", {
    approved_by: DAVID,
    insights: [{ id: "insight-8", name: "A sale counts on the day it is paid, not on the day it is collected", status: "applied", gone: false }, { id: "insight-4", name: "Gift cards count when they are used", status: "applied", gone: false }],
  }),
  change(page("kp-seed-2", "Returns without a receipt"), "New page", 3, DAVID, [text("Title", "", "Returns without a receipt"), text("Text", "", "Give a gift card for the lowest price of the last 60 days. Ask for a name and a phone number.\n\nReturns double in the week after a holiday.")], "Returns double in the week after a holiday", { undoing: "trash" }),
  change(table("retail.returns_by_store"), "3 tags changed", 6.3, EMILY, [words("Tags", ["daily"], ["stores", "checked"], ["returns"])], "returns_by_store is complete since March"),
  change(term("net-sales", "Net sales"), "Meaning changed", 10.4, LISA, [text("Meaning", "Sales minus returns.", "Sales minus returns and minus discounts, before tax.")], "Net sales leave out discounts", { status: "changed_later", cannot: "changed_later", block: { why: "changed_later", by: DAVID, at: ago(4), change: "change-10" } }),
  change(table("retail.sales_2024_old"), "Marked as not to be used", 21, EMILY, [text("Note", "", "No longer used. Take receipts_daily.")], "sales_2024_old is not used by anyone", { status: "deleted", cannot: "deleted", block: { why: "deleted", at: ago(20) }, targets: [{ ...table("retail.sales_2024_old"), state: "deleted", deleted_at: ago(20) }] }),
  change(page("kp-seed-3", "How gift cards work"), "Text changed", 26, LISA, [text("Text", "They never expire.", "They never expire. Those sold in December count as sales in January.")], "Gift cards sold in December are counted as sales in January", { status: "undone", undone: { by: DAVID, at: ago(20), reason: "It is only true for cards that are sold in stores." } }),
  change({ reference: "mcp:knowledge_page:kp-seed-4", kind: "instructions", name: "How assistants work here" }, "Rule about weeks", 36, DAVID, [text("Rules", "Say which table a number comes from.", "Say which table a number comes from. Weeks start on Monday.")], "Weekly numbers start on Monday, not on Sunday"),
  change({ reference: "mcp:tag:checked", kind: "tag", name: "checked" }, "Taken off 2 tables", 48, DAVID, [words("Tables with this tag", ["store_costs", "gift_cards"], [], ["receipts_daily", "stores"])], "Most tables with “checked” were never checked", { cannot: "prompt", block: { why: "prompt", prompt: "Check a table" } }),
  change(term("net-sales", "Net sales"), "Meaning changed", 4, DAVID, [text("Meaning", "Sales minus returns and minus discounts, before tax.", "Sales minus returns and minus discounts, before tax. Gift cards count when they are used.")], "Gift cards count when they are used", { more: 2, targets: [term("net-sales", "Net sales"), term("gift-card", "Gift card"), page("kp-seed-3", "How gift cards work")] }),
  change(page("kp-seed-5", "Handbook for the managers of stores that open, move or close during the fiscal year, with all their lists"), "Text changed", 28, LISA, passages, "Lists are kept in the portal since June"),
  change(term("fiscal-year", "Fiscal year"), "Meaning changed", 110, DAVID, [text("Meaning", "A year.", "Twelve months from February 1.")], "The fiscal year starts on February 1", { cannot: "old_catalog", block: { why: "old_catalog" } }),
  ...Array.from({ length: 49 }, (_, i) => change(table(["retail.receipts_daily", "retail.stores", "finance.store_costs"][i % 3]!), i % 2 ? "Description added" : "2 tags changed", 40 + i * 3, [LISA, DAVID, EMILY][i % 3]!, [i % 2 ? text("Description", "", "One row for each store and day.") : words("Tags", [], ["stores", "daily"], [])], "Every store has one row for each day")),
];

const parts = new Map([["change-11", passages]]);

export const mockKnowledgeChanges = () => changes;
export const mockChangeParts = (id: string) => parts.get(id) ?? changes.find((c) => c.id === id)?.parts ?? [];

/** Undoes one, as the server answers it. */
export function undoKnowledgeChange(id: string, reason: string) {
  const one = changes.find((c) => c.id === id);
  if (!one) return undefined;
  Object.assign(one, { status: "undone", undone: { by: ME, at: new Date().toISOString(), reason: reason || undefined } } satisfies Extra);
  return { ...one, insights_back: one.insights.map((i) => i.id) };
}
