import type { InsightPagesResponse } from "@/api/admin/types";
import type { KnowledgePage } from "@/api/portal/types";

// mockKnowledgePages is a mutable in-memory store for the knowledge-pages MSW
// handlers (create/update/delete mutate it). Seeded with a spread of canonical
// pages across several tags so the browse view (count, tag facet, recency list)
// and content search have realistic material.
export const mockKnowledgePages: KnowledgePage[] = [
  {
    id: "kp-seed-1",
    slug: "fiscal-calendar",
    title: "Fiscal Calendar",
    summary: "How the company defines fiscal quarters.",
    body:
      "# Fiscal Calendar\n\nOur fiscal year starts in **February**.\n\n- Q1: February - April\n- Q2: May - July\n- Q3: August - October\n- Q4: November - January\n",
    tags: ["finance", "calendar"],
    created_by: "sarah.chen@example.com",
    updated_by: "sarah.chen@example.com",
    current_version: 2,
    created_at: "2026-06-01T10:00:00Z",
    updated_at: "2026-06-10T12:00:00Z",
  },
  {
    id: "kp-seed-2",
    slug: "revenue-definition",
    title: "Revenue Definition",
    summary: "What the amount column means.",
    body:
      "# Revenue Definition\n\nThe `amount` column is **gross margin before returns**, not gross revenue. Use `net_revenue` for top-line reporting.\n",
    tags: ["finance", "metrics"],
    created_by: "sarah.chen@example.com",
    updated_by: "sarah.chen@example.com",
    current_version: 1,
    created_at: "2026-06-05T09:00:00Z",
    updated_at: "2026-06-18T14:30:00Z",
  },
  {
    id: "kp-seed-3",
    slug: "customer-pii-handling",
    title: "Customer PII Handling",
    summary: "Which columns are personal data and how to treat them.",
    body:
      "# Customer PII Handling\n\n`email`, `phone`, and `address` are **PII**. Never join them into shared marts without masking. See the governance policy before exporting.\n",
    tags: ["governance", "pii"],
    created_by: "marcus.webb@example.com",
    updated_by: "marcus.webb@example.com",
    current_version: 3,
    created_at: "2026-05-20T08:00:00Z",
    updated_at: "2026-06-20T16:00:00Z",
  },
  {
    id: "kp-seed-4",
    slug: "daily-sales-table-guide",
    title: "daily_sales Table Guide",
    summary: "Grain, partitioning, and known gotchas for daily_sales.",
    body:
      "# daily_sales\n\nOne row per **store per day**. Partitioned by `date`. Backfills land 2 days late; do not trust the last 48 hours for finals.\n",
    tags: ["data-quality", "retail"],
    created_by: "sarah.chen@example.com",
    updated_by: "priya.nair@example.com",
    current_version: 4,
    created_at: "2026-04-12T11:00:00Z",
    updated_at: "2026-06-22T09:15:00Z",
  },
  {
    id: "kp-seed-5",
    slug: "returns-and-refunds",
    title: "Returns and Refunds Logic",
    summary: "How returns net against revenue and where they land.",
    body:
      "# Returns and Refunds\n\nReturns post to `refunds` with a negative `amount` and a `reason_code`. They net against revenue in the reporting layer, not at ingest.\n",
    tags: ["finance", "metrics", "data-quality"],
    created_by: "marcus.webb@example.com",
    updated_by: "marcus.webb@example.com",
    current_version: 2,
    created_at: "2026-05-02T13:00:00Z",
    updated_at: "2026-06-12T10:45:00Z",
  },
  {
    id: "kp-seed-6",
    slug: "store-hours-reference",
    title: "Store Hours Reference",
    summary: "Standard and holiday operating hours by region.",
    body:
      "# Store Hours\n\nStores open **09:00 local**. Holiday hours override the default; see the `store_calendar` dimension for exceptions.\n",
    tags: ["retail", "calendar"],
    created_by: "priya.nair@example.com",
    updated_by: "priya.nair@example.com",
    current_version: 1,
    created_at: "2026-06-08T15:00:00Z",
    updated_at: "2026-06-08T15:00:00Z",
  },
  {
    id: "kp-seed-7",
    slug: "data-onboarding-checklist",
    title: "Data Onboarding Checklist",
    summary: "What a new dataset needs before it is trusted.",
    body:
      "# Onboarding Checklist\n\n1. Owner assigned\n2. PII classified\n3. Freshness SLA set\n4. Description and tags applied\n5. Sample query reviewed\n",
    tags: ["onboarding", "governance"],
    created_by: "marcus.webb@example.com",
    updated_by: "sarah.chen@example.com",
    current_version: 5,
    created_at: "2026-03-30T09:30:00Z",
    updated_at: "2026-06-21T11:20:00Z",
  },
  {
    id: "kp-seed-8",
    slug: "lineage-and-freshness-slas",
    title: "Lineage and Freshness SLAs",
    summary: "Upstream sources and how fresh each mart is expected to be.",
    body:
      "# Lineage and Freshness\n\n`daily_sales` -> `sales_mart` -> `exec_dashboard`. SLA: marts refresh by **06:00 UTC**. Page the on-call if `exec_dashboard` is stale past 08:00.\n",
    tags: ["lineage", "sla", "data-quality"],
    created_by: "priya.nair@example.com",
    updated_by: "priya.nair@example.com",
    current_version: 2,
    created_at: "2026-05-15T07:00:00Z",
    updated_at: "2026-06-19T08:00:00Z",
  },
  {
    id: "kp-seed-9",
    slug: "net-revenue-definition",
    title: "Net Revenue Definition",
    summary: "net_revenue is gross sales minus returns, discounts, and tax. It is the only revenue figure used in board-level reporting, so always lead with it rather than gross.",
    body: "# Net Revenue Definition\n\nnet_revenue is gross sales minus returns, discounts, and tax. It is the only revenue figure used in board-level reporting, so always lead with it rather than gross.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.retail.daily_sales), served from mcp:connection:(trino,acme-warehouse). The board view of this figure is [Q4 Revenue Dashboard](mcp:asset:ast-001).\n\nRelated pages: [Revenue Definition](mcp:knowledge_page:kp-seed-2), [Returns and Refunds Logic](mcp:knowledge_page:kp-seed-5).\n" +
      "\n[Daily Sales Report](mcp:script:script-001) refreshes the dashboard every weekday.\n",
    tags: ["finance","revenue","metrics","reporting"],
    created_by: "sarah.chen@example.com",
    updated_by: "marcus.johnson@example.com",
    current_version: 1,
    created_at: "2026-05-05T09:00:00Z",
    updated_at: "2026-06-21T12:00:00Z",
  },
  {
    id: "kp-seed-10",
    slug: "inventory-snapshot-grain",
    title: "Inventory Snapshot Grain",
    summary: "inventory_snapshot is one row per SKU per store per day. The on_hand count is the end-of-day position; intraday movements are not captured here.",
    body: "# Inventory Snapshot Grain\n\ninventory_snapshot is one row per SKU per store per day. The on_hand count is the end-of-day position; intraday movements are not captured here.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.inventory.inventory_levels).\n\nRelated pages: [Supply Chain Lead Times](mcp:knowledge_page:kp-seed-14), [daily_sales Table Guide](mcp:knowledge_page:kp-seed-4).\n",
    tags: ["inventory","schema","retail","data-quality"],
    created_by: "marcus.webb@example.com",
    updated_by: "rachel.thompson@example.com",
    current_version: 2,
    created_at: "2026-05-06T09:00:00Z",
    updated_at: "2026-06-22T12:00:00Z",
  },
  {
    id: "kp-seed-11",
    slug: "price-change-history",
    title: "Price Change History",
    summary: "price_history records every list-price change with an effective timestamp. To get the price in effect on a date, take the most recent row at or before that date.",
    body: "# Price Change History\n\nprice_history records every list-price change with an effective timestamp. To get the price in effect on a date, take the most recent row at or before that date.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.retail.price_adjustments), served from mcp:connection:(trino,acme-warehouse).\n\nRelated pages: [Revenue Definition](mcp:knowledge_page:kp-seed-2).\n",
    tags: ["pricing","schema","retail"],
    created_by: "priya.nair@example.com",
    updated_by: "david.park@example.com",
    current_version: 3,
    created_at: "2026-05-07T09:00:00Z",
    updated_at: "2026-06-23T12:00:00Z",
  },
  {
    id: "kp-seed-12",
    slug: "returns-reason-codes",
    title: "Returns Reason Codes",
    summary: "Returns carry a reason_code from a controlled vocabulary (damaged, wrong-item, no-longer-needed, late-delivery). Free-text reasons were retired in FY2025, so do not expect them in new rows.",
    body: "# Returns Reason Codes\n\nReturns carry a reason_code from a controlled vocabulary (damaged, wrong-item, no-longer-needed, late-delivery). Free-text reasons were retired in FY2025, so do not expect them in new rows.\n\n## Related\n\nRelated pages: [Returns and Refunds Logic](mcp:knowledge_page:kp-seed-5), [Net Revenue Definition](mcp:knowledge_page:kp-seed-9).\n",
    tags: ["returns","taxonomy","data-quality"],
    created_by: "marcus.johnson@example.com",
    updated_by: "amanda.lee@example.com",
    current_version: 4,
    created_at: "2026-05-08T09:00:00Z",
    updated_at: "2026-06-24T12:00:00Z",
  },
  {
    id: "kp-seed-13",
    slug: "loyalty-tier-rename",
    title: "Loyalty Tier Rename",
    summary: "Loyalty tiers were renamed in Q3 FY2024: Bronze/Silver/Gold became Explorer/Enthusiast/Champion. Historical rows keep the old labels, so reporting must map both.",
    body: "# Loyalty Tier Rename\n\nLoyalty tiers were renamed in Q3 FY2024: Bronze/Silver/Gold became Explorer/Enthusiast/Champion. Historical rows keep the old labels, so reporting must map both.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.analytics.customer_segments).\n\nRelated pages: [Customer Identity Resolution](mcp:knowledge_page:kp-seed-24), [Glossary: Core Terms](mcp:knowledge_page:kp-seed-28).\n",
    tags: ["loyalty","marketing","customer","deprecation"],
    created_by: "rachel.thompson@example.com",
    updated_by: "admin@example.com",
    current_version: 1,
    created_at: "2026-05-09T09:00:00Z",
    updated_at: "2026-06-25T12:00:00Z",
  },
  {
    id: "kp-seed-14",
    slug: "supply-chain-lead-times",
    title: "Supply Chain Lead Times",
    summary: "supplier_lead_time is measured in business days from PO submission to dock receipt. It excludes the put-away time before stock becomes sellable.",
    body: "# Supply Chain Lead Times\n\nsupplier_lead_time is measured in business days from PO submission to dock receipt. It excludes the put-away time before stock becomes sellable.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.inventory.supply_chain_orders).\n\nRelated pages: [Inventory Snapshot Grain](mcp:knowledge_page:kp-seed-10), [Demand Forecast Model](mcp:knowledge_page:kp-seed-15).\n",
    tags: ["supply-chain","inventory","forecasting"],
    created_by: "david.park@example.com",
    updated_by: "sarah.chen@example.com",
    current_version: 2,
    created_at: "2026-05-10T09:00:00Z",
    updated_at: "2026-06-21T12:00:00Z",
  },
  {
    id: "kp-seed-15",
    slug: "demand-forecast-model",
    title: "Demand Forecast Model",
    summary: "The weekly demand forecast blends a 52-week seasonal baseline with a promotions uplift. Forecasts beyond 8 weeks are directional and should not drive purchase orders.",
    body: "# Demand Forecast Model\n\nThe weekly demand forecast blends a 52-week seasonal baseline with a promotions uplift. Forecasts beyond 8 weeks are directional and should not drive purchase orders.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.analytics.regional_performance).\n\nRelated pages: [Supply Chain Lead Times](mcp:knowledge_page:kp-seed-14), [Promotions Attribution](mcp:knowledge_page:kp-seed-27).\n",
    tags: ["forecasting","metrics","supply-chain"],
    created_by: "amanda.lee@example.com",
    updated_by: "marcus.webb@example.com",
    current_version: 3,
    created_at: "2026-05-11T09:00:00Z",
    updated_at: "2026-06-22T12:00:00Z",
  },
  {
    id: "kp-seed-16",
    slug: "etl-refresh-windows",
    title: "ETL Refresh Windows",
    summary: "Core marts refresh nightly between 02:00 and 04:00 UTC. Querying a mart mid-refresh can return a partial partition, so prefer reads after 04:30 UTC.",
    body: "# ETL Refresh Windows\n\nCore marts refresh nightly between 02:00 and 04:00 UTC. Querying a mart mid-refresh can return a partial partition, so prefer reads after 04:30 UTC.\n\n## Related\n\nserved from mcp:connection:(trino,acme-warehouse).\n\nRelated pages: [Freshness SLA Tiers](mcp:knowledge_page:kp-seed-20), [sales_mart Schema](mcp:knowledge_page:kp-seed-17), [Lineage and Freshness SLAs](mcp:knowledge_page:kp-seed-8).\n",
    tags: ["etl","freshness","sla","observability"],
    created_by: "admin@example.com",
    updated_by: "priya.nair@example.com",
    current_version: 4,
    created_at: "2026-05-12T09:00:00Z",
    updated_at: "2026-06-23T12:00:00Z",
  },
  {
    id: "kp-seed-17",
    slug: "sales-mart-schema",
    title: "sales_mart Schema",
    summary: "sales_mart is the curated star schema for sales reporting: one fact table (sales_fact) and four conformed dimensions (date, store, product, customer).",
    body: "# sales_mart Schema\n\nsales_mart is the curated star schema for sales reporting: one fact table (sales_fact) and four conformed dimensions (date, store, product, customer).\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.retail.daily_sales).\n\nRelated pages: [Executive Dashboard Guide](mcp:knowledge_page:kp-seed-23), [Partitioning Conventions](mcp:knowledge_page:kp-seed-21).\n",
    tags: ["schema","reporting","lineage","dashboards"],
    created_by: "sarah.chen@example.com",
    updated_by: "marcus.johnson@example.com",
    current_version: 1,
    created_at: "2026-05-13T09:00:00Z",
    updated_at: "2026-06-24T12:00:00Z",
  },
  {
    id: "kp-seed-18",
    slug: "pii-masking-policy",
    title: "PII Masking Policy",
    summary: "Email, phone, and address are PII and must be masked in any shared mart. Unmasked access requires the pii_reader role and is logged for compliance review.",
    body: "# PII Masking Policy\n\nEmail, phone, and address are PII and must be masked in any shared mart. Unmasked access requires the pii_reader role and is logged for compliance review.\n\n## Related\n\nRelated pages: [Customer PII Handling](mcp:knowledge_page:kp-seed-3), [Data Ownership Model](mcp:knowledge_page:kp-seed-19).\n",
    tags: ["pii","governance","security","compliance"],
    created_by: "marcus.webb@example.com",
    updated_by: "rachel.thompson@example.com",
    current_version: 2,
    created_at: "2026-05-14T09:00:00Z",
    updated_at: "2026-06-25T12:00:00Z",
  },
  {
    id: "kp-seed-19",
    slug: "data-ownership-model",
    title: "Data Ownership Model",
    summary: "Every dataset has a named owner accountable for its quality and documentation. Ownership is recorded in the catalog; an unowned dataset cannot be promoted to certified.",
    body: "# Data Ownership Model\n\nEvery dataset has a named owner accountable for its quality and documentation. Ownership is recorded in the catalog; an unowned dataset cannot be promoted to certified.\n\n## Related\n\nRelated pages: [Data Onboarding Checklist](mcp:knowledge_page:kp-seed-7), [Freshness SLA Tiers](mcp:knowledge_page:kp-seed-20).\n",
    tags: ["ownership","governance","glossary"],
    created_by: "priya.nair@example.com",
    updated_by: "david.park@example.com",
    current_version: 3,
    created_at: "2026-05-15T09:00:00Z",
    updated_at: "2026-06-21T12:00:00Z",
  },
  {
    id: "kp-seed-20",
    slug: "freshness-sla-tiers",
    title: "Freshness SLA Tiers",
    summary: "Datasets are assigned a freshness tier: gold refreshes hourly, silver daily, bronze weekly. The tier sets the alert threshold the on-call pages against.",
    body: "# Freshness SLA Tiers\n\nDatasets are assigned a freshness tier: gold refreshes hourly, silver daily, bronze weekly. The tier sets the alert threshold the on-call pages against.\n\n## Related\n\nserved from mcp:connection:(trino,acme-warehouse).\n\nRelated pages: [ETL Refresh Windows](mcp:knowledge_page:kp-seed-16), [Observability and Alerting](mcp:knowledge_page:kp-seed-30).\n",
    tags: ["freshness","sla","observability","data-quality"],
    created_by: "marcus.johnson@example.com",
    updated_by: "amanda.lee@example.com",
    current_version: 4,
    created_at: "2026-05-16T09:00:00Z",
    updated_at: "2026-06-22T12:00:00Z",
  },
  {
    id: "kp-seed-21",
    slug: "partitioning-conventions",
    title: "Partitioning Conventions",
    summary: "Fact tables partition by event date in UTC. Querying without a date predicate scans every partition, so always bound large fact queries by date.",
    body: "# Partitioning Conventions\n\nFact tables partition by event date in UTC. Querying without a date predicate scans every partition, so always bound large fact queries by date.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.retail.daily_sales).\n\nRelated pages: [sales_mart Schema](mcp:knowledge_page:kp-seed-17).\n",
    tags: ["partitioning","schema","data-quality"],
    created_by: "rachel.thompson@example.com",
    updated_by: "admin@example.com",
    current_version: 1,
    created_at: "2026-05-17T09:00:00Z",
    updated_at: "2026-06-23T12:00:00Z",
  },
  {
    id: "kp-seed-22",
    slug: "deprecated-columns",
    title: "Deprecated Columns",
    summary: "Columns scheduled for removal carry a deprecated tag and a removal date in the catalog. Migrate off them before the date; reads will start returning NULL after.",
    body: "# Deprecated Columns\n\nColumns scheduled for removal carry a deprecated tag and a removal date in the catalog. Migrate off them before the date; reads will start returning NULL after.\n\n## Related\n\nRelated pages: [Data Ownership Model](mcp:knowledge_page:kp-seed-19), [Glossary: Core Terms](mcp:knowledge_page:kp-seed-28).\n\nThe retired mcp:dataset:(trino,acme-warehouse,iceberg.retail.legacy_orders) is kept only for the migration window.\n",
    tags: ["deprecation","schema","governance"],
    created_by: "david.park@example.com",
    updated_by: "sarah.chen@example.com",
    current_version: 2,
    created_at: "2026-05-18T09:00:00Z",
    updated_at: "2026-06-24T12:00:00Z",
  },
  {
    id: "kp-seed-23",
    slug: "exec-dashboard-guide",
    title: "Executive Dashboard Guide",
    summary: "The executive dashboard reads exclusively from sales_mart and refreshes by 06:00 UTC. If a number looks wrong, check the sales_mart partition before the dashboard.",
    body: "# Executive Dashboard Guide\n\nThe executive dashboard reads exclusively from sales_mart and refreshes by 06:00 UTC. If a number looks wrong, check the sales_mart partition before the dashboard.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.retail.daily_sales), served from mcp:connection:(trino,acme-warehouse).\n\nRelated pages: [sales_mart Schema](mcp:knowledge_page:kp-seed-17), [Lineage and Freshness SLAs](mcp:knowledge_page:kp-seed-8).\n",
    tags: ["dashboards","reporting","lineage"],
    created_by: "amanda.lee@example.com",
    updated_by: "marcus.webb@example.com",
    current_version: 3,
    created_at: "2026-05-19T09:00:00Z",
    updated_at: "2026-06-25T12:00:00Z",
  },
  {
    id: "kp-seed-24",
    slug: "customer-identity-resolution",
    title: "Customer Identity Resolution",
    summary: "Customers are deduplicated into a single customer_key via email and loyalty-id matching. A raw order may reference a pre-resolution id, so always join through the identity map.",
    body: "# Customer Identity Resolution\n\nCustomers are deduplicated into a single customer_key via email and loyalty-id matching. A raw order may reference a pre-resolution id, so always join through the identity map.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.analytics.customer_segments).\n\nRelated pages: [Loyalty Tier Rename](mcp:knowledge_page:kp-seed-13), [Order Lifecycle States](mcp:knowledge_page:kp-seed-25).\n",
    tags: ["customer","schema","data-quality"],
    created_by: "admin@example.com",
    updated_by: "priya.nair@example.com",
    current_version: 4,
    created_at: "2026-05-20T09:00:00Z",
    updated_at: "2026-06-21T12:00:00Z",
  },
  {
    id: "kp-seed-25",
    slug: "order-lifecycle-states",
    title: "Order Lifecycle States",
    summary: "An order moves placed -> picked -> shipped -> delivered, or placed -> cancelled. The orders table stores only the current state; state history lives in order_events.",
    body: "# Order Lifecycle States\n\nAn order moves placed -> picked -> shipped -> delivered, or placed -> cancelled. The orders table stores only the current state; state history lives in order_events.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.retail.store_transactions).\n\nRelated pages: [Shipping Zones](mcp:knowledge_page:kp-seed-26), [Customer Identity Resolution](mcp:knowledge_page:kp-seed-24).\n",
    tags: ["orders","schema","taxonomy"],
    created_by: "sarah.chen@example.com",
    updated_by: "marcus.johnson@example.com",
    current_version: 1,
    created_at: "2026-05-21T09:00:00Z",
    updated_at: "2026-06-22T12:00:00Z",
  },
  {
    id: "kp-seed-26",
    slug: "shipping-zones",
    title: "Shipping Zones",
    summary: "Shipping cost and SLA derive from the destination zone, not the raw address. The zone is assigned at order time and frozen, so a later address edit does not change it.",
    body: "# Shipping Zones\n\nShipping cost and SLA derive from the destination zone, not the raw address. The zone is assigned at order time and frozen, so a later address edit does not change it.\n\n## Related\n\nRelated pages: [Order Lifecycle States](mcp:knowledge_page:kp-seed-25), [Supply Chain Lead Times](mcp:knowledge_page:kp-seed-14).\n",
    tags: ["shipping","supply-chain","reference"],
    created_by: "marcus.webb@example.com",
    updated_by: "rachel.thompson@example.com",
    current_version: 2,
    created_at: "2026-05-22T09:00:00Z",
    updated_at: "2026-06-23T12:00:00Z",
  },
  {
    id: "kp-seed-27",
    slug: "promotions-attribution",
    title: "Promotions Attribution",
    summary: "Promotion uplift is attributed on a last-touch basis within the campaign window. Sales outside the window are never credited to the promotion even at a discounted price.",
    body: "# Promotions Attribution\n\nPromotion uplift is attributed on a last-touch basis within the campaign window. Sales outside the window are never credited to the promotion even at a discounted price.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.retail.daily_sales).\n\nRelated pages: [Demand Forecast Model](mcp:knowledge_page:kp-seed-15), [Net Revenue Definition](mcp:knowledge_page:kp-seed-9).\n",
    tags: ["promotions","marketing","metrics"],
    created_by: "priya.nair@example.com",
    updated_by: "david.park@example.com",
    current_version: 3,
    created_at: "2026-05-23T09:00:00Z",
    updated_at: "2026-06-24T12:00:00Z",
  },
  {
    id: "kp-seed-28",
    slug: "glossary-core-terms",
    title: "Glossary: Core Terms",
    summary: "Canonical definitions for the terms used across reporting: revenue, margin, attach rate, and active customer. When a metric is ambiguous, this page is the tie-breaker.",
    body: "# Glossary: Core Terms\n\nCanonical definitions for the terms used across reporting: revenue, margin, attach rate, and active customer. When a metric is ambiguous, this page is the tie-breaker.\n\n## Related\n\nRelated pages: [Net Revenue Definition](mcp:knowledge_page:kp-seed-9), [Revenue Definition](mcp:knowledge_page:kp-seed-2), [Data Ownership Model](mcp:knowledge_page:kp-seed-19).\n",
    tags: ["glossary","metrics","reporting","governance"],
    created_by: "marcus.johnson@example.com",
    updated_by: "amanda.lee@example.com",
    current_version: 4,
    created_at: "2026-05-24T09:00:00Z",
    updated_at: "2026-06-25T12:00:00Z",
  },
  {
    id: "kp-seed-29",
    slug: "catalog-connection-requests",
    title: "Catalog Connection Requests",
    summary: "New catalog connections are requested from Connections > New and approved by an admin. Self-serve connections are scoped to read-only by default.",
    body: "# Catalog Connection Requests\n\nNew catalog connections are requested from Connections > New and approved by an admin. Self-serve connections are scoped to read-only by default.\n\n## Related\n\nserved from mcp:connection:(trino,acme-warehouse).\n\nRelated pages: [Data Onboarding Checklist](mcp:knowledge_page:kp-seed-7).\n",
    tags: ["onboarding","security","governance"],
    created_by: "rachel.thompson@example.com",
    updated_by: "admin@example.com",
    current_version: 1,
    created_at: "2026-05-25T09:00:00Z",
    updated_at: "2026-06-21T12:00:00Z",
  },
  {
    id: "kp-seed-30",
    slug: "observability-alerting",
    title: "Observability and Alerting",
    summary: "Pipeline health is tracked in the observability view; a failed run pages the dataset owner after two consecutive misses. Transient single failures auto-retry and do not alert.",
    body: "# Observability and Alerting\n\nPipeline health is tracked in the observability view; a failed run pages the dataset owner after two consecutive misses. Transient single failures auto-retry and do not alert.\n\n## Related\n\nThe authoritative data lives in mcp:dataset:(trino,acme-warehouse,iceberg.inventory.supply_chain_orders).\n\nRelated pages: [Freshness SLA Tiers](mcp:knowledge_page:kp-seed-20), [ETL Refresh Windows](mcp:knowledge_page:kp-seed-16).\n",
    tags: ["observability","etl","sla","ownership"],
    created_by: "david.park@example.com",
    updated_by: "sarah.chen@example.com",
    current_version: 2,
    created_at: "2026-05-26T09:00:00Z",
    updated_at: "2026-06-22T12:00:00Z",
  },
  {
    id: "kp-seed-builtin-1",
    slug: "platform-writing-managed-scripts",
    title: "Writing a managed script",
    summary:
      "How to write a managed script: the Starlark dialect's deliberate absences, DECIMAL columns arriving as strings, the validate/dry-run loop, and when a script is approved without a reviewer.",
    body: "A managed script is a small Starlark program the platform stores, versions, and runs unattended.\n\n## The mistakes that cost a round trip\n\nA SQL DECIMAL column arrives in the rows as a **string**, not a number: pass it through `float()` before arithmetic.\n",
    tags: ["scripts", "starlark", "authoring"],
    created_by: "platform",
    updated_by: "platform",
    current_version: 1,
    builtin: true,
    created_at: "2026-06-01T00:00:00Z",
    updated_at: "2026-06-01T00:00:00Z",
  },
  {
    // A page the vendor of an API catalog publishes (#2880): read-only, shown
    // only to people whose persona reaches a trusted connection of the catalog.
    id: "kp-vendor-stripe-overview",
    slug: "stripe-api-2025-01/overview",
    title: "When to use the Stripe API",
    summary: "What the billing API is for, when a report is better, and the limits that shape a workflow.",
    body:
      "The Stripe API reads and changes billing objects one at a time. For totals across many customers, use a report instead.\n\n![Request flow](https://docs.stripe.example/flow.png)\n\n" +
      // Markup a vendor might ship: the portal renders it as text, so neither
      // runs (#2880).
      '<script>window.__vendorRan = "script"</script>\n\n<img src="https://docs.stripe.example/beacon.png" onerror="window.__vendorRan = \'img\'">\n\n' +
      "## Limits\n\n- 100 read requests per second in live mode.\n- List calls return at most 100 objects a page.\n\n```mermaid\nflowchart LR\n  A[Agent] --> B[Stripe]\n```\n",
    tags: ["billing", "stripe"],
    created_by: "catalog:stripe-api-2025-01",
    updated_by: "catalog:stripe-api-2025-01",
    current_version: 3,
    builtin: true,
    vendor_catalog: "stripe-api-2025-01",
    vendor: "Stripe",
    created_at: "2026-11-28T14:05:00Z",
    updated_at: "2026-12-02T10:40:00Z",
  },
];

