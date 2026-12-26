import { http, HttpResponse } from "msw";

import type { PersonaText, PlatformText, TextName, TextVersion, UnknownTool } from "@/api/admin/hooks/texts";
import { mockNewestText, mockVersionsOf } from "../data/changes";
import { mockToolRows } from "../data/toolStore";
import { noDatabase, problem } from "./answers";

// The two texts that assistants read first (#3445, #3446,
// internal/admin/textsapi). Saving them is in changes.ts.

const TEXTS = "/api/v1/admin/texts";
const START = 300;

const KEYS: Record<TextName, string> = { description: "server.description", instructions: "server.agent_instructions" };
const ORIGINALS: Record<TextName, string> = {
  description: "The data platform of ACME Corp.",
  instructions: "",
};
const PERSONAS: Record<TextName, PersonaText[]> = {
  description: [
    { name: "finance-executive", title: "Finance Executive", does: "replaces", text: "Sales, margins and budgets of ACME Corp." },
    { name: "store-manager", title: "Store Manager", does: "before", text: "You help the manager of one store." },
  ],
  instructions: [
    { name: "finance-executive", title: "Finance Executive", does: "replaces", text: "Use the finance schema. Never round." },
    { name: "store-manager", title: "Store Manager", does: "after", text: "Speak of one store at a time." },
  ],
};
const RULES = [
  { tool: "search", short: "Search first. One search covers data, pages, files, prompts, automations and connections.", text: "Discover before you act. Call search first: one query covers data, pages, files, prompts, automations and connections." },
  { tool: "manage_script", short: "Use again what exists, before making something new.", text: "Use again what exists. Look for an automation or an asset that does it already before you make one." },
  { tool: "manage_prompt", short: "What people call a report or a procedure is a prompt. Find it by its name.", text: "What people call a report or a procedure is a prompt. Find it by its name with manage_prompt, and follow it." },
  { tool: "memory_capture", short: "Note what was learned about the data, but never the data itself.", text: "Note what was learned about the data with memory_capture. Never put the data itself into a note." },
  { tool: "save_asset", short: "Save every result as an asset, not as a local file.", text: "Save every result as an asset with save_asset. A local file is seen by nobody else." },
  { tool: "trino_describe_table", short: "Read the columns of a table before a query names one.", text: "Read the columns of a table with trino_describe_table before a query names one." },
];
/** Tools of earlier versions, and what took their place. */
const RETIRED: Record<string, string> = { trino_explain: "trino_query", trino_list_tables: "trino_browse" };

function unknown(text: string): UnknownTool[] {
  const known = new Set(mockToolRows(false).map((t) => t.name));
  const named = [...new Set(text.match(/\b(?:trino|s3|manage|memory|graphql|api)_[a-z_]+\b/g) ?? [])];
  return named.filter((name) => !known.has(name)).map((name) => ({ name, use: RETIRED[name] }));
}

function answer(name: TextName): PlatformText {
  const newest = noDatabase() ? undefined : mockNewestText(KEYS[name]);
  const value = newest?.text ?? ORIGINALS[name];
  return {
    key: KEYS[name], value, original: ORIGINALS[name],
    origin: newest?.text !== undefined ? "portal" : value ? "file" : "none",
    editable: !noDatabase(),
    version: String(newest?.id ?? 0),
    ...(newest?.text !== undefined && { changed_by: newest.by, changed_at: newest.at }),
    platform: "ACME Data Platform",
    personas: PERSONAS[name],
    unknown_tools: unknown(value),
    ...(name === "instructions" && { max_bytes: 32_768, rules: RULES }),
  };
}

function versions(name: TextName): { items: TextVersion[]; total: number } {
  const original = ORIGINALS[name];
  const items: TextVersion[] = noDatabase() ? [] : mockVersionsOf(KEYS[name]).map((c) => ({ id: String(c.id), at: c.at, by: c.by, start: (c.text ?? original).slice(0, START), original: c.text === undefined }));
  if (items.length > 0 && original) items.push({ id: "original", start: original.slice(0, START), original: true });
  return { items, total: items.length };
}

const isText = (name: unknown): name is TextName => name === "description" || name === "instructions";
const missing = () => problem(404, "This text was not found.");

export const textHandlers = [
  http.get(`${TEXTS}/:text`, ({ params }) => (isText(params.text) ? HttpResponse.json(answer(params.text)) : missing())),
  http.get(`${TEXTS}/:text/versions`, ({ params }) => (isText(params.text) ? HttpResponse.json(versions(params.text)) : missing())),
  http.post(`${TEXTS}/:text/check`, async ({ request, params }) => {
    if (!isText(params.text)) return missing();
    const { value } = (await request.json()) as { value: string };
    return HttpResponse.json({ bytes: new TextEncoder().encode(value).length, unknown_tools: unknown(value) });
  }),
];
