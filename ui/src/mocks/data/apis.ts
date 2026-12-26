import type { APIRouteConnection, APIRouteConnectionList } from "@/api/admin/types";
import { mockCatalogSpecs } from "./catalogs";

// The operations that the rules of a persona are written about (#1479).
//
// The operations are not written out here: they are derived from the same
// OpenAPI documents the catalog fixtures already hold, by the same rules the
// platform applies (an operationId or a synthesized "METHOD path", the spec's
// base path prepended, parameters and bodies flattened). A second hand-written
// list would drift from the specs it claims to describe, and the drift would
// look like a working page.

/** METHODS is the verb set the platform walks a path item for. */
const METHODS = ["get", "post", "put", "patch", "delete", "head", "options"] as const;

type Operation = APIRouteConnection["operations"][number];

interface RawOperation {
  summary?: string;
  operationId?: string;
  tags?: string[];
}

interface RawSpec {
  servers?: { url?: string }[];
  paths?: Record<string, Record<string, RawOperation>>;
}

/** specBasePath is the prefix a spec's operations carry when it is read outside
 * a connection: the operator's override, or the path of its first server. */
function specBasePath(content: string, override?: string): string {
  if (override) return override;
  const spec = JSON.parse(content) as RawSpec;
  const url = spec.servers?.[0]?.url;
  if (!url) return "";
  try {
    const path = new URL(url).pathname.replace(/\/$/, "");
    return path === "/" ? "" : path;
  } catch {
    return "";
  }
}

/** walkSpec visits every operation in a document, in (path, method) order. */
function walkSpec(
  content: string,
  visit: (method: string, path: string, op: RawOperation) => void,
): void {
  const spec = JSON.parse(content) as RawSpec;
  const paths = Object.entries(spec.paths ?? {}).sort(([a], [b]) => a.localeCompare(b));
  for (const [path, item] of paths) {
    for (const method of METHODS) {
      const op = item[method];
      if (op) visit(method.toUpperCase(), path, op);
    }
  }
}

/** operationsFromSpec is the index one spec parses to. */
function operationsFromSpec(
  content: string,
  specName: string,
  basePath: string,
): Operation[] {
  const out: Operation[] = [];
  walkSpec(content, (method, path, op) => {
    out.push({
      operation_id: op.operationId || `${method} ${path}`,
      method,
      path: basePath + path,
      summary: op.summary,
      tags: op.tags,
      spec: specName,
    });
  });
  return out;
}

/** MockAPIConnection ties a connection to the catalog whose specs describe it,
 * which is what the api-gateway toolkit does with catalog_id. */
interface MockAPIConnection {
  name: string;
  description: string;
  base_url: string;
  auth_mode: string;
  catalog_id: string;
}

const mockAPIConnections: MockAPIConnection[] = [
  {
    name: "acme-billing-api",
    description: "ACME billing and subscriptions",
    base_url: "https://api.stripe.com",
    auth_mode: "bearer",
    catalog_id: "stripe-api-2025-01",
  },
  {
    name: "acme-crm",
    description: "ACME revenue operations CRM",
    base_url: "https://acme.my.salesforce.com",
    auth_mode: "oauth2_client_credentials",
    catalog_id: "salesforce-rest-2025-01",
  },
];

/** catalogOperations is one connection's whole index, narrowed by nothing.
 *
 * It is what the persona editor writes rules against: an operator writing rules
 * for one persona is not that persona, so the authoring surface shows what
 * exists rather than what the reader reaches (#1479). */
function catalogOperations(conn: MockAPIConnection): Operation[] {
  const specs = mockCatalogSpecs[conn.catalog_id] ?? {};
  const out: Operation[] = [];
  for (const [specName, spec] of Object.entries(specs)) {
    const basePath = specBasePath(spec.content ?? "{}", spec.base_path);
    out.push(...operationsFromSpec(spec.content ?? "{}", specName, basePath));
  }
  return out.sort(
    (a, b) =>
      (a.spec ?? "").localeCompare(b.spec ?? "") ||
      a.path.localeCompare(b.path) ||
      a.method.localeCompare(b.method),
  );
}

/** mockAPIRouteConnections is the payload of the persona editor's inventory
 * route: every api-kind connection with every operation its catalog declares. */
export function mockAPIRouteConnections(): APIRouteConnectionList {
  const connections = mockAPIConnections.map((conn) => ({
    name: conn.name,
    description: conn.description,
    base_url: conn.base_url,
    auth_mode: conn.auth_mode,
    catalog_id: conn.catalog_id,
    operations: catalogOperations(conn),
  }));
  return { connections, total: connections.length };
}
