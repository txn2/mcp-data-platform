import type { ProjectItem, ProjectKind, ProjectMember, ProjectPage, ProjectSummary } from "@/api/portal/hooks/projects";

// The projects of the mock portal, kept while the page is open. The signed-in
// administrator leads most of them. localStorage["mock-persona"] = "analyst"
// is somebody who only reads the website and works on the reporting.

export const ME = "sarah.chen@example.com";
export const DANA = "marcus.johnson@example.com";
export const LEE = "lisa.chang@example.com";
export const PRIYA = "priya.patel@example.com";
const NOW = "2026-12-08T15:00:00Z";
export const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString();

export const isAnalyst = () => {
  try {
    return globalThis.localStorage?.getItem("mock-persona") === "analyst";
  } catch {
    return false;
  }
};

export interface StoredPage extends ProjectPage {
  tags?: string[];
}

export interface Stored {
  summary: Omit<ProjectSummary, "attributes" | "parent">;
  /** What its work is numbered with. */
  key: string;
  /** Rises with every change. */
  version: number;
  /** It is in a project the signed-in person cannot open. */
  hiddenAbove?: boolean;
  members: ProjectMember[];
  links: { kind: ProjectKind; item: string }[];
  related: { other: string; label: string; label_other?: string }[];
  pages: StoredPage[];
}

export const page = (id: string, title: string, body: string, by = ME, more: Partial<StoredPage> = {}): StoredPage => ({ id, title, body, updated_by: by, updated_at: NOW, version: 1, ...more });

export const member = (project: string, email: string, role: ProjectMember["role"], persona = ""): ProjectMember => ({
  project_id: project,
  ...(email ? { email } : {}),
  ...(persona ? { persona } : {}),
  role,
  added_by: ME,
  added_at: NOW,
});

export const project = (id: string, name: string, description: string, parent?: string, more: Partial<Stored["summary"]> = {}): Stored["summary"] => ({
  id,
  name,
  description,
  status: "active",
  ...(parent ? { parent_id: parent } : {}),
  brief_page_id: `kp_${id}_brief`,
  created_by: ME,
  created_at: NOW,
  updated_at: NOW,
  role: "lead",
  ...more,
});

export const store = new Map<string, Stored>();

const BRIEF = `## Goal

Customers book a session in three taps, on any phone, by **March 1**.

## Where we are

- The sitemap is waiting for sign-off.
- The booking form works on a phone.

## Decisions

Booking runs on our own application. [Decisions](/portal/projects/prj_web/knowledge/kp_web_decisions) says why, the numbers are in [this asset](/portal/assets/ast-001), and [the year](/portal/knowledge/pages/kp-seed-1) starts in February.`;

const TILLS = `Two tills open every morning, and the third one when more than five people wait.

## Before the doors open

1. Count the cash with somebody else.
2. Print a test receipt.
3. Write the number of the till in the book.

## When a card is refused

| Message | What to do |
| --- | --- |
| Refused | Ask for another card, or for cash |
| Expired | Ask for the new card |
| No connection | Use the phone in the office |

## When the till stops

Press **Restart** and wait two minutes. The last sale is kept.

\`\`\`
till restart --keep-last
\`\`\`

## Where a sale goes

\`\`\`mermaid
flowchart LR
  A[The till] --> B[The store]
  B --> C[The report of the day]
\`\`\`
`;

export const EMPTY_BRIEF = "## Goal\n\n## Where we are\n\n## Decisions\n";

