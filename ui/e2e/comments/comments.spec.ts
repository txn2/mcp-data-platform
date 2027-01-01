import { expect, test, type Locator, type Page } from "@playwright/test";
import { openFeedback } from "../feedback-drawer/openFeedback";
import { given, signIn } from "../signIn";

// The box a comment is written in, as a Member of a project (#3724, #3731).
// test/acceptance makes the project and runs one case at a time.
//
// COMMENTS_ITEM and COMMENTS_EPIC are the addresses of a work item and an epic,
// COMMENTS_ASSET one of an asset with a thread that holds COMMENTS_MARKER.

const BUTTONS = ["Bold", "Italic", "Heading", "Bullet list", "Numbered list", "Task list", "Quote", "Link", "Table", "Image", "Diagram", "Code", "Divider", "Name someone"];
const PHONE = { width: 390, height: 844 };

// Its text is not there while the preview is.
const composer = (page: Page) => page.getByTestId("message-field").filter({ has: page.getByRole("button", { name: "Comment", exact: true }) });
const field = (page: Page) => composer(page).getByRole("textbox", { name: "Write a comment" });
const tool = (box: Locator, name: string) => box.getByRole("toolbar", { name: "Formatting" }).getByRole("button", { name, exact: true });

async function openAt(page: Page, address: string): Promise<void> {
  await signIn(page);
  await page.goto(address);
  await expect(field(page)).toBeVisible();
}

async function hasItsButtons(box: Locator, buttons = BUTTONS): Promise<void> {
  await expect(box.getByRole("button", { name: "Write", exact: true })).toBeVisible();
  await expect(box.getByRole("button", { name: "Preview", exact: true })).toBeVisible();
  for (const name of buttons) await expect(tool(box, name), name).toBeAttached();
}

/** A picture of one color, as a browser gives one that was copied. */
async function paste(page: Page, color: string): Promise<void> {
  await field(page).evaluate(async (area, fill) => {
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 24;
    const draw = canvas.getContext("2d")!;
    draw.fillStyle = fill;
    draw.fillRect(0, 0, 24, 24);
    const blob = await new Promise<Blob>((done) => canvas.toBlob((b) => done(b!), "image/png"));
    const data = new DataTransfer();
    data.items.add(new File([blob], "image.png", { type: "image/png" }));
    area.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
  }, color);
}

for (const [what, address] of [["a work item", "COMMENTS_ITEM"], ["an epic", "COMMENTS_EPIC"]] as const) {
  test(`the box is open before anything is typed, on ${what}`, async ({ page }) => {
    await openAt(page, given(address));
    const box = composer(page);
    await hasItsButtons(box);
    await expect(box.getByRole("button", { name: "Attach" })).toBeVisible();
    await expect(box.getByRole("button", { name: "Comment", exact: true })).toBeVisible();
    const lines = await field(page).evaluate((area) => {
      const style = getComputedStyle(area);
      return (area.clientHeight - parseFloat(style.paddingTop) - parseFloat(style.paddingBottom)) / parseFloat(style.lineHeight);
    });
    expect(Math.round(lines), "lines to write in").toBeGreaterThanOrEqual(3);

    await page.setViewportSize(PHONE);
    await page.reload();
    await expect(field(page)).toBeVisible();
    await hasItsButtons(composer(page));
    await expect(composer(page).getByRole("button", { name: "Attach" })).toBeVisible();
    await expect(composer(page).getByRole("button", { name: "Comment", exact: true })).toBeVisible();
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });
}

test("a file is attached and sent without a text", async ({ page }) => {
  await openAt(page, given("COMMENTS_ITEM"));
  const chooser = page.waitForEvent("filechooser");
  await composer(page).getByRole("button", { name: "Attach" }).click();
  await page.getByRole("menuitem", { name: /From this computer/ }).click();
  await (await chooser).setFiles({ name: "till plan.txt", mimeType: "text/plain", buffer: Buffer.from("One till at each door.\n") });
  const send = composer(page).getByRole("button", { name: "Comment", exact: true });
  await expect(send).toBeEnabled();
  await send.click();
  await expect(page.getByRole("region", { name: "Discussion" }).getByRole("link", { name: "Open till plan.txt" })).toBeVisible();
});

