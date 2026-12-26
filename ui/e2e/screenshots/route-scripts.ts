import type { Page } from "@playwright/test";

import { from, fromMenu, pressing } from "./helpers/opens";
import { applicationRoutes } from "./route-applications";
import { projectRoutes } from "./route-projects";
import { type ScreenshotRoute } from "./route-types";

// Automations (#3399 to #3423): the lists, one automation with each of its
// parts, and the windows over them.

const LIST = "/automations";
const REPORT = "/script-001";
const REGION = "/au-region";
const HOURS = "/au-hours";
const REFUNDS = "/au-refunds";
const MENU = "More actions for this automation";

type Before = (page: Page) => Promise<void>;
const of = (category: ScreenshotRoute["category"], root: string) => (slug: string, path: string, ...steps: Before[]): ScreenshotRoute => ({
  slug, path: root + path, category,
  ...(steps.length > 0 && { beforeCapture: async (page) => { for (const step of steps) await step(page); } }),
});
const at = of("user", `/portal${LIST}`);
const admin = of("admin", `/portal/admin${LIST}`);

const adding = (what: RegExp) => fromMenu("Add handler…", what);
const run = (kind: string) => `${REGION}/runs/au-region-${kind}`;

export const userScriptRoutes: ScreenshotRoute[] = [
  at("scripts", ""),
  at("scripts-empty", "?mock=no-automations"),
  at("scripts-attention", "?f.show=attention"),
  at("script-new", "", pressing("New automation")),
  at("scripts-schedules", "/schedules"),
  at("scripts-schedules-list", "/schedules?as=list"),
  at("script-schedule-new", `${REGION}/handlers`, adding(/^Schedule/)),
  at("scripts-runs", "/runs"),
  at("scripts-runs-charts", "/runs?as=charts"),
  // One automation: what it does and how it stands.
  at("script-detail", REPORT),
  at("script-overview", `${REPORT}/overview`),
  at("script-changes", `${REPORT}/overview`, from("What changed")),
  at("script-documentation", `${REPORT}?edit=about`),
  at("script-run-values", REPORT, pressing("Run…")),
  at("script-rename", REGION, fromMenu(MENU, "Rename…")),
  at("script-delete", REPORT, fromMenu(MENU, "Delete…")),
  at("script-turn-off", REPORT, fromMenu(MENU, "Turn off…")),
  // What starts it.
  at("script-handlers", `${REFUNDS}/handlers`),
  at("script-schedule-paused", "/au-returns/handlers?open=au-returns-h1"),
  at("script-endpoint", `${REFUNDS}/handlers?open=au-refunds-h3`),
  at("script-form", `${HOURS}/handlers?open=au-hours-h1`),
  at("script-webhook-new", `${REGION}/handlers`, adding(/^Webhook/)),
  at("script-file-event-new", `${REGION}/handlers`, adding(/^Data event/)),
  at("script-policy-new", `${REGION}/handlers`, adding(/^Policy/)),
  at("script-endpoint-new", `${REPORT}/handlers`, adding(/^Endpoint/)),
  at("script-submissions", `${HOURS}/submissions`),
  at("script-submission", `${HOURS}/submissions?open=sub-1000`),
  at("script-submissions-export", `${HOURS}/submissions`, pressing("Export…")),
  // Its code.
  at("script-source", `${REPORT}/source`),
  at("script-dry-run", `${REGION}/source`, pressing("Try…", "Try"), async (page) => page.getByRole("region", { name: "Result" }).getByText(/It takes 60 seconds at most/).waitFor({ state: "hidden" })),
  at("script-tests", `${REPORT}/tests`),
  at("script-flow-run", `${REGION}?run=au-region-mistake`),
  at("script-versions", `${REPORT}/versions`),
  at("script-compare", `${REPORT}/versions?version=7`),
  at("script-go-back", `${REPORT}/versions?version=7`, pressing("Restore this version…")),
  at("script-libraries", `${REPORT}/libraries`),
  at("script-library-newer", `${REPORT}/libraries`, pressing("Use a newer version…")),
  at("script-library", "/script-006/used-by"),
  // Its runs.
  at("script-runs", `${REPORT}/runs`),
  at("script-run-log", run("ok")),
  at("script-run-failed", run("mistake")),
  at("script-run-waiting", run("asks")),
  at("script-run-again", run("ok"), pressing("Run again…")),
  at("script-run-looked", run("mistake"), pressing("Mark as looked at…")),
  // What it wrote and remembers, and who can use it.
  at("script-produced", `${REPORT}/files`),
  at("script-state", `${REPORT}/files`, from("Memory between runs")),
  at("script-memory-edit", `${REPORT}/files`, pressing("Edit…")),
  at("script-access", `${REPORT}/access`),
  at("script-access-give", `${REPORT}/access`, pressing("Give access…")),
  // A finished script of a vendor.
  at("script-template", "/templates/stripe-api-2025-01/refund_report"),
  at("script-template-use", "/templates/stripe-api-2025-01/refund_report", pressing("Use this template…")),
];

export const adminScriptRoutes: ScreenshotRoute[] = [
  admin("admin-handlers", "/handlers"),
  admin("admin-endpoints", "/endpoints"),
  admin("admin-endpoint-new", "/endpoints", pressing("New endpoint")),
  admin("admin-endpoint-detail", "/endpoints/audience-export"),
  admin("admin-scripts", ""),
  admin("admin-script-detail", REPORT),
  admin("admin-script-owner", `${REPORT}/access`, pressing("Change…")),
  admin("admin-script-schedules", "/schedules"),
  admin("admin-script-runs", "/runs"),
];

// What a person builds and gathers, captured in one run of the manifest: their
// automations, the applications made of automations (#2411), and the projects
// that gather a team's work (#2892).
export const workRoutes: ScreenshotRoute[] = [
  ...userScriptRoutes,
  ...applicationRoutes,
  ...projectRoutes,
];
