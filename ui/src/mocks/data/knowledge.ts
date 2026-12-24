import type { Insight, Changeset, ObservedEntity } from "@/api/admin/types";
import { agentSessions } from "./audit";

// ---------------------------------------------------------------------------
// Seeded PRNG (mulberry32) — deterministic mock data across page loads
// ---------------------------------------------------------------------------
function mulberry32(seed: number): () => number {
  let s = seed | 0;
  return () => {
    s = (s + 0x6d2b79f5) | 0;
    let t = Math.imul(s ^ (s >>> 15), 1 | s);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const rand = mulberry32(20260101); // distinct seed from audit (20240215)

function seededItem<T>(arr: T[]): T {
  return arr[Math.floor(rand() * arr.length)]!;
}

function seededInt(min: number, max: number): number {
  return Math.floor(rand() * (max - min + 1)) + min;
}

// ---------------------------------------------------------------------------
// Domain data — ACME retail / fireworks
// ---------------------------------------------------------------------------

const acmeUsers = [
  { email: "sarah.chen@example.com", persona: "admin" },
  { email: "marcus.johnson@example.com", persona: "data-engineer" },
  { email: "rachel.thompson@example.com", persona: "inventory-analyst" },
  { email: "david.park@example.com", persona: "regional-director" },
  { email: "amanda.lee@example.com", persona: "data-engineer" },
  { email: "emily.watson@example.com", persona: "inventory-analyst" },
  { email: "lisa.chang@example.com", persona: "data-engineer" },
];

const trinoSchemas = ["retail", "inventory", "finance", "analytics"];
const trinoTables = [
  "daily_sales",
  "store_transactions",
  "inventory_levels",
  "product_catalog",
  "customer_segments",
  "regional_performance",
  "supply_chain_orders",
  "price_adjustments",
  "return_rates",
];

function randomUrn(): string {
  const schema = seededItem(trinoSchemas);
  const table = seededItem(trinoTables);
  return `mcp:dataset:(trino,acme-warehouse,iceberg.${schema}.${table})`;
}

const categories = [
  "correction",
  "business_context",
  "data_quality",
  "usage_guidance",
  "relationship",
  "enhancement",
] as const;

const confidences = ["high", "medium", "low"] as const;

// Insight text pool per category — realistic ACME retail domain
const insightTexts: Record<string, string[]> = {
  correction: [
    "The 'revenue' column in daily_sales actually represents gross revenue before discounts, not net revenue as documented.",
    "Column 'qty_on_hand' in inventory_levels includes items in transit, contradicting the column description.",
    "The 'region_code' field uses legacy FIPS codes, not the ISO 3166-2 codes stated in metadata.",
    "product_catalog.category_id references a deprecated category taxonomy; the active one is in category_v2_id.",
    "store_transactions.discount_pct is stored as a decimal (0.15) not a percentage (15) despite the column name.",
    "The 'status' column in supply_chain_orders uses integer codes (1-5), not the string enum shown in the catalog.",
    "return_rates.return_reason includes 'damaged_in_transit' which is mapped to the wrong GL code downstream.",
    "price_adjustments.effective_date uses store-local timezone, not UTC as documented.",
  ],
  business_context: [
    "Daily sales spike 300-400% during the July 4th week — this is the fireworks peak season for ACME.",
    "Regional performance metrics exclude franchise locations; only corporate stores are included.",
    "The 'customer_segments' table is refreshed weekly on Mondays; mid-week queries show stale data.",
    "Inventory levels below 50 units trigger automatic reorder for Class C fireworks items.",
    "Q4 sales data includes Black Friday / New Year's Eve promotions which skew avg transaction value.",
    "The analytics.regional_performance view excludes Hawaii and Alaska due to shipping restrictions.",
    "Return rates above 8% trigger compliance review for product safety under CPSC regulations.",
    "Store transactions after 10pm are batch-loaded next morning; real-time queries miss late sales.",
  ],
  data_quality: [
    "Approximately 3% of store_transactions have NULL customer_id due to cash register fallback mode.",
    "inventory_levels has duplicate rows for warehouse WH-07 from a migration error in Jan 2026.",
    "price_adjustments contains 12 rows with negative discount amounts from a bulk import bug.",
    "daily_sales is missing data for stores 401-405 on 2026-01-15 due to POS system outage.",
    "The product_catalog has 47 items with category_id=0 (uncategorized) that need manual classification.",
    "customer_segments.lifetime_value has outliers above $50k that are likely B2B accounts miscategorized.",
    "supply_chain_orders has timestamp gaps between 2am-4am UTC due to ETL maintenance windows.",
    "regional_performance.yoy_growth is NULL for new stores opened in the last 12 months.",
  ],
  usage_guidance: [
    "Always filter daily_sales by is_voided=false to exclude cancelled transactions from totals.",
    "Join inventory_levels with product_catalog on sku_id (not product_id) for accurate stock counts.",
    "Use the analytics.daily_sales_enriched view instead of raw retail.daily_sales for pre-joined dimensions.",
    "When querying supply_chain_orders, add WHERE status != 5 to exclude cancelled orders.",
    "For accurate margin calculations, use product_catalog.cost_basis, not the deprecated unit_cost field.",
    "The regional_performance table should be queried with GROUP BY fiscal_quarter, not calendar_quarter.",
    "Always use COALESCE(discount_pct, 0) on store_transactions as NULLs mean no discount, not unknown.",
  ],
  relationship: [
    "daily_sales feeds into the analytics.regional_performance materialized view via a nightly Spark job.",
    "inventory_levels is the source of truth for the supply_chain_orders reorder trigger pipeline.",
    "customer_segments is derived from store_transactions using the ML segmentation pipeline (runs weekly).",
    "product_catalog is mastered in the ERP system and synced to the data warehouse via Debezium CDC.",
    "return_rates joins with store_transactions on (store_id, transaction_date) for return attribution.",
    "The finance.revenue_reconciliation view combines daily_sales + return_rates + price_adjustments.",
  ],
  enhancement: [
    "Adding a 'channel' tag (online/in-store/wholesale) to store_transactions would improve segmentation.",
    "The product_catalog should include a 'hazmat_class' column for fireworks compliance reporting.",
    "Consider adding a glossary term for 'net_revenue' to clarify the discount treatment across datasets.",
    "inventory_levels would benefit from a 'last_counted_at' column for cycle count tracking.",
    "Adding owner tags for the finance team on all finance.* tables would improve discoverability.",
  ],
};

const actionTypes = [
  "update_description",
  "add_tag",
  "add_glossary_term",
  "update_column_description",
  "add_owner",
  "deprecate_field",
];

const columnNames = [
  "revenue",
  "qty_on_hand",
  "region_code",
  "category_id",
  "discount_pct",
  "status",
  "customer_id",
  "sku_id",
  "store_id",
  "transaction_date",
  "unit_cost",
  "cost_basis",
];

const relevances = ["primary", "secondary", "contextual"];

// ---------------------------------------------------------------------------
// Status distribution: 15 pending, 8 approved, 8 rejected, 12 applied,
// 4 superseded, 3 returned. "returned" is not a stored status: those three are
// pending insights whose application was rolled back (#1257), which is how the
// queue actually holds them, so the fixtures cover the reviewer's Returned state.
// ---------------------------------------------------------------------------
const statusPool: string[] = [
  ...Array(15).fill("pending"),
  ...Array(8).fill("approved"),
  ...Array(8).fill("rejected"),
  ...Array(12).fill("applied"),
  ...Array(4).fill("superseded"),
  ...Array(3).fill("returned"),
];

// Shuffle the status pool deterministically
for (let i = statusPool.length - 1; i > 0; i--) {
  const j = Math.floor(rand() * (i + 1));
  [statusPool[i], statusPool[j]] = [statusPool[j]!, statusPool[i]!];
}

const reviewers = [
  "sarah.chen@example.com",
  "marcus.johnson@example.com",
  "amanda.lee@example.com",
];

const reviewNotesPool = [
  "Verified against source system documentation.",
  "Confirmed with domain expert.",
  "Cross-checked with ETL pipeline logs.",
  "Matches findings from last data quality audit.",
  "Approved — high-priority correction.",
  "Rejected — this behavior is by design per the data contract.",
  "Rejected — needs more evidence before applying.",
  "Superseded by more recent insight.",
];

// ---------------------------------------------------------------------------
// Generate insights
// ---------------------------------------------------------------------------

function generateInsights(count: number): Insight[] {
  const insights: Insight[] = [];
  const now = new Date();

  for (let i = 0; i < count; i++) {
    const user = seededItem(acmeUsers);
    const category = seededItem([...categories]);
    const status = statusPool[i % statusPool.length]!;
    const confidence = seededItem([...confidences]);

    // Spread across 14 days, weighted recent
    const daysAgo = Math.floor(rand() * rand() * 14);
    const ts = new Date(now);
    ts.setDate(ts.getDate() - daysAgo);
    ts.setHours(seededInt(8, 18), seededInt(0, 59), seededInt(0, 59));

    const entityUrns = [randomUrn()];
    if (rand() > 0.6) entityUrns.push(randomUrn());

    const texts = insightTexts[category]!;
    const insightText = texts[i % texts.length]!;

    // Suggested actions (1-2 per insight)
    const suggestedActions = [
      {
        action_type: seededItem(actionTypes),
        target: entityUrns[0]!,
        detail: `Update metadata for ${category} finding`,
      },
    ];
    if (rand() > 0.5) {
      suggestedActions.push({
        action_type: seededItem(actionTypes),
        target: entityUrns[0]!,
        detail: `Add documentation note for downstream consumers`,
      });
    }

    // Related columns (0-3 per insight)
    const relatedColumns = [];
    const numCols = seededInt(0, 3);
    for (let c = 0; c < numCols; c++) {
      relatedColumns.push({
        urn: entityUrns[0]!,
        column: seededItem(columnNames),
        relevance: seededItem(relevances),
      });
    }

    // Lifecycle fields based on status
    let reviewed_by: string | undefined;
    let reviewed_at: string | undefined;
    let review_notes: string | undefined;
    let applied_by: string | undefined;
    let applied_at: string | undefined;
    let changeset_ref: string | undefined;

    const returned = status === "returned";

    if (status !== "pending") {
      reviewed_by = seededItem(reviewers);
      const reviewDate = new Date(ts);
      reviewDate.setHours(reviewDate.getHours() + seededInt(1, 48));
      reviewed_at = reviewDate.toISOString();
      review_notes = seededItem(reviewNotesPool);
    }

    if (status === "applied" || returned) {
      applied_by = seededItem(reviewers);
      const applyDate = new Date(reviewed_at!);
      applyDate.setHours(applyDate.getHours() + seededInt(1, 24));
      applied_at = applyDate.toISOString();
      changeset_ref = `cs-${String(seededInt(1, 10)).padStart(3, "0")}`;
    }

    // A rollback puts the insight back in the queue as pending, keeping the
    // application it reverted and recording why it is back.
    if (returned) {
      review_notes = `Returned to review: changeset ${changeset_ref} was rolled back.`;
    }

    insights.push({
      id: `ins-${String(i + 1).padStart(3, "0")}`,
      created_at: ts.toISOString(),
      // Every fourth insight is attributed to a session the audit mock
      // recorded, so a session detail shows insights it captured.
      session_id:
        i % 4 === 0
          ? agentSessions[i % agentSessions.length]!
          : `sess-${String(seededInt(100, 999))}`,
      captured_by: user.email,
      persona: user.persona,
      category,
      insight_text: insightText,
      confidence,
      entity_urns: entityUrns,
      related_columns: relatedColumns,
      suggested_actions: suggestedActions,
      status: returned ? "pending" : status,
      reviewed_by,
      reviewed_at,
      review_notes,
      applied_by,
      applied_at,
      changeset_ref,
    });
  }

  return insights.sort(
    (a, b) =>
      new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
  );
}

// ---------------------------------------------------------------------------
// Generate changesets linked to the insights that carry one: those applied, and
// those returned to the queue by a rollback (pending with a changeset_ref).
// ---------------------------------------------------------------------------

function generateChangesets(insights: Insight[]): Changeset[] {
  const appliedInsights = insights.filter((i) => !!i.changeset_ref);
  const changesets: Changeset[] = [];

  // Group by changeset_ref
  const byRef = new Map<string, Insight[]>();
  for (const ins of appliedInsights) {
    if (!ins.changeset_ref) continue;
    if (!byRef.has(ins.changeset_ref)) byRef.set(ins.changeset_ref, []);
    byRef.get(ins.changeset_ref)!.push(ins);
  }

  const changeTypes = [
    "update_description",
    "add_tag",
    "update_column_description",
    "add_glossary_term",
    "add_owner",
  ];

  let idx = 0;
  for (const [ref, insightsForRef] of byRef) {
    const firstInsight = insightsForRef[0]!;
    // The changeset is the rolled-back one exactly when a source insight came
    // back to the queue still carrying it.
    const isRolledBack = insightsForRef.some((i) => i.status === "pending");
    const changeType = seededItem(changeTypes);

    const cs: Changeset = {
      id: ref,
      created_at: firstInsight.applied_at ?? firstInsight.created_at,
      target_urn: firstInsight.entity_urns[0]!,
      change_type: changeType,
      previous_value: generatePreviousValue(changeType),
      new_value: generateNewValue(changeType, firstInsight),
      source_insight_ids: insightsForRef.map((i) => i.id),
      approved_by: firstInsight.reviewed_by ?? "system",
      applied_by: firstInsight.applied_by ?? "system",
      rolled_back: isRolledBack,
      targets: [],
    };

    if (isRolledBack) {
      const rbDate = new Date(cs.created_at);
      rbDate.setHours(rbDate.getHours() + seededInt(2, 72));
      cs.rolled_back_by = seededItem(reviewers);
      cs.rolled_back_at = rbDate.toISOString();
    }

    changesets.push(cs);
    idx++;
  }

  // Add a few standalone changesets to reach ~10
  while (changesets.length < 10) {
    const changeType = seededItem(changeTypes);
    const ts = new Date();
    ts.setDate(ts.getDate() - seededInt(1, 10));
    ts.setHours(seededInt(9, 17), seededInt(0, 59));

    const isRolledBack = idx >= 8; // last 2 are rolled back
    const cs: Changeset = {
      id: `cs-${String(idx + 1).padStart(3, "0")}`,
      created_at: ts.toISOString(),
      target_urn: randomUrn(),
      change_type: changeType,
      previous_value: generatePreviousValue(changeType),
      new_value: generateNewValue(changeType),
      source_insight_ids: [
        `ins-${String(seededInt(1, 50)).padStart(3, "0")}`,
      ],
      approved_by: seededItem(reviewers),
      applied_by: seededItem(reviewers),
      rolled_back: isRolledBack,
      targets: [],
    };

    if (isRolledBack) {
      const rbDate = new Date(ts);
      rbDate.setHours(rbDate.getHours() + seededInt(4, 48));
      cs.rolled_back_by = seededItem(reviewers);
      cs.rolled_back_at = rbDate.toISOString();
    }

    changesets.push(cs);
    idx++;
  }

  changesets.push(severalTargets(changesets[0]!));
  return changesets.sort(
    (a, b) =>
      new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
  );
}

// severalTargets is a changeset that wrote a column, a glossary term and two
// pages in one apply.
function severalTargets(like: Changeset): Changeset {
  const page = (title: string, body: string, version: number) => ({
    title, summary: "", body, tags: ["returns"], version, entity_urns: [],
  });
  const described = (target: string, detail: string) => ({
    change_0: { change_type: "update_description", target, detail },
    catalog_changes: ["5d0e6a53-0f3c-4b1e-9a55-0d8f1f6f2c11"],
  });
  return {
    ...like,
    id: "cs-several-targets",
    created_at: new Date().toISOString(),
    target_urn: "multiple targets",
    change_type: "multiple",
    previous_value: {},
    new_value: {},
    rolled_back: false,
    rolled_back_by: undefined,
    rolled_back_at: undefined,
    targets: [
      {
        target_urn: "mcp:dataset:(trino,acme,iceberg.retail.store_transactions)",
        change_type: "update_description",
        previous_value: { description: "", tags: [], glossary_terms: [], owners: [] },
        new_value: described("column:refund_amount", "Refunds, counted on the day they are paid."),
      },
      {
        target_urn: "mcp:glossary_term:net-sales",
        change_type: "update_description",
        previous_value: { description: "Sales after refunds.", tags: [], glossary_terms: [], owners: [] },
        new_value: described("", "Sales less the refunds paid that day."),
      },
      {
        target_urn: "kp:refund-policy",
        change_type: "update_page",
        previous_value: page("Refund policy", "A refund counts on the day it is asked for.", 3),
        new_value: page("Refund policy", "A refund counts on the day it is paid.", 4),
      },
      {
        target_urn: "kp:store-returns",
        change_type: "create_page",
        previous_value: page("", "", 0),
        new_value: page("Store returns", "A return is goods sent back to a store.", 1),
      },
    ],
  };
}

function generatePreviousValue(
  changeType: string,
): Record<string, unknown> {
  switch (changeType) {
    case "update_description":
      return { description: "Original table description from initial import." };
    case "add_tag":
      return { tags: ["pii"] };
    case "update_column_description":
      return {
        column: seededItem(columnNames),
        description: "Auto-generated column description.",
      };
    case "add_glossary_term":
      return { glossary_terms: [] };
    case "add_owner":
      return { owners: ["data-platform-team"] };
    default:
      return {};
  }
}

function generateNewValue(
  changeType: string,
  insight?: Insight,
): Record<string, unknown> {
  switch (changeType) {
    case "update_description":
      return {
        description:
          insight?.insight_text ??
          "Updated description based on domain knowledge.",
      };
    case "add_tag":
      return { tags: ["pii", "fireworks-compliance"] };
    case "update_column_description":
      return {
        column: seededItem(columnNames),
        description:
          "Corrected description based on verified business logic.",
      };
    case "add_glossary_term":
      return { glossary_terms: ["net_revenue"] };
    case "add_owner":
      return { owners: ["data-platform-team", "finance-team"] };
    default:
      return {};
  }
}

// ---------------------------------------------------------------------------
// Observed warehouse state (#1219)
// ---------------------------------------------------------------------------

/**
 * applyObservedState gives the queue's first pending rows the warehouse state
 * the server observes for a pending claim, so every state a reviewer must be
 * able to tell apart is present in the mock: an entity queryable with a row
 * count, a claim whose stated count disagrees with that count, and a connection
 * that does not estimate row counts at all. Their claim text is set alongside so
 * the mock cannot state a count the observation silently contradicts.
 *
 * Every other pending insight carries nothing, which is what an unresolvable
 * entity, an unavailable table, and a deployment with no query provider all
 * look like on the wire.
 */
function applyObservedState(insights: Insight[]): void {
  const pending = insights.filter((i) => i.status === "pending");

  // Claim, entity and observation are set together: a mock whose claim names
  // one table while the observation names another would teach the surface to
  // read as noise rather than as the platform looking at the same thing.
  const fixtures: {
    text: string;
    table: string;
    observed: Omit<ObservedEntity, "urn" | "query_table">;
  }[] = [
    {
      text: "daily_sales lags the source system by one day: the orders feed backfills overnight.",
      table: "iceberg.retail.daily_sales",
      observed: { connection: "primary", estimated_rows: 1284902 },
    },
    {
      text: "inventory_levels holds 1140 rows for warehouse WH-07 after the duplicate cleanup.",
      table: "iceberg.inventory.inventory_levels",
      observed: {
        connection: "primary",
        estimated_rows: 1200,
        conflict: {
          claimed_rows: 1140,
          observed_rows: 1200,
          message: "claim states 1140; the table currently estimates 1200",
        },
      },
    },
    {
      text: "product_catalog is mastered in the ERP system and synced by CDC, so late edits appear here first.",
      table: "iceberg.retail.product_catalog",
      observed: { connection: "warehouse" },
    },
  ];

  fixtures.forEach((fixture, i) => {
    const insight = pending[i];
    if (!insight) return;
    const urn = `mcp:dataset:(trino,acme-warehouse,${fixture.table})`;
    insight.insight_text = fixture.text;
    // The fixture URN leads, and the tail keeps only the entities it is not
    // already: the server normalizes entity URNs on write, so a mock record
    // naming one twice would be a shape the product cannot produce.
    insight.entity_urns = [
      urn,
      ...insight.entity_urns.slice(1).filter((u) => u !== urn),
    ];
    insight.suggested_actions = insight.suggested_actions.map((a) => ({
      ...a,
      target: urn,
    }));
    insight.related_columns = insight.related_columns.map((c) => ({
      ...c,
      urn,
    }));
    insight.observed_entities = [
      { urn, query_table: fixture.table, ...fixture.observed },
    ];
  });
}

// ---------------------------------------------------------------------------
// Exports
// ---------------------------------------------------------------------------

// 110 so the admin review queue has a pending set spanning more than one page
// (the status pool is ~30% pending), making the #706 count/pagination behavior
// visible in frontend-mock as well as `make dev`.
export const mockInsights: Insight[] = generateInsights(110);
applyObservedState(mockInsights);
export const mockChangesets: Changeset[] = generateChangesets(mockInsights);
