import type { OperationAnswer, OperationBody, Parameter, SavedCall, Schema, Shapes } from "@/api/apis/operations";
import { mockCatalogSpecs } from "./catalogs";

// What the connected services of the mock portal can do (#3424, #3425): a web
// shop, a GraphQL and a SOAP service, one with 3,000 operations, one with very
// long names, and the operations that the descriptions in the API catalogs name.

export interface MockOp {
  operation_id: string;
  spec: string;
  method: string;
  path: string;
  summary: string;
  topics: string[];
  reads: boolean;
  deprecated?: boolean;
  description?: string;
  kind?: "rest" | "soap" | "graphql";
  parameters?: Parameter[];
  body?: OperationBody;
  responses?: OperationAnswer[];
  document?: string;
  variables?: string;
  saved?: SavedCall[];
}

const READS = new Set(["GET", "HEAD", "query"]);
const text = (description = "", more: Schema = {}): Schema => ({ type: "string", ...(description && { description }), ...more });
const ref = (name: string): Schema => ({ $ref: `#/shapes/${name}` });
const list = (items: Schema, description = ""): Schema => ({ type: "array", items, ...(description && { description }) });
const group = (properties: Record<string, Schema>, required: string[] = []): Schema => ({ type: "object", properties, ...(required.length && { required }) });
const json = (schema: Schema): OperationBody => ({ as: "json", required: true, content_types: ["application/json"], schema });
const answers = (schema: Schema | undefined, status = "200", description = "It worked"): OperationAnswer[] => [{ status, description, schema }, { status: "429", description: "Too many calls. Wait for the time in the header Retry-After" }];

/** The shapes the descriptions name. A category holds categories, without an end. */
export const mockShapes: Shapes = {
  Address: group({ street: text("Street and number"), city: text(), postcode: text(), country: text("Two letters, for example DE") }, ["street", "city", "postcode", "country"]),
  Line: group({ product_id: text("The number of the product"), amount: { type: "integer", description: "How many" }, price: { type: "number", description: "Price of one, with tax" }, gift_wrap: { type: "boolean" } }, ["product_id", "amount"]),
  Order: group({
    note: text("A note of the customer"),
    id: text("The number of the order"),
    state: text("Where the order is", { enum: ["new", "paid", "sent", "returned"] }),
    created_at: text("", { format: "date-time" }),
    customer: { ...group({ id: text(), name: text(), mail: text() }), description: "Who ordered" },
    lines: list(ref("Line"), "What was ordered"),
    address: ref("Address"),
  }, ["id", "state", "created_at"]),
  NewOrder: group({ customer_id: text("Who orders"), lines: list(ref("Line"), "What is ordered"), address: ref("Address"), note: text("A note for the packing table") }, ["customer_id", "lines", "address"]),
  Message: group({ message: text() }),
  Category: group({ name: text(), inside: list(ref("Category"), "The categories in it") }, ["name"]),
  Wide: group(Object.fromEntries(Array.from({ length: 1000 }, (_, i) => [`field_${i + 1}`, [text(), { type: "number" }, text("", { format: "date" })][i % 3]!]))),
};

/** A shape that the first answer leaves out, as the server does past a hundred. */
export const LEFT_OUT = "Category";

function op(operation_id: string, method: string, path: string, summary: string, topics: string[] = [], more: Partial<MockOp> = {}): MockOp {
  const inPath = [...path.matchAll(/\{(\w+)\}/g)].map(([, name]): Parameter => ({ name: name!, in: "path", required: true, description: `The number of the ${name!.replace(/_id$/, "")}`, schema: { type: "string" } }));
  const good = method === "DELETE" ? answers(undefined, "204", "It was deleted. The answer is empty") : answers(group({ id: text(), name: text(), changed_at: text("", { format: "date-time" }) }, ["id"]));
  return { operation_id, spec: "shop", method, path, summary, topics, reads: READS.has(method), parameters: inPath, responses: good, ...more };
}

const since: Parameter = { name: "since", in: "query", description: "Only what changed on this day or later", schema: { type: "string", format: "date" } };
const limit: Parameter = { name: "limit", in: "query", description: "How many at once. 50 without it, 200 at most", schema: { type: "integer" } };
const page = (of: Schema) => answers(group({ items: list(of, "What was found"), next: text("Send this as “after” to read the next page") }, ["items"]));

