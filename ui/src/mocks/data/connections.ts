import type { ConnectionInstance } from "@/api/admin/types";

// The connections that the other pages of the mock portal name.

export const mockConnectionInstances: ConnectionInstance[] = [
  {
    kind: "trino",
    name: "acme-warehouse",
    config: {
      host: "trino.internal",
      port: 8443,
      catalog: "warehouse",
      user: "mcp-data-platform",
      tls: true,
    },
    description:
      "Production data warehouse with the **retail**, **inventory**, and **analytics** schemas.\n\nBacks the analyst persona's day-to-day querying and is the default `trino_query` target.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-19T16:40:00Z",
  },
  {
    kind: "trino",
    name: "acme-staging",
    config: {
      host: "trino-staging.internal",
      port: 8443,
      catalog: "warehouse",
      user: "mcp-data-platform",
      tls: true,
    },
    description:
      "Staging Trino for testing schema changes and ETL pipelines before they reach `acme-warehouse`.",
    created_by: "sarah.chen@acme.example.com",
    updated_at: "2025-01-14T09:12:00Z",
  },
  {
    kind: "s3",
    name: "acme-data-lake",
    config: {
      bucket: "acme-data-lake-prod",
      region: "us-west-2",
      endpoint: "https://s3.us-west-2.amazonaws.com",
      prefix: "curated/",
    },
    description:
      "Raw data lake: ETL outputs, CDC streams, and ML training data.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-05T11:20:00Z",
  },
  {
    kind: "s3",
    name: "acme-reports",
    config: {
      bucket: "acme-reports-prod",
      region: "us-west-2",
      endpoint: "https://s3.us-west-2.amazonaws.com",
      prefix: "exports/",
    },
    description:
      "Generated reports and exported dashboards for stakeholder distribution.",
    created_by: "sarah.chen@acme.example.com",
    updated_at: "2025-01-17T08:02:00Z",
  },
  {
    kind: "mcp",
    name: "acme-crm-gateway",
    config: {
      endpoint: "https://crm-mcp.internal:9000/mcp",
      auth_mode: "oauth",
      oauth_grant: "authorization_code",
      oauth_authorization_url: "https://auth.acme.example.com/oauth2/authorize",
      oauth_token_url: "https://auth.acme.example.com/oauth2/token",
      // The platform registered itself with this server (#3249).
      oauth_registration: "automatic",
      oauth_client_id: "c_7f31ab02",
      oauth_client_secret: "[REDACTED]",
      oauth_registration_access_token: "[REDACTED]",
      oauth_registration_details: {
        method: "registered",
        issuer: "https://auth.acme.example.com",
        registered_at: "2025-01-21T15:30:00Z",
        registered_by: "sarah.chen@acme.example.com",
      },
      oauth_scope: "crm.read crm.write",
    },
    description:
      "Gateway-proxied CRM MCP server. Responses are auto-enriched with catalog context and Trino query availability via the cross-enrichment rules attached to this connection.",
    created_by: "sarah.chen@acme.example.com",
    updated_at: "2025-01-21T15:30:00Z",
  },
  {
    kind: "mcp",
    name: "acme-support-gateway",
    config: {
      endpoint: "https://support-mcp.internal:9100/mcp",
      auth_mode: "oauth",
      oauth_grant: "client_credentials",
      oauth_token_url: "https://auth.acme.example.com/oauth2/token",
      oauth_client_id: "acme-support-gateway",
      oauth_client_secret: "[REDACTED]",
      oauth_scope: "support.read",
    },
    description:
      "Gateway-proxied support-desk MCP server exposing ticket search and SLA lookups.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-20T10:15:00Z",
  },
  {
    // An api-kind OAuth connection in the canonical shape: auth_mode "oauth"
    // with the grant in oauth_grant, which is what migration 000050 produced
    // and what the admin API persists. The editor renders the whole OAuth
    // block for it (#1681).
    kind: "api",
    name: "acme-billing-api",
    config: {
      base_url: "https://billing.internal/api/v1",
      auth_mode: "oauth",
      oauth_grant: "authorization_code",
      oauth_authorization_url: "https://auth.acme.example.com/oauth2/authorize",
      oauth_token_url: "https://auth.acme.example.com/oauth2/token",
      oauth_client_id: "acme-billing-api",
      oauth_client_secret: "[REDACTED]",
      oauth_scope: "billing.read",
      oauth_endpoint_auth_style: "params",
      // The billing token endpoint states no expires_in (#2236).
      oauth_token_lifetime: "30m",
    },
    description:
      "HTTP API gateway over the internal billing service. Exposes invoice and subscription lookups as a single `api_invoke` tool with discovery.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-18T14:48:00Z",
  },
  {
    // A connection carrying both OAuth vocabularies, as a deployment
    // configured before they unified still can: the canonical keys are what it
    // authenticates with and the oauth2_* ones are inert. Its settings name
    // them and offer to remove them (#1682).
    kind: "api",
    name: "acme-analytics-api",
    config: {
      base_url: "https://analytics.internal/api/v1",
      auth_mode: "oauth",
      oauth_grant: "authorization_code",
      oauth_authorization_url: "https://auth.acme.example.com/oauth2/authorize",
      oauth_token_url: "https://auth.acme.example.com/oauth2/token",
      oauth_client_id: "PENDING-REPLACE-ME",
      oauth_client_secret: "[REDACTED]",
      oauth_scope: "analytics.readonly",
      oauth2_client_id: "acme-analytics-api",
      oauth2_client_secret: "[REDACTED]",
      oauth2_scopes: ["analytics.readonly"],
    },
    description:
      "Analytics reporting API. Carries both OAuth config vocabularies: the canonical keys are live and the legacy ones are ignored.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-22T11:10:00Z",
  },
  {
    // An upstream that issues an identifier and a signing key and expects the
    // client to mint its own short-lived assertion (#1648). The secret comes
    // back redacted, as it does from the real admin API.
    kind: "api",
    name: "acme-erp-api",
    config: {
      base_url: "https://erp.internal/api1/service",
      auth_mode: "signed_jwt",
      jwt_algorithm: "HS256",
      jwt_client_secret: "[REDACTED]",
      jwt_issuer: "CLIENTID-4f21ab",
      jwt_subject: "svc-integration",
      jwt_audience: "https://erp.internal/api1/service",
      jwt_token_lifetime: "300s",
      jwt_issued_at_skew: "30s",
      static_headers: { "x-erp-folder": "[REDACTED]" },
    },
    description:
      "ERP connected application. The platform mints a short-lived HS256 assertion per call from the client id and secret the ERP issued.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-19T09:05:00Z",
  },
  {
    // An upstream reached with the RFC 7523 jwt_bearer grant (#1734): the
    // platform signs an assertion with a registered key and exchanges it at the
    // token endpoint. The key comes back redacted, as it does from the real
    // admin API.
    kind: "api",
    name: "acme-ledger-api",
    config: {
      base_url: "https://ledger.example.com/services/data/v61.0",
      auth_mode: "oauth",
      oauth_grant: "jwt_bearer",
      oauth_token_url: "https://login.ledger.example.com/services/oauth2/token",
      oauth_scope: "api",
      jwt_algorithm: "RS256",
      jwt_private_key_pem: "[REDACTED]",
      jwt_key_id: "ledger-2026",
      jwt_issuer: "3MVG9-acme-ledger-consumer",
      jwt_subject: "integration@acme.example.com",
      jwt_audience: "https://login.ledger.example.com",
      jwt_token_lifetime: "180s",
      jwt_issued_at_skew: "30s",
    },
    description:
      "Ledger REST API reached unattended: the platform signs an RS256 assertion with the key the ledger registered and exchanges it for an access token (RFC 7523).",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-18T14:20:00Z",
  },
  {
    // A graphql connection holding a schema an operator uploaded, whose
    // endpoint answers the introspection query with a redirect to a sign-in
    // page. The platform keeps the uploaded schema and records the refusal
    // beside it (#1676); the Schema card has to show both (#1689).
    kind: "graphql",
    name: "acme-orders-graphql",
    config: {
      endpoint_url: "https://orders.internal/graphql",
      auth_mode: "api_key",
      api_key_header: "x-api-key",
      credential: "[REDACTED]",
      schema_validation: "strict",
      max_query_depth: 12,
      namespace_depth: 3,
    },
    description:
      "Order management GraphQL endpoint. Introspection is behind the sign-in redirect, so the schema is the one an operator uploaded.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-21T08:30:00Z",
  },
  {
    // A graphql connection the platform holds no schema for at all: the
    // endpoint refuses introspection and nobody has uploaded one, so
    // graphql_discover has nothing to list.
    kind: "graphql",
    name: "acme-partners-graphql",
    config: {
      endpoint_url: "https://partners.internal/graphql",
      auth_mode: "bearer",
      credential: "[REDACTED]",
      schema_validation: "warn",
    },
    description:
      "Partner portal GraphQL endpoint. Introspection is disabled and no schema has been supplied.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-21T09:05:00Z",
  },
  {
    // An application database (#2404): two migrations applied and one
    // pending, which the Migrations card lists and plans.
    kind: "appdb",
    name: "acme-shop",
    config: {
      host: "shop-db.internal",
      port: 5432,
      database: "shop",
      user: "shop_app",
      password: "[REDACTED]",
      sslmode: "verify-full",
    },
    description: "The shop application's own database.",
    created_by: "admin@acme.example.com",
    updated_at: "2025-01-22T10:00:00Z",
  },
];
