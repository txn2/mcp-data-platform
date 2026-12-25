import type { Change, ChangeKind } from "@/api/admin/hooks/changes";

/** What each kind is, for whoever chooses one in the filter. */
export const KIND_HELP: Partial<Record<string, string>> = {
  setting: "Everything on the Settings page, attributes too",
  connection: "Databases, APIs, storage and MCP servers",
  persona: "What people and assistants may use",
  tool_description: "The text that assistants read about it",
  hidden_tools: "The list of tools that assistants are not told about",
  agent_instructions: "Rules that every assistant reads",
  description: "What this platform is about",
};

/** The link to where the thing is set. */
export const OPEN_WORDS: Record<ChangeKind, string> = {
  setting: "Open the setting",
  connection: "Open the connection",
  persona: "Open the persona",
  tool_description: "Open the tool",
  hidden_tools: "Open the hidden tools",
  agent_instructions: "Open Agent instructions",
  description: "Open Description",
  other: "Open it",
};

/** Settings, connections and personas are logged by the names of their fields. The rest are texts. */
export const hasFields = ({ kind }: Change) => kind === "setting" || kind === "connection" || kind === "persona";