const shop: MockOp[] = [
  op("list_orders", "GET", "/orders", "Lists orders, newest first", ["Orders", "Search"], {
    parameters: [{ name: "state", in: "query", description: "Only orders in this state", schema: { type: "string", enum: ["new", "paid", "sent", "returned"] } }, since, limit],
    responses: page(ref("Order")),
    saved: [{ name: "Orders sent this week", description: "For the Monday report.", created_by: "maya.chen@example.com", values: { query_params: { state: "sent", limit: 20 } } }],
  }),
  op("get_order", "GET", "/orders/{order_id}", "Reads one order with its lines", ["Orders"], {
    description: "Reads one order with its lines, the customer and the address.\n\nAn order that is older than **two years** has no address any more.",
    responses: [...answers(ref("Order")), { status: "404", description: "Nothing has this number", schema: ref("Message") }],
    saved: [
      { name: "Read an order for a complaint", description: "Used to answer a customer.", created_by: "maya.chen@example.com", values: { path_params: { order_id: "10482" } } },
      { name: "Order with a gift", description: "Checks that the gift wrap is in the lines.", created_by: "sam.okafor@example.com", values: { path_params: { order_id: "10377" } } },
      { name: "Order from the archive", created_by: "sam.okafor@example.com" },
    ],
  }),
  op("create_order", "POST", "/orders", "Creates an order", ["Orders"], {
    description: "Creates an order and **reserves the stock**.\n\nThe order is paid later, with `pay_order`. Without a payment it is canceled after 30 minutes.\n\n- At most 200 lines\n- Prices are taken from the shop, not from the request",
    parameters: [{ name: "Idempotency-Key", in: "header", required: true, description: "The same key twice creates only one order", schema: { type: "string" } }],
    body: json(ref("NewOrder")),
    responses: answers(ref("Order"), "201", "It was created"),
  }),
  op("update_order", "PATCH", "/orders/{order_id}", "Changes the address or the note of an order", ["Orders"], { body: json(group({ address: ref("Address"), note: text() })) }),
  op("cancel_order", "POST", "/orders/{order_id}/cancel", "Cancels an order that was not sent yet", ["Orders"]),
  op("list_returns", "GET", "/returns", "Lists returns", ["Returns", "Search"], { parameters: [since, limit], responses: page(group({ id: text(), order_id: text() }, ["id"])) }),
  op("get_return", "GET", "/returns/{return_id}", "Reads one return", ["Returns"]),
  op("accept_return", "POST", "/returns/{return_id}/accept", "Accepts a return and pays the money back", ["Returns", "Orders", "Customers", "Payments"]),
  op("list_customers", "GET", "/customers", "Lists customers", ["Customers", "Search"], { parameters: [since, limit], responses: page(ref("Wide")) }),
  op("get_customer", "GET", "/customers/{customer_id}", "Reads one customer", ["Customers"]),
  op("delete_customer", "DELETE", "/customers/{customer_id}", "Deletes a customer and all personal data", ["Customers"]),
  op("create_access", "POST", "/customers/{customer_id}/access", "Gives a customer a sign-in", ["Customers"], { body: json(group({ mail: text(), password: text("At least 12 characters") }, ["mail", "password"])) }),
  op("list_stores", "GET", "/stores", "Lists stores", ["Stores"], { responses: page(group({ id: text(), city: text() }, ["id"])) }),
  op("store_hours", "GET", "/stores/{store_id}/hours", "Reads the opening hours of a store", ["Stores"]),
  op("set_store_hours", "PUT", "/stores/{store_id}/hours", "Replaces the opening hours of a store", ["Stores"], { body: json(list(group({ day: text("", { enum: ["monday", "tuesday", "wednesday"] }), opens: text(), closes: text() }, ["day"]))) }),
  op("stock_level", "GET", "/stock/{product_id}", "Reads how many are in stock in each store", ["Stock"]),
  op("list_products", "GET", "/products", "Lists products", ["Products"], { deprecated: true, parameters: [{ name: "category", in: "query", schema: { type: "string" } }], responses: page(ref("Category")) }),
  op("ping", "GET", "/ping", "", [], { responses: [] }),
];

