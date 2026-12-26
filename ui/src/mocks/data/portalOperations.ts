import type { For, Operation, OperationBody, Parameter, Schema, Shapes } from "@/api/apis/operations";

// The operations of the portal itself (#3460): the ones the page names, some of
// each kind, and enough others that a topic is read only when it is opened.

export interface MockPortalOp {
  name: string;
  method: string;
  path: string;
  summary: string;
  topic: string;
  for: For;
  reads: boolean;
  try: NonNullable<Operation["try"]>;
  callback?: boolean;
  description?: string;
  parameters?: Parameter[];
  body?: OperationBody;
  responses?: { status: string; description?: string; schema?: Schema }[];
}

const nameOf = (method: string, path: string) => `${method.toLowerCase()}${path.replace(/\{([^}/]+)\}/g, "_$1").split("/").join(".")}`;
const ref = (name: string): Schema => ({ $ref: `#/shapes/${name}` });
const LONG = "Answers what the worker did, what waits and what failed, for every endpoint and mailbox. ".repeat(14);

function op(method: string, path: string, summary: string, topic: string, more: Partial<MockPortalOp> = {}): MockPortalOp {
  const places = [...path.matchAll(/\{([^}/]+)\}/g)].map(([, name]): Parameter => ({ name: name!, in: "path", required: true, schema: { type: "string" } }));
  const who: For = path.startsWith("/admin") ? "administrators" : "everyone";
  return {
    name: nameOf(method, path), method, path, summary, topic, for: who, reads: method === "GET", try: "here", description: summary,
    responses: [{ status: "200", schema: { type: "object", additionalProperties: {} } }, { status: "401", schema: ref("Problem") }, { status: "403", schema: ref("Problem") }],
    ...more, parameters: [...places, ...(more.parameters ?? [])],
  };
}

export const portalShapes: Shapes = {
  Problem: { type: "object", properties: { type: { type: "string" }, title: { type: "string" }, status: { type: "integer" }, detail: { type: "string" } } },
  Me: { type: "object", properties: { user_id: { type: "string" }, email: { type: "string" }, roles: { type: "array", items: { type: "string" } }, persona: { type: "string" }, is_admin: { type: "boolean" }, tools: { type: "array", items: { type: "string" } } } },
  NewKey: { type: "object", properties: { name: { type: "string" }, roles: { type: "array", description: "Needed for a key of a service. A key of a person takes the roles of that person.", items: { type: "string" } }, expires_in: { type: "string", description: "For example 24h, 720h or 8760h" } } },
  Call: { type: "object", required: ["method", "path"], properties: { method: { type: "string" }, path: { type: "string" }, query_params: { type: "object", additionalProperties: {} }, body: { type: "object", additionalProperties: {} }, paginate: { type: "boolean" } } },
};

const json = (schema: Schema): OperationBody => ({ as: "json", required: true, schema });

const known: MockPortalOp[] = [
  op("GET", "/portal/me", "Get current user info", "User", { responses: [{ status: "200", schema: ref("Me") }, { status: "401", schema: ref("Problem") }] }),
  op("GET", "/portal/api-keys", "List my API keys", "API Keys"),
  op("POST", "/portal/api-keys", "Issue an API key for myself", "API Keys", { body: json(ref("NewKey")), responses: [{ status: "201", schema: { type: "object", properties: { name: { type: "string" }, key: { type: "string" } } } }] }),
  op("DELETE", "/portal/api-keys/{name}", "Revoke one of my API keys", "API Keys", { responses: [{ status: "204" }, { status: "404", schema: ref("Problem") }] }),
  op("GET", "/portal/assets/{id}", "Get asset", "Assets"),
  op("PUT", "/portal/assets/{id}", "Update asset metadata", "Assets", { body: json({ type: "object", properties: { name: { type: "string" }, description: { type: "string" } } }) }),
  op("POST", "/admin/auth/keys", "Create auth key", "Auth Keys", { description: "Generates a new API key. The key value is returned only once. A key whose roles reach no persona is still created, and the response carries a warning naming the roles the personas carry.", body: json(ref("NewKey")), responses: [{ status: "201", schema: { type: "object", properties: { name: { type: "string" }, key: { type: "string" } } } }] }),
  op("GET", "/admin/webhooks/status", "What the webhook worker did", "Webhooks", { description: LONG }),
  op("POST", "/resources", "Upload a file", "Resources", { body: { as: "form", schema: { type: "object", required: ["file"], properties: { file: { type: "string", format: "binary" }, title: { type: "string" } } } } }),
  op("GET", "/resources/downloads/{token}/{filename}", "Download a file through a download link", "Resources", { for: "link", try: "no" }),
  op("GET", "/portal/oauth/callback", "Return from the sign-in service", "Sign in", { for: "link", try: "no", callback: true }),
  op("GET", "/apis", "List the API connections you reach", "APIs"),
  op("POST", "/gateway/{connection}/invoke", "Call an upstream connection through the API gateway", "Gateway", { try: "apis", description: "Forwards a request to the named connection and returns its answer in an envelope.\n\nThe status of THIS answer reports what the platform did. A 404 of the service arrives as 200 with `\"status\": 404` in the body.", body: json(ref("Call")) }),
  op("POST", "/gateway/{connection}/invoke-raw", "Call an upstream connection and stream the body back unbuffered", "Gateway", { try: "apis", body: json(ref("Call")) }),
];

const THINGS = ["applications", "approvals", "attributes", "calls", "collections", "feedback", "insights", "memories", "projects", "prompts", "sites", "tables"];
const ADMIN = ["connections", "deliveries", "personas", "secrets", "sessions", "settings", "users", "webhooks"];
const title = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
const usual = (base: string, thing: string): MockPortalOp[] => [
  op("GET", `${base}/${thing}/list`, `List ${thing}`, title(thing), { parameters: [{ name: "q", in: "query", description: "Words to look for", schema: { type: "string" } }, { name: "page", in: "query", schema: { type: "integer" } }, { name: "per_page", in: "query", schema: { type: "integer" } }] }),
  op("GET", `${base}/${thing}/{id}`, `Get one of the ${thing}`, title(thing)),
  ...["Create", "Update", "Delete", "Restore", "Share", "Copy", "Export", "Import", "Archive", "Tag"].map((verb) => op(verb === "Delete" ? "DELETE" : verb === "Update" ? "PUT" : "POST", `${base}/${thing}${verb === "Create" ? "" : verb === "Update" || verb === "Delete" ? "/{id}/details" : `/{id}/${verb.toLowerCase()}`}`, `${verb} one of the ${thing}`, title(thing))),
];

export const mockPortalOps: MockPortalOp[] = [...known, ...THINGS.flatMap((t) => usual("/portal", t)), ...ADMIN.flatMap((t) => usual("/admin", t))];
