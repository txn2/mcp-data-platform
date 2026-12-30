import type { Page } from "@playwright/test";

import type { ScreenshotRoute } from "./route-types";

// Settings (#3502 to #3528): every section, and what opens over one.

const section = (slug: string, id = slug): ScreenshotRoute => ({ slug: `admin-settings-${slug}`, path: `/portal/admin/settings/${id}`, category: "admin" });

const opened = (slug: string, id: string, beforeCapture: (page: Page) => Promise<void>): ScreenshotRoute => ({ ...section(slug, id), beforeCapture });

const sheet = (slug: string, id: string, button: string | RegExp): ScreenshotRoute =>
  opened(slug, id, async (page) => {
    await page.getByRole("button", { name: button }).first().click();
    await page.getByRole("dialog").waitFor();
  });

export const settingsRoutes: ScreenshotRoute[] = [
  { slug: "admin-settings", path: "/portal/admin/settings", category: "admin" },
  section("email"),
  section("channels"),
  section("general-feedback"),
  section("platform-feedback"),
  section("api-changes"),
  section("application-databases"),
  section("approvals-queue"),
  section("connection-alert", "connection-revocations"),
  section("knowledge-review"),
  section("run-failures"),
  section("storage"),
  section("webhook-alerts", "webhooks"),
  section("maps"),
  section("sites"),
  section("embed-hosts"),
  section("attributes"),
  section("logs"),
  section("resources"),
  section("bot-checks"),
  section("integrations"),
  section("references"),
  section("file-scanner"),
  section("refused-addresses"),
  section("personas"),
  section("access-requests"),
  section("draft-limits"),
  sheet("channel-add", "channels", "Add channel"),
  sheet("region-add", "maps", "Add region"),
  sheet("bot-check-add", "bot-checks", "Add bot check"),
  opened("email-changed", "email", async (page) => {
    await page.getByRole("switch", { name: "Send email" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("dialog").waitFor();
  }),
];