const graph = (id: string, kind: "query" | "mutation", summary: string, topic: string, parameters: Parameter[], document: string, variables: string): MockOp =>
  ({ operation_id: id, spec: "", method: kind, path: `${kind}.${id}`, summary, topics: [topic], reads: kind === "query", kind: "graphql", parameters, document, variables, responses: [{ status: "", schema: ref("Order") }] });

const crm: MockOp[] = [
  graph("orders", "query", "Finds orders", "Orders", [{ name: "first", in: "argument", description: "How many. 20 without it", schema: { type: "integer" } }, { name: "filter", in: "argument", description: "Which orders", schema: group({ state: text("", { enum: ["NEW", "PAID", "SENT"] }), since: text("", { format: "date" }) }) }],
    "query Orders($first: Int, $filter: OrderFilter) {\n  orders(first: $first, filter: $filter) {\n    id\n    state\n    customer { id name }\n  }\n}", '{\n  "first": 20,\n  "filter": {"state": "NEW"}\n}'),
  graph("order", "query", "Reads one order", "Orders", [{ name: "id", in: "argument", required: true, schema: { type: "string" } }], "query Order($id: ID!) {\n  order(id: $id) {\n    id\n    state\n    lines { product_id amount }\n  }\n}", '{"id": "<text>"}'),
  graph("createNote", "mutation", "Writes a note on a customer", "Customers", [{ name: "input", in: "argument", required: true, description: "The note", schema: group({ customerId: text(), text: text() }, ["customerId", "text"]) }],
    "mutation CreateNote($input: NoteInput!) {\n  createNote(input: $input) {\n    id\n  }\n}", '{\n  "input": {"customerId": "<text>", "text": "<text>"}\n}'),
];

const soap = (id: string, summary: string, reads: boolean): MockOp => ({
  operation_id: id, spec: "", method: "POST", path: `/Invoices.svc/${id}`, summary, topics: ["Invoices"], reads, kind: "soap",
  body: json(group({ InvoiceNumber: text(), WithLines: { type: "boolean" } }, ["InvoiceNumber"])),
  responses: [
    { status: "200", description: "The invoice", schema: group({ Invoice: group({ Number: text(), Total: { type: "number" }, Paid: { type: "boolean" } }) }) },
    { status: "500", description: "The service could not answer", schema: group({ Fault: group({ Reason: text() }) }) },
  ],
});
const invoices = [soap("GetInvoice", "Reads one invoice", false), soap("SendInvoice", "Sends an invoice again", false)];

const THINGS = ["orders", "returns", "customers", "stores", "products", "payments", "deliveries", "vouchers", "staff", "suppliers"];
const VERBS: [string, string][] = [["Reads", "GET"], ["Lists", "GET"], ["Creates", "POST"], ["Changes", "PATCH"], ["Deletes", "DELETE"]];
const many = Array.from({ length: 3000 }, (_, i) => {
  const thing = THINGS[i % 10]!, [verb, method] = VERBS[Math.floor(i / 10) % 5]!, region = Math.floor(i / 50) + 1;
  const path = `/v${(region % 3) + 1}/region-${region}/${thing}${/Lists|Creates/.test(verb) ? "" : "/{id}"}`;
  return op(`${verb.slice(0, -1).toLowerCase()}_${thing}_${region}`, method, path, `${verb} ${thing} of region ${region}`, [thing[0]!.toUpperCase() + thing.slice(1)], { spec: ["warehouse", "warehouse-admin", "warehouse-reports"][region % 3] });
});

const LONG = "Weekly sales by store, region and district, with returns and exchanges, compared with the same week of the year before and with the plan";
const longest = [
  op("retrieve_the_sales_of_every_store_with_returns_and_exchanges_for_the_chosen_week_and_year", "GET", `/v3/${"regional-operations/{region_id}/stores/{store_id}/weekly-sales/".repeat(3)}all`, LONG, ["Weekly sales by store, region and district", "Stores", "Returns"], { description: `# How it works\n\n${"An order can be read for ten years. ".repeat(60)}\n\n| State | Meaning |\n|---|---|\n| new | Not paid |\n\n${"The numbers are those of the evening before. ".repeat(30)}`, parameters: Array.from({ length: 40 }, (_, i): Parameter => ({ name: `filter_${i + 1}`, in: "query", required: i > 35, description: `Only what fits filter ${i + 1}`, schema: { type: "string" } })) }),
  ...shop,
];

