import type {
  SystemInfo,
  ToolInfo,
  ConnectionInfo,
} from "@/api/admin/types";

export const mockSystemInfo: SystemInfo = {
  name: "acme-data-platform",
  version: "1.55.11",
  commit: "a1b2c3d",
  build_date: "2025-01-15T10:30:00Z",
  description: "ACME Corporation Retail Data Platform",
  transport: "http",
  config_mode: "database",
  portal_title: "ACME Portal",
  brand_name: "ACME",
  brand_url: "https://acme.example.com",
  version_url: "https://acme.example.com/changelog",
  portal_logo: "",
  portal_logo_light: "",
  portal_logo_dark: "",
  features: {
    audit: true,
    oauth: true,
    knowledge: true,
    admin: true,
    database: true,
  },
  toolkit_count: 8,
  persona_count: 6,
  egress_deny_cidrs: ["203.0.113.0/24", "198.51.100.64/26", "2001:db8:40::/48"],
};

export const mockTools: ToolInfo[] = [
  // acme-warehouse (trino) — production data warehouse
  { name: "trino_query", toolkit: "acme-warehouse", kind: "trino", connection: "acme-warehouse", hidden: false },
  { name: "trino_describe_table", toolkit: "acme-warehouse", kind: "trino", connection: "acme-warehouse", hidden: false },
  { name: "trino_browse", toolkit: "acme-warehouse", kind: "trino", connection: "acme-warehouse", hidden: false },
  { name: "trino_explain", toolkit: "acme-warehouse", kind: "trino", connection: "acme-warehouse", hidden: false },
  // acme-staging (trino) — staging environment
  { name: "trino_query", toolkit: "acme-staging", kind: "trino", connection: "acme-staging", hidden: false },
  { name: "trino_describe_table", toolkit: "acme-staging", kind: "trino", connection: "acme-staging", hidden: false },
  // search — discovery across the catalog and everything else; no connection
  { name: "search", toolkit: "search", kind: "search", connection: "", hidden: false },
  { name: "fetch", toolkit: "search", kind: "search", connection: "", hidden: false },
  // acme-data-lake (s3) — raw data lake
  { name: "s3_list", toolkit: "acme-data-lake", kind: "s3", connection: "acme-data-lake", hidden: false },
  { name: "s3_object", toolkit: "acme-data-lake", kind: "s3", connection: "acme-data-lake", hidden: false },
  // acme-reports (s3) — generated reports
  { name: "s3_list", toolkit: "acme-reports", kind: "s3", connection: "acme-reports", hidden: false },
  { name: "s3_object", toolkit: "acme-reports", kind: "s3", connection: "acme-reports", hidden: false },
  // acme-platform (platform) — platform utilities
  { name: "save_asset", toolkit: "acme-platform", kind: "platform", connection: "acme-platform", hidden: false },
  { name: "memory_capture", toolkit: "acme-platform", kind: "platform", connection: "acme-platform", hidden: false },
  // acme-crm-gateway (mcp) — gateway-proxied upstream MCP server. These tools
  // carry semantic cross-enrichment rules (the platform's headline feature).
  { name: "crm_search_accounts", toolkit: "acme-crm-gateway", kind: "mcp", connection: "acme-crm-gateway", hidden: false },
  { name: "crm_get_account", toolkit: "acme-crm-gateway", kind: "mcp", connection: "acme-crm-gateway", hidden: false },
  { name: "crm_list_opportunities", toolkit: "acme-crm-gateway", kind: "mcp", connection: "acme-crm-gateway", hidden: false },
  // The tools of a calendar server, named as the gateway names them.
  ...["list_events", "get_event", "create_event", "update_event", "delete_event", "list_calendars", "find_free_time", "invite", "answer_invitation"].map((name) => ({ name: `calendar__${name}`, toolkit: "calendar", kind: "mcp", connection: "calendar", hidden: false })),
];

export const mockConnections: ConnectionInfo[] = [
  {
    kind: "trino",
    name: "acme-warehouse",
    connection: "acme-warehouse",
    tools: ["trino_query", "trino_describe_table", "trino_browse", "trino_explain"],
    hidden_tools: ["trino_explain"],
  },
  {
    kind: "trino",
    name: "acme-staging",
    connection: "acme-staging",
    tools: ["trino_query", "trino_describe_table"],
    hidden_tools: [],
  },
  {
    kind: "s3",
    name: "acme-data-lake",
    connection: "acme-data-lake",
    tools: ["s3_list", "s3_object"],
    hidden_tools: [],
  },
  {
    kind: "s3",
    name: "acme-reports",
    connection: "acme-reports",
    tools: ["s3_list", "s3_object"],
    hidden_tools: [],
  },
  {
    kind: "platform",
    name: "acme-platform",
    connection: "acme-platform",
    tools: ["save_asset", "memory_capture"],
    hidden_tools: [],
  },
  {
    kind: "mcp",
    name: "acme-crm-gateway",
    connection: "acme-crm-gateway",
    tools: ["crm_search_accounts", "crm_get_account", "crm_list_opportunities"],
    hidden_tools: [],
    health: {
      reachable: true,
      last_success: "2025-01-15T09:58:12Z",
      last_error: "",
    },
  },
];
