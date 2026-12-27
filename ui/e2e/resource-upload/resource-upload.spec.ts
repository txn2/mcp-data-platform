import { expect, test, type Locator, type Page } from "@playwright/test";

// #3636 and #3637: files are brought into the place that is open, the top level
// of a library included, and each is listed once, where it is.
// test/acceptance/issue_3637_test.go runs each case on a running platform and
// checks the result through it.
//
// UPLOAD_BASE_URL is the portal's origin and UPLOAD_API_KEY the key of the
// person the case is run as. UPLOAD_PROJECT is the id of an empty project,
// UPLOAD_NAME its name, and UPLOAD_FOLDER the one folder of Global that the
// person may add to.

function env(name: string): string {
  const v = process.env[name];
  if (!v) throw new Error(`${name} is not set; this suite is run by test/acceptance/issue_3637_test.go`);
  return v;
}

const project = () => `/portal/resources/lib/${encodeURIComponent(`project:${env("UPLOAD_PROJECT")}`)}`;
const button = (at: Page | Locator, name: string) => at.getByRole("button", { name, exact: true });
/** A button above the list. An empty list has it a second time, in its middle. */
const above = (page: Page, name: string) => button(page, name).first();
/** The rows of the list, without its heading. */
const rows = (page: Page) => page.locator("table tr[data-row]");
const row = (page: Page, name: string) => rows(page).filter({ has: page.getByRole("link", { name, exact: true }) });
const windowOf = (page: Page, name: string | RegExp) => page.getByRole("dialog", { name });
const file = (name: string) => ({ name, mimeType: "text/plain", buffer: Buffer.from(`about ${name}`) });

async function signIn(page: Page, at: string): Promise<void> {
  await page.goto("/portal/?login=api_key");
  const key = page.getByLabel("Access key", { exact: true });
  await key.fill(env("UPLOAD_API_KEY"));
  await button(page, "Sign in").click();
  await expect(key).toHaveCount(0);
  await page.goto(at);
}

/** Chooses files in the upload window and sends them. */
async function send(page: Page, place: string, ...names: string[]): Promise<void> {
  const sheet = windowOf(page, `Upload to “${place}”`);
  const chooser = page.waitForEvent("filechooser");
  await button(sheet, "Select files").click();
  await (await chooser).setFiles(names.map(file));
  await button(sheet, names.length === 1 ? "Upload 1 file" : `Upload ${names.length} files`).click();
  await expect(sheet).toHaveCount(0);
}

/** Lets files go over a part of the page, as from the computer's desktop. */
async function drop(page: Page, onto: Locator, ...names: string[]): Promise<void> {
  const held = await page.evaluateHandle((all) => {
    const data = new DataTransfer();
    for (const name of all) data.items.add(new File([`about ${name}`], name, { type: "text/plain" }));
    return data;
  }, names);
  // A browser says again and again that something is held over the page.
  await expect(async () => {
    await onto.dispatchEvent("dragover", { dataTransfer: held });
    await expect(page.getByRole("status").filter({ hasText: "Drop to upload to" })).toBeVisible({ timeout: 500 });
  }).toPass();
  await onto.dispatchEvent("drop", { dataTransfer: held });
}

async function newFolder(page: Page, name: string): Promise<void> {
  await above(page, "New folder").click();
  const sheet = windowOf(page, "New folder");
  await sheet.getByRole("textbox", { name: /^Name/ }).fill(name);
  await button(sheet, "Create folder").click();
  await expect(row(page, name)).toHaveCount(1);
}

test("files go to the place that is open and are listed there once", async ({ page }) => {
  await signIn(page, project());
  await expect(page.getByText("No files yet")).toBeVisible();
  await above(page, "Upload").click();
  await expect(windowOf(page, `Upload to “${env("UPLOAD_NAME")}”`)).toBeVisible();
  await send(page, env("UPLOAD_NAME"), "floor-plan.txt", "shelf-order.txt");
  await expect(rows(page)).toHaveCount(2);
  await expect(row(page, "floor-plan.txt").getByText("New", { exact: true })).toBeVisible();
  await expect(row(page, "shelf-order.txt").getByText("New", { exact: true })).toBeVisible();

  await newFolder(page, "contracts");
  await page.getByRole("table").getByRole("link", { name: "contracts", exact: true }).click();
  await expect(page.getByText("This folder is empty")).toBeVisible();
  await above(page, "Upload").click();
  await send(page, "contracts", "lease.txt", "terms.txt");
  await expect(rows(page)).toHaveCount(2);
  await expect(page).toHaveURL(/\/contracts$/);

  // At the top level there is the folder and not what is in it.
  await page.goto(project());
  await expect(rows(page)).toHaveCount(3);
  await expect(row(page, "lease.txt")).toHaveCount(0);
  await page.getByRole("checkbox", { name: /^Select all/ }).check();
  await expect(page.getByText(/^3 selected/)).toBeVisible();

  // A search from there finds it.
  await page.getByRole("searchbox").first().fill("lease");
  await button(page.getByRole("group", { name: "Search in" }), env("UPLOAD_NAME")).click();
  await expect(row(page, "lease.txt")).toHaveCount(1);
});