test("the reply box in the feedback panel opens when it is given the focus", async ({ page }) => {
  await signIn(page);
  await page.goto(given("COMMENTS_ASSET"));
  await openFeedback(page);
  await page.getByRole("button", { name: new RegExp(given("COMMENTS_MARKER")) }).first().click();
  const reply = page.getByTestId("reply-composer");
  const text = reply.getByRole("textbox");
  await expect(text).toBeVisible();
  await expect(reply.getByRole("toolbar", { name: "Formatting" })).toHaveCount(0);
  await text.focus();
  // An asset's discussion takes no files, so it has no button for a picture.
  await hasItsButtons(reply, BUTTONS.filter((name) => name !== "Image"));
  await expect(tool(reply, "Image")).toHaveCount(0);
  await expect(reply.getByRole("button", { name: "Reply", exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Back to list" }).focus();
  await expect(reply.getByRole("toolbar", { name: "Formatting" }), "it stays open").toBeVisible();
});

/** What a read text consists of, in order. */
const parts = (body: Locator) => body.evaluate((el) => [...el.querySelectorAll("h1,h2,h3,h4,ol,table,code,img,input[type=checkbox]")].map((n) => n.tagName.toLowerCase().replace(/^h\d$/, "heading")));

test("a comment is written with the buttons alone, two pictures between its steps, and reads as in the preview", async ({ page }) => {
  await openAt(page, given("COMMENTS_ITEM"));
  const box = composer(page);
  const area = field(page);
  const end = () => area.press("ControlOrMeta+End");
  const next = async () => { await end(); await area.pressSequentially("\n\n"); };

  await tool(box, "Heading").click();
  await area.pressSequentially("Opening the till");
  await next();
  await tool(box, "Numbered list").click();
  await area.pressSequentially("Turn the key");
  await next();
  await paste(page, "#c00");
  await expect(area).toHaveValue(/!\[[^\]]*\]\(\S*resource:[\w-]+\)/);
  await end();
  await area.pressSequentially("Then count the float.\n\n");
  await paste(page, "#00c");
  await expect.poll(async () => (await area.inputValue()).match(/resource:[\w-]+\)/g)?.length).toBe(2);
  await end();
  await tool(box, "Task list").click();
  await area.pressSequentially("Float counted");
  await next();
  await tool(box, "Table").click();
  await next();
  await tool(box, "Code").click();
  await end();

  await box.getByRole("button", { name: "Preview", exact: true }).click();
  const shown = box.getByTestId("comment-preview");
  const want = ["heading", "ol", "img", "img", "input", "table", "code"];
  await expect.poll(() => parts(shown), "in the preview").toEqual(want);
  await expect.poll(() => shown.locator("img").evaluateAll((all) => all.every((i) => (i as HTMLImageElement).naturalWidth === 24))).toBe(true);
  await box.getByRole("button", { name: "Write", exact: true }).click();
  await box.getByRole("button", { name: "Comment", exact: true }).click();
  await expect(area).toHaveValue("");

  const said = page.getByRole("region", { name: "Discussion" }).getByRole("article").filter({ hasText: "Opening the till" });
  await expect.poll(() => parts(said), "once it is sent").toEqual(want);
  await expect.poll(() => said.locator("img").evaluateAll((all) => all.every((i) => (i as HTMLImageElement).naturalWidth === 24))).toBe(true);

  // The author presses its task box, and it stays pressed.
  const task = said.getByRole("checkbox", { name: "Task" });
  await expect(task).not.toBeChecked();
  await task.click();
  await expect(task).toBeChecked();
  await expect(said).toContainText("edited");
  await page.reload();
  await expect(said.getByRole("checkbox", { name: "Task" })).toBeChecked();
});

test("somebody else's task box is only read", async ({ page }) => {
  await openAt(page, given("COMMENTS_ITEM"));
  const said = page.getByRole("article").filter({ hasText: given("COMMENTS_MARKER") });
  await expect(said.getByRole("checkbox", { name: "Task" })).toHaveCount(2);
  for (const box of await said.getByRole("checkbox", { name: "Task" }).all()) await expect(box).toBeDisabled();
});

test("every button is reached and pressed with the keyboard and has a name", async ({ page }) => {
  await openAt(page, given("COMMENTS_ITEM"));
  const row = composer(page).getByRole("toolbar", { name: "Formatting" });
  // Image is there once it is known whose files the comment can have.
  await hasItsButtons(composer(page));
  await tool(composer(page), "Bold").focus();
  for (const name of BUTTONS.slice(1)) {
    await page.keyboard.press("ArrowRight");
    await expect(row.getByRole("button", { name, exact: true }), name).toBeFocused();
  }
  expect(await row.getByRole("button").evaluateAll((all) => all.filter((b) => b.tabIndex === 0).length), "stops for Tab").toBe(1);
  await page.keyboard.press("Home");
  await page.keyboard.press("Enter");
  await expect(field(page)).toHaveValue(/^\*\*.*\*\*$/);
  await expect(field(page)).toBeFocused();
});

test("20,001 characters are refused before they are sent", async ({ page }) => {
  await openAt(page, given("COMMENTS_ITEM"));
  await field(page).fill("x".repeat(20_001));
  await expect(composer(page).getByRole("alert")).toHaveText("1 character too many. A comment has up to 20,000.");
  await expect(composer(page).getByRole("button", { name: "Comment", exact: true })).toBeDisabled();
  await field(page).fill("");
});
