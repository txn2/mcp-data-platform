import { added, ago, env, ME, mockApp, part, type MockApp } from "./appMake";
import type { Release } from "@/api/applications/types";

// An application with three environments whose owner is not an administrator
// (#3753): "store-visits" of sarah.chen@example.com. localStorage["mock-apps"]
// puts it among the others: "visits", "visits-waiting" while her promotion
// waits for an administrator, and "visits-approved" once one allowed it.

const NOTES = ["Photos of a visit", "Visits by region", "Remind a manager the day before", "Follow-ups of a visit", "First version"];
const CHANGES: [string, number][] = [["visit-save", 4], ["visit-report", 2], ["visit-remind", 1], ["visit-save", 3], ["visit-save", 1]];

const releases = (): Release[] => NOTES.map((note, i) => {
  const [id, to] = CHANGES[i]!;
  const number = NOTES.length - i;
  return {
    number, action: "release", created_by: ME, created_at: ago(40 + i * 12_000), note, migration_version: Math.max(1, number - 1),
    changes: { parts: [added("script", id, to, to - 1)], applied: number === 5 ? [4] : [] },
  };
});

const EPOCH = ago(40);

export function visits(): MockApp {
  return mockApp({
    application: {
      id: "app-visits", name: "store-visits", description: "Plans the visits to stores, and keeps what was found there.", owner_email: ME, connection: "acme-shop", schema: "visits", current_release: 5,
      environments: [env("dev", 5, { schema: "visits_dev" }), env("test", 4, { schema: "visits_test" }), env("prod", 4, { schema: "visits" })], updated_at: EPOCH,
    },
    parts: [
      part("script", "visit-save", "Save a visit", 4), part("script", "visit-report", "Report the visits of a week", 2), part("script", "visit-remind", "Remind the manager", 2, { schedules: [{ cron_spec: "0 8 * * *", timezone: "UTC", enabled: true }] }),
      part("schema", "acme-shop/visits", "visits", null),
    ],
    releases: releases(),
    migrations: ["tables of visits", "add follow-ups", "add the region", "add photos"].map((name, i) => ({ version: i + 1, name, reversible: true })),
    applied: { dev: 4, test: 3, prod: 3 },
    promotedBy: "david.park@example.com",
    projects: [{ id: "prj-openings", name: "Store openings" }],
  });
}

/** What the page says of the promotion she asked for. */
export const asked = (app: MockApp, to: string) => ({ id: "apr_visits_test", question: `Sarah Chen asks to promote release ${app.application.environments[0]!.release} of ${app.application.name} to ${to}.`, by: ME, at: new Date().toISOString() });

export function visitsNow(): MockApp[] {
  const now = globalThis.localStorage?.getItem("mock-apps") ?? "";
  if (!now.startsWith("visits")) return [];
  const app = visits();
  if (now === "visits-waiting") app.waiting = { test: { ...asked(app, "test"), at: ago(12) } };
  if (now === "visits-approved") app.approved = { test: { id: "apr_visits_test", release: 5, by: "admin@example.com", at: ago(3) } };
  return [app];
}
