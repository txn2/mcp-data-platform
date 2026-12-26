import type { Memory, MemoryDetail, MemoryKind, MemoryStatus } from "@/api/portal/hooks/memories";
import { sayDate } from "@/lib/values";
import { STATUS as INSIGHT_STATUS } from "../insights/words";

export const STATUS: Record<MemoryStatus, { word: string; help: string }> = {
  in_use: { word: "In use", help: "Your assistant knows it, and uses it when it fits" },
  out_of_date: { word: "May be out of date", help: "A table it is about changed. Your assistant leaves it out until you say it is right" },
  replaced: { word: "Replaced", help: "A newer memory took its place" },
  forgotten: { word: "Forgotten", help: "Your assistant no longer uses it" },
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
  insight === "taken_back" ? { word: "Taken back", tone: "off" } : { word: INSIGHT_STATUS[insight].word };

const READERS: Record<MemoryDetail["readers"]["who"], string> = {
  you: "You",
  assistant: "You and your assistant",
  reviewers: "You, your assistant and the people who review",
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
  if (!deletedAt) return "It stays in this list until you delete it.";
  const at = new Date(deletedAt);
  const days = Math.max(1, Math.ceil((at.getTime() - now) / DAY));
  return `It stays in this list for ${days === 1 ? "1 more day" : `${days} more days`}, until ${sayDate(at)}, then it is deleted. You can delete it sooner.`;
}

/** What forgetting did, which depends on the insight it also is. */
export function sayForgotten({ insight }: Pick<Memory, "insight">): string {
  if (insight === "waiting") return "Forgotten. Its insight is taken out of the review too";
  if (insight === "applied" || insight === "approved") return "Forgotten. Other people no longer find its insight. Text already added to pages and tables is kept";
  return "Forgotten. Your assistant no longer uses it";
}