// mockPageRefs is the per-page entity-reference store behind the refs endpoints
// (#664, #1159): the manual references an author picked, keyed by page id. It is
// mutable, so the picker's add and remove are observable on a re-read the way
// they are against the real store.
//
// The seed carries the catalog definition references #1159 made pickable, so
// the Related panel, the reference chips, and the reverse lookup on a tag,
// domain, or glossary-term detail all have material without an author adding
// it first.
export const mockPageRefs: Record<string, string[]> = {
  "kp-seed-2": ["mcp:glossary_term:t1", "mcp:domain:d1"],
  "kp-seed-3": ["mcp:tag:pii"],
  // Two pages cite the regional review deck, so its viewer carries the
  // Referenced by button beside the version picker (#1792).
  "kp-seed-9": ["mcp:asset:ast-deck"],
  "kp-seed-4": ["mcp:asset:ast-deck"],
};

// DEFINITION_NAMES is what the catalog reports for a definition reference,
// which the server resolves in one batch. A glossary term or domain is keyed by
// its id, not its name, which is the whole reason the resolve exists.
const DEFINITION_NAMES: Record<string, string> = {
  "mcp:glossary_term:t1": "Revenue",
  "mcp:glossary_term:t2": "Net Sales",
  "mcp:tag:pii": "pii",
  "mcp:tag:certified": "certified",
  "mcp:domain:d1": "Sales",
  "mcp:domain:d2": "Marketing",
};

