import type { CallKind, CallOutcome, CallRecord } from "@/api/admin/types/calls";
import type { CallPage, CallRow } from "@/api/portal/hooks/calls";
import { formatToolName } from "@/lib/formatToolName";
import type { Tone } from "@/lib/status";

export const callsRoute = (all: boolean) => (all ? "/admin/calls" : "/activity/calls");
export const callPath = (all: boolean, id: string) => `${callsRoute(all)}/${encodeURIComponent(id)}`;

/** What became of a call. */
export const RESULTS: Record<CallOutcome, { word: string; tone: Tone; help: string }> = {
  satisfied: { word: "Used", tone: "ok", help: "Something was saved from it, or the assistant noted that it answered a question" },
  ran: { word: "Ran", tone: "wait", help: "It worked. No result saved yet" },
  superseded: { word: "Replaced", tone: "off", help: "It worked, but a later call in the same session asked the same data again" },
  failed: { word: "Failed", tone: "bad", help: "It returned an error" },
};

export const KINDS: Record<CallKind, { word: string; help: string }> = {
  sql: { word: "Query", help: "A question to a database" },
  api: { word: "API request", help: "A request to another system" },
  graphql: { word: "GraphQL query", help: "A question to another system, in GraphQL. It cannot be published" },
};

const REVIEWS = { waiting: "Waiting for review", published: "Published", declined: "Declined", never: "Cannot be" };
export const sayReview = ({ review }: Pick<CallRow, "review">): string => (review ? REVIEWS[review] : "Not yet");

/** What ran, as one text: the query, or the line of the request. */
export function whatRan(call: CallRecord & { tool_title?: string }): string {
  if (call.statement) return call.statement;
  if (call.path) return [call.method, call.path].filter(Boolean).join(" ");
  // A request that was refused before it was made has no address.
  return call.operation_id || call.tool_title || formatToolName(call.tool_name);
}

/** On one line, for a row or a title. */
export const inOneLine = (text: string): string => text.replace(/\s+/g, " ").trim();

/** What a call is called: the reason given for it, else what ran. */
export const nameOf = (call: CallRecord): string => call.purpose?.trim() || inOneLine(whatRan(call));

/** Whoever made it: an address, or the name of a key or an automation. */
export const callerOf = (call: CallRecord): string => (call.user_id && /^(apikey|script):/.test(call.user_id) ? call.user_id : call.user_email || call.user_id || "");

/** Where a published call is listed. */
export const listedOn = ({ kind }: Pick<CallRecord, "kind">): string => (kind === "api" ? "as an example of this request in the API catalog" : "on the catalog page of each table it uses");

/** Why a call cannot be published at all. */
export const BLOCKED: Record<NonNullable<CallPage["blocked"]>, string> = {
  no_catalog: "This call cannot be published because there is no catalog to list it in.",
  not_described: "This call cannot be published because the request is not described in the API catalog.",
  reads_nothing: "This call cannot be published because it reads no table, so there is no place to list it.",
  not_in_catalog: "This call cannot be published because none of its tables is in the catalog. Add one of the tables to the catalog first.",
  not_kept: "This call cannot be published because the query was not kept.",
};