/** The operations that the description of one part of an API catalog names. */
function described(content = "{}", spec: string, base = ""): MockOp[] {
  interface Raw { summary?: string; description?: string; operationId?: string; tags?: string[]; parameters?: Parameter[]; requestBody?: { required?: boolean; content?: Record<string, { schema?: Schema }> }; responses?: Record<string, { description?: string; content?: Record<string, { schema?: Schema }> }> }
  const doc = JSON.parse(content) as { servers?: { url: string }[]; paths?: Record<string, Record<string, Raw>> };
  const prefix = base || new URL(doc.servers?.[0]?.url ?? "https://api.example.com").pathname.replace(/\/$/, "");
  const schemaIn = (all?: Record<string, { schema?: Schema }>) => Object.values(all ?? {})[0]?.schema;
  return Object.entries(doc.paths ?? {}).flatMap(([path, methods]) => Object.entries(methods).map(([name, raw]) => {
    const method = name.toUpperCase();
    const body = raw.requestBody && { as: "json" as const, required: raw.requestBody.required, schema: schemaIn(raw.requestBody.content) };
    return op(raw.operationId ?? `${method} ${path}`, method, prefix + path, raw.summary ?? "", raw.tags ?? [], {
      spec, description: raw.description, body, parameters: raw.parameters ?? [],
      responses: Object.entries(raw.responses ?? {}).map(([status, r]) => ({ status, description: r.description, schema: schemaIn(r.content) })),
    });
  }));
}

const inCatalog = (id: string): MockOp[] => Object.entries(mockCatalogSpecs[id] ?? {}).flatMap(([name, spec]) => described(spec.content, name, spec.base_path));

export interface MockService {
  name: string;
  kind: "api" | "graphql";
  description: string;
  url: string;
  listed: boolean;
  /** Only what the person may use. */
  ops: MockOp[];
  /** There are more that they may not. */
  more?: boolean;
  unread?: { name: string; reason?: string }[];
}

const service = (name: string, description: string, url: string, ops: MockOp[], more: Partial<MockService> = {}): MockService => ({ name, kind: "api", description, url, listed: true, ops, ...more });

export const mockServices: MockService[] = [
  service("shop", "Orders, returns, customers and stores of the web shop", "https://api.shop.example", shop),
  service("acme-billing-api", "ACME billing and subscriptions", "https://api.stripe.com", inCatalog("stripe-api-2025-01").filter((o) => !["/v1/charges", "/v1/payment_intents"].includes(o.path) || o.reads), { more: true }),
  service("acme-crm", "ACME revenue operations CRM", "https://acme.my.salesforce.com", inCatalog("salesforce-rest-2025-01").filter((o) => o.method !== "DELETE"), { more: true }),
  service("courier", "Parcels on their way", "https://courier.example", [], { listed: false }),
  service("customer-notes", "Notes and contacts of the sales team", "https://crm.example/graphql", crm, { kind: "graphql" }),
  service("invoices", "Invoices of the accounting system", "https://erp.example/Invoices.svc", invoices),
  service("payroll", "Salaries", "https://payroll.example", [], { more: true }),
  service("regional-operations-and-store-support-reporting-shop-read-only", LONG, `https://${"regional-operations.".repeat(6)}example/api/v3`, longest, { unread: [{ name: "returns" }, { name: "vouchers" }] }),
  service("warehouse", "Everything the warehouses of all regions can do", "https://warehouse.example/api", many),
  ...Array.from({ length: 52 }, (_, i) => service(`supplier-${i + 1}`, `Prices and deliveries of supplier ${i + 1}`, `https://supplier-${i + 1}.example`, shop.slice(0, (i % 8) + 1))),
];

/** What the operations of an API catalog are, and which of its parts cannot be read. */
export function mockCatalogOps(id: string): Pick<MockService, "ops" | "unread"> {
  if (id === "shop-3") return { ops: shop, unread: [{ name: "vouchers", reason: "It is not a valid OpenAPI description." }] };
  if (id === "customer-notes-1") return { ops: crm };
  if (id === "invoices-12") return { ops: invoices };
  return { ops: inCatalog(id) };
}