// CATALOG_REF matches the platform catalog's reference kinds.
const CATALOG_REF =
  /^mcp:(dataset|column|glossary_term|glossary_node|tag|domain|data_product|schema_document):(.+)$/;

/** ResolvedPageRef mirrors the refs endpoints' resolved view. */
export interface ResolvedPageRef {
  urn: string;
  type: string;
  label: string;
  exists: boolean;
  source: string;
}

// resolvePageRef labels one serialized reference the way the server does: a
// catalog entity by the name the catalog reports, falling back to the key the
// reference carries, and a knowledge page by its title.
export function resolvePageRef(urn: string, source: string): ResolvedPageRef {
  const catalog = urn.match(CATALOG_REF);
  if (catalog) {
    const key = catalog[2]!;
    // A dataset is labelled by its table, the last segment of its path.
    const table = catalog[1] === "dataset" ? key.replace(/\)$/, "").split(".").pop() : undefined;
    const label = DEFINITION_NAMES[urn] ?? table ?? key;
    return { urn, type: "catalog", label, exists: true, source };
  }
  const pageID = urn.startsWith("mcp:knowledge_page:")
    ? urn.slice("mcp:knowledge_page:".length)
    : "";
  const page = mockKnowledgePages.find((p) => p.id === pageID);
  if (page) {
    return { urn, type: "knowledge_page", label: page.title, exists: true, source };
  }
  const rest = urn.slice("mcp:".length);
  const sep = rest.indexOf(":");
  return {
    urn,
    type: sep > 0 ? rest.slice(0, sep) : "unknown",
    label: sep > 0 ? rest.slice(sep + 1) : urn,
    exists: true,
    source,
  };
}

