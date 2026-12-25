import type { PromptFields, SavedPrompt } from "@/api/prompts/types";
import { quoted, titleOf } from "../parts/words";
import type { Draft } from "./draft";
import { newText } from "./draft";

// What is said once a prompt is saved: whether people have the new text now.

export const sayCreated = (p: SavedPrompt) => `${quoted(titleOf(p))} is created`;

const WAITS: Record<string, string> = { text: "The new text waits", values: "The new values wait", both: "The new text and values wait" };
const GETS: Record<Draft["scope"], string> = { global: "Everyone gets", persona: "The personas get", personal: "The owner gets" };

export function saySaved(p: SavedPrompt, { fields, was, now }: { fields: PromptFields; was: Draft; now: Draft }): string {
  if (p.pending_version) return `Your changes are saved. ${WAITS[p.waits?.length === 1 ? p.waits[0]! : "both"]} for approval.`;
  if (was.scope !== "personal" && now.scope === "personal") return `Your changes are saved. The prompt is not in the library any more${now.enabled ? "" : ", and it is turned off"}.`;
  if (newText(fields) && now.approve) return `Your changes are saved and approved. ${now.enabled ? `${GETS[now.scope]} the new text now.` : "The prompt is turned off, so nobody can run it."}`;
  return "Your changes are saved";
}
