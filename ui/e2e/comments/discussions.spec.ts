import { expect, test } from "@playwright/test";
import { given, signIn } from "../signIn";

// The Discussions of a project, as its Lead uses them (#3597). DISCUSSIONS is
// the address of the tab of a project with no topic, and TOPIC_TITLE the title
// to write; test/acceptance makes the project.

test("a topic is started, answered, pinned, closed, opened, marked answered and deleted", async ({ page }) => {
  const title = given("TOPIC_TITLE");
  const more = async (entry: string) => {
    await page.getByRole("button", { name: "More actions for this topic" }).click();
    await page.getByRole("menuitem", { name: entry }).click();
  };
  const said = (words: string) => page.getByRole("article").filter({ hasText: words });
  const write = async (words: string) => {
    await page.getByRole("textbox", { name: "Write a reply" }).fill(words);
    await page.getByRole("button", { name: "Reply", exact: true }).last().click();
    await expect(said(words)).toBeVisible();
  };
  await signIn(page);
  await page.goto(given("DISCUSSIONS"));
  await page.getByRole("button", { name: "New topic" }).first().click();
  const sheet = page.getByRole("dialog");
  await sheet.getByRole("textbox", { name: "Title" }).fill(title);
  await sheet.getByRole("textbox", { name: "Message" }).fill("The dark one?");
  await sheet.getByRole("button", { name: "Post topic" }).click();
  await expect(page.getByRole("heading", { name: title })).toBeVisible();
  await expect(page).toHaveURL(/\/discussions\/[\w-]+$/);

  await write("Dark, as in the plan.");
  await said("Dark, as in the plan.").getByRole("button", { name: /^More/ }).click();
  await page.getByRole("menuitem", { name: "Mark as the answer" }).click();
  await expect(page.getByRole("region", { name: "Answer" })).toBeVisible();

  await more("Pin to the top of the list");
  await more("Close topic");
  await expect(page.getByText("This topic is closed")).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Write a reply" })).toHaveCount(0);
  await page.reload();
  await page.getByRole("button", { name: "Reopen topic" }).click();
  await write("One more thing.");

  await page.goto(given("DISCUSSIONS"));
  const row = page.getByRole("list", { name: "Topics" }).getByRole("listitem").filter({ hasText: title });
  await expect(row).toContainText("Answered");
  await expect(row).toContainText("Pinned");
  await row.getByRole("link", { name: title }).click();
  await more("Delete topic…");
  await page.getByRole("dialog").getByRole("button", { name: "Delete topic" }).click();
  await expect(page.getByRole("list", { name: "Topics" })).toHaveCount(0);
  await expect(page.getByText(title)).toHaveCount(0);
});
