import type { Finding, Part } from "@/api/applications/types";
import { scriptIn } from "./appMake";

// "warehouse": twenty automations over twenty tables, the size the diagram and
// the list of parts are made for.

export const WAREHOUSE_SCRIPTS = [
  "Load orders", "Load order lines", "Sync customers", "Sync addresses", "Sync products", "Sync prices", "Sync stock", "Record stock moves", "Load warehouses", "Track order status",
  "Load payments", "Post refunds", "Load shipments", "Load shipment items", "Sync carriers", "Build invoices", "Build invoice lines", "Apply promos", "Daily summary", "Weekly report",
];
export const WAREHOUSE_TABLES = [
  "customer", "customer_address", "product", "product_price", "stock_level", "stock_move", "warehouse", "order", "order_line", "order_status", "payment", "refund", "refund_reason", "shipment",
  "shipment_item", "carrier", "invoice", "invoice_line", "promo", "sync_cursor",
];
/** For each automation, the tables it reads and writes, by their place above. */
export const WAREHOUSE_READS = [
  [0, 2], [7, 2], [19], [0], [19], [2, 18], [2, 6, 19], [2, 4, 6], [], [7, 13], [7, 0, 11], [7, 8, 10, 12], [7, 6, 15],
  [13, 8], [19], [7, 0, 10, 11, 1], [16, 8, 3], [2, 7], [7, 8, 10, 11, 13, 0], [7, 8, 9, 10, 11, 16, 17, 4],
];
export const WAREHOUSE_WRITES = [[7], [8], [0], [1], [2], [3], [4], [5], [6], [9], [10], [11, 9], [13], [14], [15], [16], [17], [18], [], []];

const OWNER = "sarah.chen@example.com";
const LAST_MONTH = new Date(Date.now() - 30 * 86_400_000).toISOString();
export const warehouseId = (i: number) => `wh-${String(i + 1).padStart(2, "0")}`;
const base = { state: "ok" as const, owner_email: OWNER, added_by: OWNER, added_at: LAST_MONTH, updated_at: LAST_MONTH };

export const WAREHOUSE_PARTS: Part[] = [
  ...WAREHOUSE_SCRIPTS.map((name, i) => ({ ...base, kind: "script" as const, id: warehouseId(i), name, latest_version: 1, event_sources: i === 6 ? ["stock-events"] : [] })),
  { ...base, kind: "source", id: "stock-events", name: "stock-events", latest_version: null, requests_last_day: 96 },
  { ...base, kind: "schema", id: "acme-shop/wh", name: "wh", latest_version: null },
];

const tableNode = (j: number) => `table:acme-shop/wh.${WAREHOUSE_TABLES[j]}`;
const inFindings = (role: "reads" | "may_write", i: number) => scriptIn(role, warehouseId(i), WAREHOUSE_SCRIPTS[i]!);
const unwritten = (j: number, reader: number): Finding => ({
  kind: "unwritten_table", node: tableNode(j), blocks: false,
  message: `“${WAREHOUSE_SCRIPTS[reader]}” reads the table “${WAREHOUSE_TABLES[j]}”, but no part of this application is known to write it. “${WAREHOUSE_SCRIPTS[14]}” may, because it chooses a table when it runs.`,
  parts: [inFindings("reads", reader), { role: "table", node: tableNode(j), kind: "table", label: WAREHOUSE_TABLES[j]! }, inFindings("may_write", 14)],
});
export const WAREHOUSE_FINDINGS: Finding[] = [unwritten(12, 11), unwritten(19, 2)];