function seed() {
  const put = (id: string, s: Partial<Stored> & Pick<Stored, "summary" | "key">) => store.set(id, { version: 1, members: [member(id, ME, "lead")], links: [], related: [], pages: [page(`kp_${id}_brief`, `About ${s.summary.name}`, EMPTY_BRIEF)], ...s });
  put("prj_acme", {
    key: "NW",
    summary: project("prj_acme", "Northwind", "Everything the team does for Northwind.", undefined, { updated_at: ago(20) }),
    members: [member("prj_acme", ME, "lead"), member("prj_acme", "", "member", "analyst")],
    links: [{ kind: "connection", item: "warehouse" }],
    pages: [page("kp_prj_acme_brief", "About Northwind", "**Goal.** Keep Northwind's reporting and website in one place.")],
  });
  put("prj_web", {
    key: "WEB",
    summary: project("prj_web", "Northwind website", "Replace the public site and add booking.", "prj_acme", { updated_at: ago(6) }),
    members: [member("prj_web", ME, "lead"), member("prj_web", DANA, "member"), member("prj_web", LEE, "viewer")],
    links: [
      { kind: "site", item: "northwind-www" },
      { kind: "application", item: "booking" },
      { kind: "automation", item: "scr_sync" },
      { kind: "asset", item: "ast_sitemap" },
      { kind: "asset", item: "ast_research" },
      { kind: "collection", item: "col_brand" },
      { kind: "prompt", item: "brand-voice" },
      { kind: "secret", item: "portal_mfa" },
      { kind: "knowledge_page", item: "kp-seed-1" },
      { kind: "knowledge_page", item: "kp-seed-2" },
      { kind: "knowledge_page", item: "kp-seed-3" },
      { kind: "site", item: "marketing" },
      { kind: "automation", item: "script-001" },
      { kind: "asset", item: "ast-001" },
      { kind: "resource", item: "res-001" },
      { kind: "resource_folder", item: "global/documentation" },
      { kind: "webhook_source", item: "email-events" },
      { kind: "dataset", item: "trino/acme-warehouse/retail.sales.daily_sales" },
    ],
    related: [{ other: "prj_report", label: "Needs", label_other: "Is required by" }],
    pages: [
      page("kp_prj_web_brief", "About Northwind website", BRIEF, ME, { updated_at: ago(190), version: 4 }),
      page("kp_web_decisions", "Decisions", "- Logo option C\n- Booking on our own application", DANA, { tags: ["booking"], summary: "What was decided, and why", updated_at: ago(2900), version: 3 }),
      page("kp_web_launch", "Launch checklist", "1. DNS\n2. Redirects\n3. Analytics", ME, { parent_page_id: "kp_web_decisions", tags: ["launch", "checklist"], updated_at: ago(400) }),
      page("kp_web_opening", "Opening day", "Everything that has to stand before the doors open.", PRIYA, { updated_at: ago(4100) }),
      page("kp_web_tills", "The tills", TILLS, PRIYA, { parent_page_id: "kp_web_opening", tags: ["tills", "opening"], summary: "How the tills open, close and are put right", updated_at: ago(3000), version: 12 }),
      page("kp_web_suppliers", "Suppliers", "", DANA, { parent_page_id: "kp_web_opening", updated_at: ago(5000) }),
      page("kp_web_refused", "When a card is refused", "## Say sorry\n\nWhen a card is refused, ask for another card or for cash.\n\n| Message | What to do |\n| --- | --- |\n| Refused | Ask for another card |\n| Expired | Ask for a new date |", LEE, { tags: ["tills"], summary: "What to do at the counter", updated_at: ago(60) }),
    ],
  });
  put("prj_signs", { key: "SIG", summary: project("prj_signs", "Signs and photos", "", "prj_web", { updated_at: ago(3300) }), members: [member("prj_signs", DANA, "lead"), member("prj_signs", ME, "member")], links: [{ kind: "collection", item: "col-001" }, { kind: "site", item: "store-finder" }] });
  put("prj_report", {
    key: "QR",
    summary: project("prj_report", "Quarterly reporting", "The board pack each quarter.", undefined, { updated_at: ago(4) }),
    members: [member("prj_report", ME, "lead"), member("prj_report", PRIYA, "lead")],
    related: [{ other: "prj_web", label: "Is required by", label_other: "Needs" }],
    pages: [page("kp_prj_report_brief", "About the board pack", "**Goal.** The board pack, on time.")],
  });
  put("prj_survey", { key: "SUR", hiddenAbove: true, summary: project("prj_survey", "Customer survey", "What people think of the new layout.", undefined, { role: "member", updated_at: ago(12_700) }), members: [member("prj_survey", PRIYA, "lead"), member("prj_survey", ME, "member")] });
  put("prj_supplier", { key: "SUP", summary: project("prj_supplier", "Supplier onboarding", "How a new supplier gets into our systems.", undefined, { role: "viewer", updated_at: ago(1500) }), members: [member("prj_supplier", DANA, "lead"), member("prj_supplier", ME, "viewer")] });
  put("prj_sale", { key: "SPR", summary: project("prj_sale", "Spring sale 2025", "", undefined, { status: "archived", updated_at: ago(300_000) }) });
}
seed();

/** What the store starts with again, for a test. */
export const resetProjects = () => { store.clear(); seed(); };

/** The signed-in person's role. */
export function roleOf(s: Stored): ProjectSummary["role"] {
  if (!isAnalyst()) return s.summary.role;
  return s.summary.id === "prj_report" || s.summary.id === "prj_acme" ? "member" : "viewer";
}

/** A change of a project, which makes older versions out of date. */
export function touch(s: Stored) {
  s.version += 1;
  s.summary.updated_at = new Date().toISOString();
}

