import { FileText } from "lucide-react";

import { findFiles } from "@/api/prompts/files";
import type { PromptScope } from "@/api/prompts/types";
import type { PickSource } from "@/lib/picker";

/** The files of Resources, for a prompt. One that not everyone who gets the prompt could open is off, with why. */
export const fileSource = (of: { scope: PromptScope; personas: string[]; attached: string[] }): PickSource => ({
  word: ["file", "files"],
  placeholder: "Search resources",
  search: async (text, signal) => {
    const { items, total } = await findFiles(text, of, signal);
    return { total, items: items.map((i) => ({ ...i, icon: FileText })) };
  },
  whenEmpty: "There are no files in Resources yet.",
});

const HELP: Record<PromptScope, string> = { personal: "Assistants that run this prompt can use these files.", persona: "Select files that everyone with access to the prompt can open.", global: "Select files that everyone can open." };
export const fileHelp = (scope: PromptScope) => HELP[scope];
