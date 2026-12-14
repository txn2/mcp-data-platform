import { expect, test, type Locator, type Page } from "@playwright/test";
import { PHONE, env, fitsTheScreen, signInWithKey } from "./session";

// #3047: what a project's work uses is a table on its Overview.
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
const TITLE = "Used by this project's work";

async function openSection(page: Page): Promise<Locator> {
  await page.goto(`/portal/projects/${f().project}`);
  await expect(page.getByRole("button", { name: new RegExp(`^(Collapse|Open) ${TITLE}`) })).toBeVisible();
  return page.getByRole("region", { name: new RegExp(TITLE) });
}

/** cells is the text of one column of the section, top to bottom. */
const cells = (section: Locator, n: number) => section.locator("tbody tr").locator(`td:nth-child(${n})`).allInnerTexts();

test.beforeEach(async ({ page }) => {
  await signInWithKey(page);
});

test("each thing used is a row that sorts, opens and narrows", async ({ page }) => {
  const x = f();
  const section = await openSection(page);
  await expect(section.getByRole("columnheader")).toHaveText([/^Name/, /^Type/, /^Used by/]);
  await expect(section.getByRole("row").filter({ hasText: "Connection · Trino" }).filter({ hasText: x.connection })).toHaveCount(1);
  await expect(section.getByRole("row").filter({ hasText: "Connection · S3" }).filter({ hasText: x.connection })).toHaveCount(1);
  await expect(section.getByRole("row").filter({ hasText: "Webhook source" }).filter({ hasText: x.source })).toHaveCount(1);
  await expect(section.getByRole("row").filter({ hasText: "Table" }).filter({ hasText: x.table })).toHaveCount(1);

  // By type on arrival; a heading sorts, and again the other way.
  const types = await cells(section, 2);
  expect([...types].sort((a, b) => a.localeCompare(b))).toEqual(types);
  await section.getByRole("button", { name: /^Type/ }).click();
  await expect(section.getByRole("columnheader", { name: /^Type/ })).toHaveAttribute("aria-sort", "descending");
  expect(await cells(section, 2)).toEqual([...types].reverse());
  await section.getByRole("button", { name: /^Name/ }).click();
  await expect(section.getByRole("columnheader", { name: /^Name/ })).toHaveAttribute("aria-sort", "ascending");

  // The columns hold their place down the whole section.
  const lefts = await section.locator("tbody tr").evaluateAll((rows) => rows.map((r) => Array.from(r.children).map((c) => Math.round(c.getBoundingClientRect().left)).join()));
  expect(new Set(lefts).size).toBe(1);

  const find = page.getByRole("searchbox", { name: "Find in this project" });
  await find.fill(x.source);
  await expect(section.locator("tbody tr")).toHaveCount(1);
  await find.fill("s3");
  await expect(section.getByText("Connection · S3").first()).toBeVisible();
  await find.fill("nothing in this project is called this");
  await expect(section).toHaveCount(0);
  await find.fill("");

  const trino = section.getByRole("row").filter({ hasText: "Connection · Trino" }).filter({ hasText: x.connection });
  await trino.getByRole("button", { name: x.automation, exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/portal/automations/${x.automationID}`));
});

test("collapsed, it stays collapsed for this reader and this project", async ({ page }) => {
  const section = await openSection(page);
  await section.getByRole("button", { name: `Collapse ${TITLE}` }).click();
  await expect(section.getByRole("table")).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole("button", { name: `Open ${TITLE}` })).toHaveAttribute("aria-expanded", "false");
  await page.getByRole("button", { name: `Open ${TITLE}` }).click();
  await expect(section.getByRole("table")).toBeVisible();
});

test("on a phone the page does not scroll sideways", async ({ page }) => {
  await page.setViewportSize(PHONE);
  const section = await openSection(page);
  await expect(section.getByRole("table")).toBeVisible();
  await fitsTheScreen(page);
});

test("what the reader cannot open is counted and not named", async ({ page }) => {
  const x = f();
  const section = await openSection(page);
  await expect(section.getByText(`${x.hidden} more you cannot open`)).toBeVisible();
  expect(await page.locator("main").first().innerHTML()).not.toContain(x.source);
});
