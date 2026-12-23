import type { Prompt } from "@/api/admin/types";
import { openingArguments } from "../promptArguments";

// Shared view-model types for the prompt viewer subcomponents. Extracted from
// PromptViewerPage.tsx (#819) so the header, edit form, and read view can share
// them without importing back through the page module.

export type ViewMode = "preview" | "source";

export interface EditForm {
  name: string;
  display_name: string;
  description: string;
  content: string;
  category: string;
  tags: string[];
  arguments: Prompt["arguments"];
}

/** editFormOf is the edit form as it opens on a prompt. */
export function editFormOf(prompt: Prompt): EditForm {
  return {
    name: prompt.name,
    display_name: prompt.display_name,
    description: prompt.description,
    content: prompt.content,
    category: prompt.category,
    tags: prompt.tags ?? [],
    arguments: openingArguments(prompt),
  };
}
