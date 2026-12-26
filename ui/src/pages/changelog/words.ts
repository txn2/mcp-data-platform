import type { Change, ChangeKind } from "@/api/admin/hooks/changes";

/** What each kind is, for whoever chooses one in the filter. */
export const KIND_HELP: Partial<Record<string, string>> = {
  setting: "All settings, including attributes",
  connection: "Databases, APIs, storage and MCP servers",
  persona: "Permissions of people and assistants",
  tool_description: "The tool’s description for assistants",
  hidden_tools: "The list of tools hidden from assistants",
  agent_instructions: "Rules for every assistant",
  description: "The introduction to this platform",
};

/** The link to where the thing is set. */
export const OPEN_WORDS: Record<ChangeKind, string> = {
  setting: "Open setting",
  connection: "Open connection",
  persona: "Open persona",
  tool_description: "Open tool",
  hidden_tools: "Open hidden tools",
  agent_instructions: "Open Agent instructions",
  description: "Open Description",
  other: "Open",
};

/** Settings, connections and personas are logged by the names of their fields. The rest are texts. */
export const hasFields = ({ kind }: Change) => kind === "setting" || kind === "connection" || kind === "persona";
