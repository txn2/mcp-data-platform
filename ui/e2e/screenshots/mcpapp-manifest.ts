/**
 * The tiles shipped with the platform, as screenshot subjects.
 *
 * A tile (MCP App) is one HTML document the platform serves as a UI resource;
 * an assistant shows it in a frame and talks to it over postMessage. So a
 * picture needs no running platform, only the document, the configuration the
 * server writes into it and a client that answers: `mcpapp-host.ts`.
 *
 * The data is the ACME Corp deployment the rest of the pictures show. It is
 * example data: no real company, address or credential appears in it.
 */

export interface McpAppRoute {
  /** The picture is `app-<slug>-<theme>.webp`. */
  slug: string;
  /** Directory under `apps/` holding the tile's index.html. */
  dir: string;
  /** What the server writes into the tile's `app-config`. */
  config: Record<string, unknown>;
  /** The tool's result. */
  data: unknown;
  /** What the server adds for the tile alone (`_meta`). */
  tile?: Record<string, unknown>;
  /** The width the assistant gives; the tile says its own height. */
  width: number;
  /** A text that is there only once the result is shown. */
  waitFor: string;
  /** Further pictures of the same tile, each after a press on a text in it. */
  views?: { suffix: string; press: string }[];
}

const brand = {
  brand_name: "ACME Corp",
  brand_url: "https://acme.example.com",
  logo_svg: "",
  logo_url: "",
};

export const mcpApps: McpAppRoute[] = [
  {
    slug: "platform-info",
    dir: "platform-info",
    config: brand,
    width: 760,
    waitFor: "You are connected to ACME Corp",
    views: [{ suffix: "agent-instructions", press: "Instructions for the assistant" }],
    tile: {
      connections: ["warehouse", "lakehouse", "orders", "weather"],
      questions: [
        "How did the stores do last week?",
        "Which products are low in stock?",
        "Draw the revenue of the last 12 months",
      ],
    },
    data: {
      name: "ACME Corp Data Platform",
      version: "1.126.7",
      description:
        "Use this MCP server for all questions about ACME Corp, a national retail company. Covers store locations, product catalog, sales transactions, customer data, and inventory management.",
      agent_instructions:
        "Discover before you act: call `search` first, then query. Persist every report with `save_asset` so it lands in the portal with a shareable link.",
      tags: [
        "ACME Corp",
        "retail",
        "sales",
        "transactions",
        "inventory",
        "stores",
        "products",
        "customers",
      ],
      portal_url: "https://portal.acme.example.com",
      toolkits: ["platform", "trino", "search", "s3"],
      toolkit_descriptions: {
        platform:
          "Core platform tools: deployment info, connection listing, and resource access.",
        trino: "Federated SQL across the warehouse and the object store.",
        search: "The catalog and everything else the platform knows: search, then fetch a result.",
        s3: "Object storage for exports and uploaded reference material.",
      },
      features: {
        semantic_enrichment: true,
        query_enrichment: true,
        storage_enrichment: true,
        audit_logging: true,
        knowledge_capture: true,
      },
      // The one persona the caller's roles mapped to, which is what the
      // response carries; there is no roster of every persona in it.
      persona: {
        name: "analyst",
        display_name: "Data Analyst",
        description: "Reads the warehouse and publishes findings to the portal.",
      },
    },
  },
  {
    slug: "query-results",
    dir: "query-results",
    config: {},
    width: 760,
    waitFor: "Southeast",
    tile: {
      sql: "SELECT region, count(*) AS stores, sum(revenue) AS revenue, sum(units) AS units\nFROM sales_by_store\nGROUP BY region",
      connection: "warehouse",
      ran: "August 29 at 10:12 AM UTC",
      sums: ["stores", "revenue", "units"],
    },
    data: {
      columns: [
        { name: "region", type: "varchar" },
        { name: "stores", type: "integer" },
        { name: "revenue", type: "double" },
        { name: "units", type: "integer" },
      ],
      rows: [
        { region: "Northeast", stores: 71, revenue: 4820150.5, units: 118420 },
        { region: "Southeast", stores: 94, revenue: 6310475.75, units: 152880 },
        { region: "Midwest", stores: 66, revenue: 3985200.0, units: 101340 },
        { region: "Southwest", stores: 58, revenue: 3420980.25, units: 88710 },
        { region: "West", stores: 103, revenue: 7104330.0, units: 169255 },
      ],
      stats: {
        row_count: 5,
        duration_ms: 412,
      },
    },
  },
];
