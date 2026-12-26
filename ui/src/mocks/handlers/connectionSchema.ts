import { http, HttpResponse } from "msw";

import type { ChangedOperation, SchemaDifference, SchemaState } from "@/api/admin/hooks/connectionSchema";
import type { APICaller } from "@/api/admin/hooks";
import { ago, findMockConnection, touchMockConnection } from "../data/connectionStore";
import { problem } from "./connectionList";

// The schema of a GraphQL connection: reading, checking and uploading (#3465).

const AT = "/api/v1/admin/connection-instances/graphql/:name";
const LARGEST = 16 * 1024 * 1024;

const START: Record<string, Partial<SchemaState>> = {
  crm: { source: "introspection", schema_hash: "9f2c51", operation_count: 3, reads: 2, changes: 1, fetched_at: ago(18_720) },
  suppliers: { error_kind: "not_given", error: "GraphQL introspection is not allowed" },
  "supplier-4": { source: "upload", schema_hash: "77ab10", operation_count: 3, reads: 2, changes: 1, fetched_at: ago(4000), uploaded_by: "lisa.chang@example.com", error_kind: "not_given", error: "GraphQL introspection is not allowed" },
  "supplier-10": { source: "catalog", catalog_id: "customer-notes-1", schema_hash: "77ab11", operation_count: 3, reads: 2, changes: 1, fetched_at: ago(400) },
  "supplier-16": { source: "introspection", schema_hash: "77ab12", operation_count: 3, reads: 2, changes: 1, fetched_at: ago(90_000), error_kind: "no_answer", error: "context deadline exceeded" },
  "supplier-22": { error_kind: "firewall", error: "the endpoint answered HTTP 403 to the introspection query with an HTML page rather than a GraphQL response" },
};

const PROMPT: APICaller = { kind: "prompt", id: "p-5", name: "Notes of a customer", via: "prompt" };
const op = (name: string, more: Partial<ChangedOperation> = {}): ChangedOperation => ({ operation_id: name, name, ...more });
const NEWER: SchemaDifference = {
  removed: [op("closeDeal")], changed: [op("order", { what: ["“from” is needed now"], used_by: [PROMPT] })], added: [op("tasks"), op("addTask")],
  totals: { removed: 1, changed: 1, added: 2, in_use: 1 },
};
const SAME: SchemaDifference = { totals: { removed: 0, changed: 0, added: 0, in_use: 0 } };
const FIRST: SchemaDifference = { ...SAME, first: true };

let schemas: Record<string, Partial<SchemaState>> = {};

export function resetMockSchemas(): void {
  schemas = structuredClone(START);
}
resetMockSchemas();

const stateOf = (name: string): SchemaState => ({ connection: name, operation_count: 0, reads: 0, changes: 0, can_change: true, ...schemas[name] });
const readable = (text: string) => /\btype\s+\w+[^{]*\{|"queryType"/.test(text);

/** The server's own words for a text it cannot use. */
const refuse = (text: string) => {
  if (text.length > LARGEST) return problem(413, "the schema is larger than 16 MB");
  return readable(text) ? null : problem(400, "This is not a GraphQL schema that the portal can read. Line 2: “)” is missing after “ID!”.");
};

const held = (name: string) => stateOf(name).schema_hash ?? "";
const differenceOf = (name: string) => (held(name) ? (held(name) === "fresh" ? SAME : NEWER) : FIRST);

export const connectionSchemaHandlers = [
  http.get(`${AT}/schema`, ({ params }) => (findMockConnection("graphql", String(params.name)) ? HttpResponse.json(stateOf(String(params.name))) : problem(404, "This connection was not found."))),
  http.get(`${AT}/used-by`, ({ params }) => HttpResponse.json({ connection: params.name, operations: params.name === "crm" ? [{ operation_id: "order", used_by: [PROMPT] }] : [] })),
  http.post(`${AT}/schema/check`, async ({ params, request }) => {
    const text = await request.text();
    const name = String(params.name);
    return refuse(text) ?? HttpResponse.json({ schema_hash: "fresh", operation_count: 4, held: held(name), difference: differenceOf(name) });
  }),
  http.post(`${AT}/refresh-schema`, async ({ params, request }) => {
    const name = String(params.name);
    const text = await request.text();
    const compared = new URL(request.url).searchParams.get("held");
    if (text) {
      const refused = refuse(text);
      if (refused) return refused;
      if (compared !== null && compared !== held(name)) return problem(409, "Somebody changed the schema since the check.");
    } else if (stateOf(name).error_kind) return HttpResponse.json(stateOf(name));
    const difference = differenceOf(name);
    schemas[name] = { ...schemas[name], source: text ? "upload" : (stateOf(name).source ?? "introspection"), uploaded_by: text ? "sarah.chen@example.com" : undefined, schema_hash: "fresh", operation_count: 3, reads: 2, changes: 1, fetched_at: ago(0), error: undefined, error_kind: undefined };
    const connection = findMockConnection("graphql", name);
    if (connection) {
      connection.problems = (connection.problems ?? []).filter((p) => p.state !== "no_schema");
      touchMockConnection(connection);
    }
    return HttpResponse.json({ ...stateOf(name), difference });
  }),
];
