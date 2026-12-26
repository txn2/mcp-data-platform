import { ago, ME, mockApp, plainReleases, type MockApp } from "./appMake";

// Applications that fill the list: every status, the longest names and a
// second page.

const PEOPLE = ["sarah.chen@example.com", "david.park@example.com", "emily.watson@example.com", "marcus.johnson@example.com", "lisa.chang@example.com"];
const NAMES = ["gift-cards", "delivery-times", "staff-handbook", "window-planner", "training", "complaints", "energy-use", "key-list"];
const PROJECTS = [[{ id: "prj-openings", name: "Store openings" }], [], [{ id: "prj-reporting", name: "Weekly reporting" }], [], [{ id: "prj-spring", name: "Spring sale" }]];
const LONG = "weekly-sales-by-store-region-and-district-with-returns-and-gift";

const two = (dev: number, prod: number) => [
  { name: "dev", release: dev, who_may_release: "anyone" as const, released_only: false, schema: "", version: "v-dev-1" },
  { name: "prod", release: prod, who_may_release: "people" as const, released_only: true, schema: "", version: "v-prod-1" },
];

function plain(id: string, name: string, description: string, owner_email: string, release: number, updated: number, more: Partial<MockApp> = {}, prod = release): MockApp {
  const script = `${id}-main`;
  return mockApp({
    application: { id, name, description, owner_email, current_release: release, environments: two(release, prod), updated_at: ago(updated) },
    parts: [{ kind: "script", id: script, name: "Read the events", state: "ok", latest_version: Math.max(1, Math.min(release, 5)), owner_email, updated_at: ago(updated), added_by: owner_email, added_at: ago(400_000) }],
    releases: release ? plainReleases(release, script, Math.min(release, 5)) : [],
    ...more,
  });
}

export const MORE_APPS = (): MockApp[] => [
  plain("app-supplier", "supplier-portal", "Suppliers see their orders and send invoices.", PEOPLE[3]!, 64, 8800, {
    projects: [{ id: "prj-suppliers", name: "Supplier onboarding" }],
    waiting: { prod: { id: "apr-promote-supplier", question: "Promote release 64 of supplier-portal to prod?", by: ME, at: ago(12) } },
  }, 63),
  plain("app-shift", "shift-planner", "Plans who works when, for each store.", PEOPLE[4]!, 31, 300, { projects: [{ id: "prj-reporting", name: "Weekly reporting" }, { id: "prj-openings", name: "Store openings" }] }),
  plain("app-labels", "price-labels", "Prints price labels for shelves.", PEOPLE[1]!, 3, 12_000, { counts: "failed" }),
  plain("app-finder", "store-finder", "The page that shows the nearest store.", PEOPLE[4]!, 9, 2900, { counts: "reading" }),
  plain("app-returns", "returns-desk", "", PEOPLE[0]!, 0, 44, { parts: [] }),
  plain("app-long", LONG, "Everything about sales, returns and gifts for every store, region and district. ".repeat(12).trim(), PEOPLE[2]!, 204, 5000, {
    findings: [0, 1, 2].map((i) => ({ kind: "unwritten_table", node: `table:t${i}`, message: `“Weekly sales” reads the table “region_${i}”, but no part of this application writes it.`, blocks: i === 2 })),
  }),
  ...Array.from({ length: 48 }, (_, i) => plain(`app-more-${i}`, `${NAMES[i % 8]}-${i + 1}`, i % 4 ? `Helps the team with ${NAMES[i % 8]!.replace("-", " ")}.` : "", PEOPLE[i % 5]!, (i * 7) % 40, 900 + i * 2100, { projects: PROJECTS[i % 5] })),
];
