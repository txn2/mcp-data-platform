import type { Memory, MemoryDetail, MemoryKind, MemoryStatus } from "@/api/portal/hooks/memories";
import { sayDate } from "@/lib/values";
import { STATUS as INSIGHT_STATUS } from "../insights/words";

export const STATUS: Record<MemoryStatus, { word: string; help: string }> = {
  in_use: { word: "In use", help: "Used by your assistant when relevant" },
  out_of_date: { word: "May be out of date", help: "A related table changed. Not used until you confirm it" },
  replaced: { word: "Replaced", help: "Replaced by a newer memory" },
  forgotten: { word: "Forgotten", help: "No longer used by your assistant" },
};

export const KIND: Record<MemoryKind, { word: string; help: string }> = {
  personal_preference: { word: "Preference", help: "Your preferences, such as chart style" },
  episodic_event: { word: "Event", help: "An event with a date" },
  business_knowledge: { word: "Business knowledge", help: "A definition used in your organization" },
  operational_rule: { word: "Rule", help: "An instruction your assistant must follow" },
  schema_entity: { word: "About a table", help: "A fact about a table or column" },
};

/** How the insight stands that a memory also is. */
export const sayInsight = (insight: NonNullable<Memory["insight"]>): { word: string; tone?: "off" } =>
  insight === "taken_back" ? { word: "Withdrawn", tone: "off" } : { word: INSIGHT_STATUS[insight].word };

const READERS: Record<MemoryDetail["readers"]["who"], string> = {
  you: "You",
  assistant: "You and your assistant",
  reviewers: "You, your assistant and reviewers",
  everyone: "Everyone",
};

export const sayReaders = ({ readers }: MemoryDetail): string => READERS[readers.who];

export const aboutText = ({ tables }: Memory): string => {
  if (tables.length === 0) return "None";
  return tables.length > 1 ? `${tables[0]!.name} and ${tables.length - 1} more` : tables[0]!.name;
};

const DAY = 86_400_000;

/** What becomes of a forgotten memory. A server may keep them. */
export function sayKept(deletedAt: string | undefined, now = Date.now()): string {
  if (!deletedAt) return "It is kept in this list until you delete it.";
  const at = new Date(deletedAt);
  const days = Math.max(1, Math.ceil((at.getTime() - now) / DAY));
  return `It will be deleted in ${days === 1 ? "1 day" : `${days} days`}, on ${sayDate(at)}.`;
}

/** What forgetting did, which depends on the insight it also is. */
export function sayForgotten({ insight }: Pick<Memory, "insight">): string {
  if (insight === "waiting") return "Memory forgotten. Its insight was also removed from review";
  if (insight === "applied" || insight === "approved") return "Memory forgotten. Its insight is no longer visible to others";
  return "Memory forgotten";
}
