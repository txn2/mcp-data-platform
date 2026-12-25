import type { ApiDescription } from "@/api/admin/hooks/catalogDocuments";
import { ago } from "./insights";

// The descriptions of APIs that the scans keep (#3455), in every format and state.

const yaml = (title: string) => `openapi: 3.0.3
info:
  title: ${title}
  version: "2.4"
servers:
  - url: https://api.example.com/v2
paths:
  /invoices:
    get:
      operationId: listInvoices
      summary: Invoices, newest first.
      parameters:
        - name: state
          in: query
          schema:
            type: string
            enum: [open, paid, late]
      responses:
        "200":
          description: The invoices.
  /payments:
    post:
      operationId: createPayment
      responses:
        "201":
          description: The payment was created.
`;

const ONE_LINE = JSON.stringify({ openapi: "3.0.0", info: { title: "Old billing", version: "1.0" }, paths: { "/customers": { get: { operationId: "listCustomers", responses: { 200: { description: "The customers." } } } } } });
const GRAPHQL = `type Query {
  order(id: ID!): Order
  orders(first: Int, after: String): OrderConnection
}

type Mutation {
  createOrder(input: CreateOrderInput!): Order
}
`;
const RECORDS = Array.from({ length: 3000 }, (_, i) => `type Record${i + 1} {\n  id: ID!\n  name: String\n}\n`).join("\n");

const TYPES = { openapi_yaml: "application/yaml", openapi_json: "application/json", graphql: "application/graphql" };

type Seed = [filename: string, connection: string, format: ApiDescription["format"], text: string, changes: number, days: number, more?: Partial<ApiDescription>];

const SEEDS: Seed[] = [
  ["billing.yaml", "acme-billing-api", "openapi_yaml", yaml("Billing"), 3, 6, { api_catalog: "billing-2" }],
  ["old-billing.json", "acme-old-billing", "openapi_json", ONE_LINE, 0, 131, { state: "connection_deleted" }],
  ["billing-2024.yaml", "acme-billing-api", "openapi_yaml", yaml("Billing 2024"), 1, 49, { state: "missing", missing_since: ago(20), api_catalog: "billing-2" }],
  ["ledger.json", "acme-ledger-api", "openapi_json", `${JSON.stringify(JSON.parse(ONE_LINE), null, 2)}\n`, 2, 30, { made_from: "wsdl", api_catalog: "ledger" }],
  ["schema.graphql", "acme-orders-graphql", "graphql", `${GRAPHQL}\n${RECORDS}`, 6, 0.3, { size_bytes: 1_420_000 }],
  ["schema.graphql", "acme-partners-graphql", "graphql", GRAPHQL, 0, 2],
  ["empty.yaml", "acme-analytics-api", "openapi_yaml", "", 0, 4],
  [`the-description-of-every-operation-of-the-services-for-regional-operations-and-store-support-${"with-returns-".repeat(6)}.yaml`, "acme-erp-api", "openapi_yaml", yaml("Regional operations").repeat(40), 12_345, 1, { api_catalog: "erp" }],
  ...Array.from({ length: 50 }, (_, i): Seed => [`${["orders", "stock", "people", "messages"][i % 4]}-${i + 1}.yaml`, `service-${String(Math.floor(i / 2) + 1).padStart(3, "0")}`, "openapi_yaml", yaml(`Service ${i + 1}`), i % 9, 3 + i * 5]),
];

const texts = new Map<string, string>();
const keyOf = ({ connection_kind, connection, filename }: Pick<ApiDescription, "connection_kind" | "connection" | "filename">) => `${connection_kind}/${connection}/${filename}`;

export const mockDescriptions: (ApiDescription & { reference: string; version: number })[] = SEEDS.map(([filename, connection, format, text, changes, days, more = {}], i) => {
  const kind = format === "graphql" ? "graphql" as const : "api" as const;
  const one = {
    id: `description-${i + 1}`, reference: `mcp:schema_document:(${kind},${connection},"${filename}")`, connection_kind: kind, connection, filename, mime_type: TYPES[format],
    size_bytes: new Blob([text]).size, version: changes + 1, updated_at: ago(days), format, state: "read" as const, changes, ...more,
  };
  texts.set(keyOf(one), text);
  return one;
});

export const descriptionText = (kind: string, connection: string, filename: string) => texts.get(`${kind}/${connection}/${filename}`);
