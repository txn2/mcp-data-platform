import { expect, test, type Locator, type Page } from "@playwright/test";
import { PHONE, env, fitsTheScreen, signInWithKey } from "./session";

// #3047: what a project's work uses and nobody added is told on its Overview.
// test/acceptance/issue_3047_test.go makes the project, reads its uses
// through the API and hands what they say here as USES.

interface Fixture {
  project: string;
  /** The connection both a Trino and an S3 connection are named. */
  connection: string;
  source: string;
  table: string;
  /** The automation using the Trino connection, and its page. */
  automation: string;
  automationID: string;
  /** How many of the things used the reader cannot open. */
  hidden: number;
}

const f = (): Fixture => JSON.parse(env("USES")) as Fixture;
const TITLE = "Suggested items";

async function openSection(page: Page): Promise<Locator> {
  await page.goto(`/portal/projects/${f().project}`);
  const section = page.getByRole("region", { name: TITLE });
  await expect(section.getByRole("status")).toHaveCount(0);
  await expect(section).toBeVisible();
  return section;
}

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("each thing used says what uses it, and is added to the project", async ({ page }) => {
  const x = f();
  const section = await openSection(page);
  const row = (name: string) => section.getByRole("listitem").filter({ hasText: name });
  // A Trino and an S3 connection have the same name.
  await expect(row(x.connection)).toHaveCount(2);
  await expect(row(x.source)).toHaveCount(1);
  await expect(row(x.table)).toHaveCount(1);
  await expect(row(x.connection).filter({ hasText: x.automation })).not.toHaveCount(0);

  await row(x.table).getByRole("button", { name: `Add ${x.table}` }).click();
  await expect(row(x.table)).toHaveCount(0);
  await page.getByRole("button", { name: "Undo" }).click();
  await expect(row(x.table)).toHaveCount(1);
});

test("on a phone the page does not scroll sideways", async ({ page }) => {
  await page.setViewportSize(PHONE);
  await openSection(page);
  await fitsTheScreen(page);
});

test("what the reader cannot open is counted and not named", async ({ page }) => {
  const x = f();
  const section = await openSection(page);
  await expect(section.getByText(new RegExp(`^${x.hidden} items? not shown because you do not have access\\.$`))).toBeVisible();
  expect(await page.locator("main").first().innerHTML()).not.toContain(x.source);
});