export const ITEMS: Record<string, Omit<ProjectItem, "kind" | "id">> = {
  "site:northwind-www": { name: "northwind-www", path: "/portal/sites/northwind-www", facts: { description: "Public website", environments: "2", environment_names: ["dev", "prod"], owner: DANA, updated_at: ago(9000) } },
  "site:marketing": { name: "marketing", path: "/portal/sites/marketing", facts: { environments: "3", environment_names: ["dev", "stage", "prod"], owner: ME, updated_at: ago(240) } },
  "site:store-finder": { name: "store-finder", path: "/portal/sites/store-finder", facts: { environments: "2", environment_names: ["dev", "prod"], owner: ME, updated_at: ago(3000) } },
  "application:booking": { name: "booking", path: "/portal/applications/app-shop", facts: { description: "Booking pages and their back end", release: 5, owner: ME, updated_at: ago(1500) } },
  "application:shop": { name: "shop", path: "/portal/applications/shop", facts: { owner: ME, updated_at: ago(600) } },
  "automation:scr_sync": { name: "Nightly inventory sync", path: "/portal/automations/scr_sync", facts: { description: "Copies stock levels into the booking database", owner: ME, cron_spec: "0 2 * * *", timezone: "UTC", updated_at: ago(840) } },
  "automation:script-001": { name: "Daily Sales Report", path: "/portal/automations/script-001", facts: { owner: ME, cron_spec: "0 * * * *", timezone: "UTC", failing: true, updated_at: ago(12) } },
  "asset:ast_sitemap": { name: "Sitemap and flows", path: "/portal/assets/ast_sitemap", facts: { type: "text/html", version: 3, owner: ME, updated_at: ago(2900) } },
  "asset:ast_research": { name: "Competitor research", path: "/portal/assets/ast_research", facts: { type: "text/markdown", owner: DANA, updated_at: "2026-11-18T10:00:00Z" } },
  "asset:ast-001": { name: "Q4 Revenue Dashboard", path: "/portal/assets/ast-001", facts: { type: "text/jsx", version: 12, owner: PRIYA, updated_at: ago(55) } },
  "collection:col_brand": { name: "Brand collection", path: "/portal/collections/col_brand", facts: { items: 9, owner: ME, updated_at: ago(4100) } },
  "collection:col-001": { name: "Q4 Performance Review", path: "/portal/collections/col-001", facts: { items: 4, owner: PRIYA, updated_at: ago(300) } },
  "prompt:brand-voice": { name: "Write product copy in the brand voice", path: "/portal/prompts/brand-voice", facts: { owner: DANA, updated_at: ago(12_000) } },
  "prompt:prompt-001": { name: "Discover Data Domains", path: "/portal/prompts/prompt-001", facts: {} },
  "knowledge_page:kp-seed-1": { name: "Fiscal Calendar", path: "/portal/knowledge/pages/kp-seed-1", facts: { updated_by: PRIYA, updated_at: ago(610) } },
  "resource:res-001": { name: "SQL Style Guide", path: "/portal/resources/res-001", facts: { scope: "global", path: "/documentation", type: "application/pdf", size_bytes: 2_202_009, owner: ME, changed_by: PRIYA, updated_at: ago(21_000) } },
  "resource_folder:global/documentation": { name: "documentation", path: "/portal/resources/lib/global/documentation", facts: { scope: "global", path: "/documentation", files: 18, size_bytes: 41_205_760, changed_by: PRIYA, updated_at: ago(7000) } },
  "resource_folder:global/brand": { name: "brand", path: "/portal/resources/lib/global/brand", facts: { scope: "global", path: "/brand", files: 6, size_bytes: 5_205_760, updated_at: ago(17_000) } },
  "connection:trino/acme-warehouse": { name: "acme-warehouse", path: "/portal/admin/connections?kind=trino&name=acme-warehouse", facts: { kind: "trino" } },
  "connection:warehouse": { name: "warehouse", path: "/portal/apis", facts: { kind: "trino", description: "The data warehouse" } },
  "connection:analytics-db": { name: "analytics-db", path: "/portal/apis", facts: { kind: "trino", description: "Reporting" } },
  "webhook_source:email-events": { name: "email-events", path: "/portal/admin/webhooks/email-events", facts: { input: "http", status: "healthy", events_last_day: 214, last_event_at: ago(3), files_folder: "persona/admin/webhooks/email-events", keeps: "one file per hour, containing all received events", kept: { files: 12, size_bytes: 40_960, updated_at: ago(3), changed_by: "" } } },
  "dataset:trino/acme-warehouse/retail.sales.daily_sales": { name: "daily_sales", path: "/portal/knowledge/catalog?ref=daily_sales", facts: { connection: "acme-warehouse", description: "Sales of every store, by day", owners: [PRIYA], updated_at: ago(40) } },
};