test("dropped files go to the place that is open or to the folder under them", async ({ page }) => {
  await signIn(page, project());
  await expect(page.getByText("No files yet")).toBeVisible();
  await drop(page, page.getByText("No files yet"), "one.txt", "two.txt");
  await button(windowOf(page, `Upload to “${env("UPLOAD_NAME")}”`), "Upload 2 files").click();
  await expect(rows(page)).toHaveCount(2);

  await newFolder(page, "photos");
  await drop(page, row(page, "photos"), "three.txt");
  await button(windowOf(page, "Upload to “photos”"), "Upload 1 file").click();
  const said = page.locator("[data-slot=toast]");
  await expect(said).toContainText("1 file uploaded to “photos”");
  // The list stays where it is, and leads there.
  await expect(row(page, "three.txt")).toHaveCount(0);
  await button(said, "Show files").click();
  await expect(row(page, "three.txt")).toHaveCount(1);
  await drop(page, row(page, "three.txt"), "four.txt");
  await button(windowOf(page, "Upload to “photos”"), "Upload 1 file").click();
  await expect(rows(page)).toHaveCount(2);
});

async function move(page: Page, name: string, to: RegExp): Promise<void> {
  await button(page, `Actions for ${name}`).click();
  await page.getByRole("menuitem", { name: "Move to…" }).click();
  const sheet = windowOf(page, /^Move/);
  await sheet.getByRole("combobox", { name: /^Folder/ }).click();
  await page.getByRole("option", { name: to }).first().click();
  await button(sheet, "Move here").click();
  await expect(sheet).toHaveCount(0);
  await expect(row(page, name)).toHaveCount(0);
}

test("a file moves from a folder to the top level and back", async ({ page }) => {
  await signIn(page, project());
  await newFolder(page, "plans");
  await page.goto(`${project()}/plans`);
  await above(page, "Upload").click();
  await send(page, "plans", "route.txt");
  await move(page, "route.txt", /^Top level of/);
  await page.goto(project());
  await expect(row(page, "route.txt")).toHaveCount(1);
  await move(page, "route.txt", /^plans/);
  await page.goto(`${project()}/plans`);
  await expect(row(page, "route.txt")).toHaveCount(1);
});

test("another place is chosen among those that exist", async ({ page }) => {
  await signIn(page, project());
  await newFolder(page, "drafts");
  await above(page, "Upload").click();
  await button(windowOf(page, `Upload to “${env("UPLOAD_NAME")}”`), "Change folder…").click();
  const places = windowOf(page, "Change folder");
  await expect(places.getByRole("radio", { name: env("UPLOAD_NAME"), exact: true })).toBeChecked();
  await places.getByRole("searchbox", { name: "Search folders" }).fill("a-folder-nobody-made");
  await expect(places.getByText("No folder with this name.")).toBeVisible();
  await expect(places.getByRole("radio")).toHaveCount(0);
  await places.getByRole("searchbox", { name: "Search folders" }).fill("drafts");
  await places.locator("label").filter({ hasText: env("UPLOAD_NAME") }).filter({ hasText: "drafts" }).click();
  await button(places, "Use this folder").click();
  await send(page, "drafts", "letter.txt");
  await expect(rows(page)).toHaveCount(1);
  await page.goto(`${project()}/drafts`);
  await expect(row(page, "letter.txt")).toHaveCount(1);
});

test("who may add to one folder of a library is asked and sees that folder alone", async ({ page }) => {
  await signIn(page, "/portal/resources/lib/global");
  await above(page, "Upload").click();
  const places = windowOf(page, "Where do the files go?");
  await expect(places.getByRole("radio")).toHaveCount(1);
  await expect(places.getByText(`Global › ${env("UPLOAD_FOLDER")}`)).toBeVisible();
  await button(places, "Continue").click();
  await send(page, env("UPLOAD_FOLDER"), "from-the-portal.txt");
  await page.goto(`/portal/resources/lib/global/${env("UPLOAD_FOLDER")}`);
  await expect(row(page, "from-the-portal.txt")).toHaveCount(1);
});
