import type { ToolSchema } from "@/api/admin/types";

// ---------------------------------------------------------------------------
// Tool Schemas — 14 unique tools
// ---------------------------------------------------------------------------

export const mockToolSchemas: Record<string, ToolSchema> = {
  trino_query: {
    name: "trino_query",
    kind: "trino",
    description:
      "Execute a SQL query against Trino and return results. Supports SELECT queries only. Results are limited to prevent excessive data transfer.",
    parameters: {
      type: "object",
      required: ["sql"],
      properties: {
        sql: {
          type: "string",
          description: "The SQL query to execute",
          format: "sql",
        },
        limit: {
          type: "integer",
          description: "Maximum number of rows to return",
          default: 100,
        },
        timeout_seconds: {
          type: "integer",
          description: "Query timeout in seconds",
          default: 30,
        },
        format: {
          type: "string",
          description: "Output format for results",
          enum: ["json", "csv", "markdown"],
          default: "markdown",
        },
      },
    },
  },
  trino_explain: {
    name: "trino_explain",
    kind: "trino",
    description:
      "Get the execution plan for a SQL query. Use this to understand how Trino will execute a query and identify potential performance issues.",
    parameters: {
      type: "object",
      required: ["sql"],
      properties: {
        sql: {
          type: "string",
          description: "The SQL query to explain",
          format: "sql",
        },
        type: {
          type: "string",
          description: "Type of explain output",
          enum: ["logical", "distributed", "io", "validate"],
          default: "logical",
        },
      },
    },
  },
  trino_browse: {
    name: "trino_browse",
    kind: "trino",
    description:
      "Browse Trino catalogs, schemas, and tables. Omit all parameters to list catalogs; provide catalog to list schemas; provide catalog and schema to list tables.",
    parameters: {
      type: "object",
      required: [],
      properties: {
        catalog: {
          type: "string",
          description: "Catalog name. Omit to list all catalogs.",
        },
        schema: {
          type: "string",
          description: "Schema name. Requires catalog. Omit to list schemas.",
        },
        pattern: {
          type: "string",
          description: "LIKE pattern to filter tables (only when listing tables)",
        },
      },
    },
  },
  trino_describe_table: {
    name: "trino_describe_table",
    kind: "trino",
    description:
      "Get detailed information about a table including column names, types, and optionally a sample of data.",
    parameters: {
      type: "object",
      required: ["catalog", "schema", "table"],
      properties: {
        catalog: {
          type: "string",
          description: "The catalog containing the table",
        },
        schema: {
          type: "string",
          description: "The schema containing the table",
        },
        table: {
          type: "string",
          description: "The table name to describe",
        },
        include_sample: {
          type: "boolean",
          description: "Include sample rows in the output",
          default: false,
        },
      },
    },
  },
  search: {
    name: "search",
    kind: "search",
    description:
      "Search everything the platform knows: the catalog's datasets, the glossary, tags and domains, knowledge pages, memory, assets, prompts, API endpoints and connections. Each result carries a reference that fetch reads in full.",
    parameters: {
      type: "object",
      required: ["query"],
      properties: {
        query: {
          type: "string",
          description: "What to look for",
        },
        limit: {
          type: "integer",
          description: "Maximum number of results",
          default: 10,
        },
      },
    },
  },
  fetch: {
    name: "fetch",
    kind: "search",
    description:
      "Read one reference a search result carries in full: a dataset with its columns, curation, lineage and query availability, a glossary term, a knowledge page.",
    parameters: {
      type: "object",
      required: ["ref"],
      properties: {
        ref: {
          type: "string",
          description: "The reference to read, e.g. mcp:dataset:(trino,acme,iceberg.sales.daily_sales)",
        },
      },
    },
  },
  s3_list: {
    name: "s3_list",
    kind: "s3",
    description:
      "List the buckets of an S3 connection, or the objects in one bucket. With no bucket: every bucket the connection can see. With a bucket: the objects under an optional prefix, grouped by an optional delimiter, up to max_keys per page, continued with continuation_token.",
    parameters: {
      type: "object",
      required: [],
      properties: {
        bucket: {
          type: "string",
          description: "Bucket to list objects in; omit it to list the connection's buckets",
        },
        prefix: {
          type: "string",
          description: "Only objects whose key starts with this prefix",
        },
        delimiter: {
          type: "string",
          description: "Groups keys at this character, commonly '/' to list one folder level",
        },
        max_keys: {
          type: "integer",
          description: "Objects per page, 1-1000",
          default: 1000,
        },
        continuation_token: {
          type: "string",
          description: "The next_continuation_token of the previous page",
        },
      },
    },
  },
  s3_object: {
    name: "s3_object",
    kind: "s3",
    description:
      "Act on one S3 object by (bucket, key). action is one of get, metadata, put, copy, delete, presign. put, copy and delete are refused on a read-only connection, and the refusal names the connection.",
    parameters: {
      type: "object",
      required: ["action", "bucket", "key"],
      properties: {
        action: {
          type: "string",
          description: "One of get, metadata, put, copy, delete, presign",
        },
        bucket: {
          type: "string",
          description: "Bucket holding the object",
        },
        key: {
          type: "string",
          description: "Key (path) of the object",
        },
        content: {
          type: "string",
          description: "put: the content to upload, as text or as base64 when is_base64 is true",
        },
        content_type: {
          type: "string",
          description: "put: MIME type of the content",
        },
        dest_bucket: {
          type: "string",
          description: "copy: destination bucket (default: the same bucket)",
        },
        dest_key: {
          type: "string",
          description: "copy: destination key",
        },
        method: {
          type: "string",
          description: "presign: GET for a download link (default) or PUT for an upload link",
        },
        expires_in: {
          type: "integer",
          description: "presign: seconds until the URL expires",
          default: 3600,
        },
      },
    },
  },
  crm_search_accounts: {
    name: "crm_search_accounts",
    title: "Search Accounts",
    kind: "mcp",
    description:
      "Search CRM accounts by name, industry, or region. Proxied from the upstream CRM MCP server; responses are enriched with catalog context.",
    parameters: {
      type: "object",
      required: ["query"],
      properties: {
        query: {
          type: "string",
          description: "Free-text search across account names and domains",
        },
        industry: {
          type: "string",
          description: "Filter by industry",
        },
        limit: {
          type: "integer",
          description: "Maximum number of accounts to return",
          default: 25,
        },
      },
    },
  },
  crm_get_account: {
    name: "crm_get_account",
    title: "Get Account",
    kind: "mcp",
    description:
      "Fetch a single CRM account by ID. Response includes Trino query availability so agents know how to drill into transactional data.",
    parameters: {
      type: "object",
      required: ["account_id"],
      properties: {
        account_id: {
          type: "string",
          description: "The CRM account identifier",
        },
      },
    },
  },
  crm_list_opportunities: {
    name: "crm_list_opportunities",
    title: "List Opportunities",
    kind: "mcp",
    description:
      "List sales opportunities for an account. Each opportunity stage is resolved to its business glossary definition.",
    parameters: {
      type: "object",
      required: ["account_id"],
      properties: {
        account_id: {
          type: "string",
          description: "The CRM account identifier",
        },
        stage: {
          type: "string",
          description: "Filter by sales stage",
          enum: ["prospecting", "qualification", "proposal", "closed_won", "closed_lost"],
        },
      },
    },
  },
};

// The hints each mock tool advertises in tools/list (#1706), in the three
// shapes a deployment serves: reads, a write that states whether it destroys,
// and gateway tools whose upstream publishes no annotations (the crm_* tools).
const mockReadAnnotations = { readOnlyHint: true, idempotentHint: true };
for (const name of [
  "trino_query",
  "trino_explain",
  "trino_browse",
  "trino_describe_table",
  "search",
  "fetch",
  "s3_list",
]) {
  mockToolSchemas[name]!.annotations = { ...mockReadAnnotations };
}
mockToolSchemas.s3_object!.annotations = {
  readOnlyHint: false,
  destructiveHint: true,
  idempotentHint: false,
};
