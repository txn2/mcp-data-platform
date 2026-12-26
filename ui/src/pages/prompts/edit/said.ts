import type { PromptFields, SavedPrompt } from "@/api/prompts/types";
import { quoted, titleOf } from "../parts/words";
import type { Draft } from "./draft";
import { newText } from "./draft";

// What is said once a prompt is saved: whether people have the new text now.

export const sayCreated = (p: SavedPrompt) => `${quoted(titleOf(p))} created`;

const WAITS: Record<string, string> = { text: "The new text is waiting", values: "The new values are waiting", both: "The new text and values are waiting" };
const GETS: Record<Draft["scope"], string> = { global: "Everyone now gets", persona: "The selected personas now get", personal: "The owner now gets" };

export function saySaved(p: SavedPrompt, { fields, was, now }: { fields: PromptFields; was: Draft; now: Draft }): string {
  if (p.pending_version) return `Changes saved. ${WAITS[p.waits?.length === 1 ? p.waits[0]! : "both"]} for approval.`;
  if (was.scope !== "personal" && now.scope === "personal") return `Changes saved. The prompt was removed from the library${now.enabled ? "" : " and is turned off"}.`;
  if (newText(fields) && now.approve) return `Changes saved and approved. ${now.enabled ? `${GETS[now.scope]} the new text.` : "The prompt is turned off and cannot be run."}`;
  return "Changes saved";
}
