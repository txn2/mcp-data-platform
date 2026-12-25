import type { MemoryDetail, MemoryKind, MemoryStatus } from "@/api/portal/hooks/memories";
import { ago, firstSentence, tableOf } from "./insights";

// What the assistant of the signed-in person remembers, in every state (#3341).

const OWN: MemoryKind[] = ["personal_preference", "episodic_event"];
let made = 0;

function memory(text: string, kind: MemoryKind, status: MemoryStatus, days: number, tables: string[], more: Partial<MemoryDetail> = {}): MemoryDetail {
  const { insight } = more;
  const used = status === "in_use" || status === "out_of_date";
  return {
    id: `memory-${++made}`, text, name: firstSentence(text), name_is_all: firstSentence(text) === text.replace(/\.$/, "").trim(), status, kind,
    tables: tables.map(tableOf), since: ago(days), version: `m${made}`, used,
    may: { correct: used && !insight, still_right: status === "out_of_date", forget: used, remember: status === "forgotten", delete: !used },
    readers: readersOf(status, insight, tables.length > 0),
    kinds: [...new Set([...OWN, kind])],
    deleted_at: status === "forgotten" ? ago(days - 90) : undefined,
    ...more,
  };
}

function readersOf(status: MemoryStatus, insight: MemoryDetail["insight"], shared: boolean): MemoryDetail["readers"] {
  if (status === "forgotten" || status === "replaced") return { who: "you" };
  if (insight === "applied") return { who: "everyone" };
  return { who: insight ? "reviewers" : "assistant", persona: shared && !insight ? "admin" : undefined };
}

const FIRST = [
  memory("I want charts with the exact number at the end of each bar.", "personal_preference", "in_use", 2, []),
  memory("Answer in short sentences. No tables for fewer than four numbers.", "personal_preference", "in_use", 5.7, []),
  memory("On December 9 we agreed to report shoes and boots together from January on.", "episodic_event", "in_use", 13, []),
  memory("The regional meeting is on the first Tuesday of each month. I need the numbers the evening before.", "episodic_event", "in_use", 23, ["retail.receipts_daily"]),
  memory("I take the sales before the new tills from sales_2024_old.", "personal_preference", "out_of_date", 42, ["retail.sales_2024_old"], { why: "The table sales_2024_old is marked as Outdated." }),
  memory("Four in ten returns without a receipt are shoes. Seen in the last quarter, in every region but the West.", "business_knowledge", "in_use", 0.2, ["retail.returns_by_store"], { id: "insight-7", insight: "waiting" }),
  memory("A sale counts on the day it is paid, not on the day it is collected.", "business_knowledge", "in_use", 8.3, ["retail.receipts_daily"], { id: "insight-8", insight: "approved" }),
  memory("The fiscal year starts on February 1.", "operational_rule", "in_use", 60, [], { id: "insight-10", insight: "applied" }),
  memory("I am out of the office in the second week of October.", "episodic_event", "forgotten", 76, []),
  memory("Use the blue theme in presentations.", "personal_preference", "forgotten", 85, []),
  memory("I work with the stores in the East.", "personal_preference", "replaced", 118, [], { newer: { id: "memory-12", name: "I work with the stores in the East and in the North", status: "in_use", deleted: false } }),
  memory("I work with the stores in the East and in the North.", "personal_preference", "in_use", 83, []),
  memory("The column amount in receipts_daily is the price before tax.", "schema_entity", "in_use", 41, ["retail.receipts_daily", "retail.returns_by_store"]),
  memory("Visits are counted twice in the North.", "business_knowledge", "in_use", 15, ["retail.stores"], { id: "insight-12", insight: "declined" }),
];

const TOLD = ["I read reports on my phone", "Round amounts to whole dollars", "Compare each week with the same week last year", "Leave out stores that opened this year"];

/** As long as a memory may be, with its own headings and a table. */
const LONG_TEXT = `Stores in their first year are not compared with the others.\n\n## The opening week\n\nIt has two to four times the visits of a normal week.\n\n| Week | Visits |\n|---|---|\n| 1 | 4,120 |\n| 2 | 2,050 |\n\n## People\n\n${"New teams are larger in the first three months, because everyone learns every task. ".repeat(44)}`.slice(0, 4000);

let memories = [...FIRST, ...Array.from({ length: 48 }, (_, i) => memory(`${TOLD[i % 4]}, note ${i + 1}.`, OWN[i % 2]!, "in_use", 90 + i * 2, [])), memory(LONG_TEXT, "personal_preference", "in_use", 200, [])];

export const mockMemoryRecords = () => memories;

/** Changes one, and answers what puts it back. */
export function changeMemory(id: string, change: Partial<MemoryDetail>): () => void {
  const before = memories.find((m) => m.id === id)!;
  const status = change.status ?? before.status;
  const text = change.text ?? before.text;
  const used = status === "in_use" || status === "out_of_date";
  const next: MemoryDetail = {
    ...before, ...change, version: `m${++made}`, name: firstSentence(text), name_is_all: firstSentence(text) === text.replace(/\.$/, "").trim(), used,
    may: { correct: used && !before.insight, still_right: status === "out_of_date", forget: used, remember: status === "forgotten", delete: !used },
    readers: readersOf(status, before.insight, before.tables.length > 0), deleted_at: status === "forgotten" ? ago(-90) : undefined,
  };
  memories = memories.map((m) => (m.id === id ? next : m));
  return () => { memories = memories.map((m) => (m.id === id ? before : m)); };
}

export function deleteMemory(id: string) {
  memories = memories.filter((m) => m.id !== id);
}