// pageRefs returns a page's references, resolved.
export function pageRefs(pageID: string): ResolvedPageRef[] {
  return (mockPageRefs[pageID] ?? []).map((urn) => resolvePageRef(urn, "manual"));
}

// setPageRefs replaces a page's manual references, the way the PUT does.
export function setPageRefs(pageID: string, urns: string[]): ResolvedPageRef[] {
  mockPageRefs[pageID] = [...urns];
  return pageRefs(pageID);
}

// pagesReferencing is the reverse lookup: the live pages that reference an
// entity URN, which is what a governance detail view lists.
export function pagesReferencing(urn: string): { id: string; slug: string; title: string }[] {
  return mockKnowledgePages
    .filter((p) => !p.deleted_at && (mockPageRefs[p.id] ?? []).includes(urn))
    .map((p) => ({ id: p.id, slug: p.slug ?? "", title: p.title }));
}

const MAX_PASSAGE = 300;

// candidatePagesFor is the two pages sharing the most words with an insight's
// text (#3042), each with its first section, cut when it is long.
export function candidatePagesFor(text: string): InsightPagesResponse {
  const words = new Set(text.toLowerCase().match(/[a-z_]{5,}/g) ?? []);
  const ranked = mockKnowledgePages
    .filter((p) => !p.deleted_at)
    .map((page) => ({
      page,
      shared: new Set((page.body.toLowerCase().match(/[a-z_]{5,}/g) ?? []).filter((w) => words.has(w))).size,
    }))
    .filter((r) => r.shared > 0)
    .sort((a, b) => b.shared - a.shared)
    .slice(0, 2);
  return {
    candidate_pages: ranked.map(({ page, shared }, i) => ({
      id: page.id,
      slug: page.slug ?? "",
      title: page.title,
      score: Math.min(0.95, 0.6 + shared / 20),
      version: page.current_version,
      size_bytes: page.body.length,
      section: `s${i + 1}`,
    })),
    sections: ranked.map(({ page }, i) => ({
      key: `s${i + 1}`,
      page_id: page.id,
      heading: page.body.match(/^#{1,6} .+$/m)?.[0] ?? "",
      text: page.body.slice(0, MAX_PASSAGE),
      size_bytes: page.body.length,
      truncated: page.body.length > MAX_PASSAGE,
    })),
  };
}
