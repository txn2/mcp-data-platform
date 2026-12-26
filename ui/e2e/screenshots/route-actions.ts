import { type Page } from "@playwright/test";

// What more than one capture presses: the Share window and a mention in feedback.

/** A row's own page: the first link of a row, in the table or among the cards of a phone. */
export const ROW_LINK = "main [data-row] a";

/** openShareDialog opens the asset viewer's Share dialog on its Share view (#2291). */
export async function openShareDialog(page: Page): Promise<void> {
  await page.getByRole("button", { name: "Share", exact: true }).first().click();
  await page.getByRole("dialog").getByText("People with access").waitFor();
  await page.waitForTimeout(500);
}

/** openFeedback opens the feedback of an asset: with its button, which a phone has in the menu. */
export async function openFeedback(page: Page): Promise<void> {
  const main = page.getByRole("main");
  const button = main.getByRole("button", { name: /Feedback/ });
  const more = main.getByRole("button", { name: "More for this asset" });
  await more.waitFor();
  if (await button.count()) return button.first().click();
  await more.click();
  await page.getByRole("menuitem", { name: "Feedback" }).click();
}

/**
 * openShareDialogAccessMenu opens General access's menu, the one place the
 * three modes are described side by side (#2291).
 */
export async function openShareDialogAccessMenu(page: Page): Promise<void> {
  await openShareDialog(page);
  await page.getByRole("button", { name: /^General access:/ }).click();
  await page.getByRole("menuitemradio", { name: /Only people added/ }).waitFor();
  await page.waitForTimeout(300);
}

/**
 * openShareDialogPublicLink shows the Share view of an asset whose general
 * link anyone can open: what is asked first, what the link does, and the date
 * it stops working (#2291).
 */
export async function openShareDialogPublicLink(page: Page): Promise<void> {
  await openShareDialog(page);
  await page.getByRole("button", { name: /^General access:/ }).click();
  await page.getByRole("menuitemradio", { name: /Anyone with the link/ }).click();
  await page.getByRole("dialog", { name: "Let anyone with the link open this?" }).getByRole("button", { name: "Turn on" }).click();
  await page.getByText("No sign-in. Anyone the link is forwarded to can open it.").waitFor();
  await page.waitForTimeout(300);
}

/**
 * openShareDialogWithRecipient searches for a person and a guest and adds
 * both, the Adding people state: who was chosen, what a guest can do, Tell them
 * and the message (#2291).
 */
export async function openShareDialogWithRecipient(page: Page): Promise<void> {
  await openShareDialog(page);
  const dialog = page.getByRole("dialog");
  await dialog.getByRole("combobox", { name: "People, personas or an email address" }).fill("emily");
  await page.getByRole("option", { name: /Emily Watson/ }).click();
  await dialog.getByRole("combobox", { name: "People, personas or an email address" }).fill("lee@partner.example");
  await page.getByRole("option", { name: /lee@partner\.example/ }).click();
  await dialog.getByLabel("Message").fill("The Q3 numbers you asked about.");
  await page.waitForTimeout(300);
}

/**
 * openShareDialogSearching types two letters into the Share view's box, the
 * state that lists the matching personas and people (#2291).
 */
export async function openShareDialogSearching(page: Page): Promise<void> {
  await openShareDialog(page);
  await page.getByRole("dialog").getByRole("combobox", { name: "People, personas or an email address" }).fill("da");
  await page.getByRole("listbox").waitFor();
  await page.waitForTimeout(400);
}

/**
 * openFeedbackMentionComposer opens an asset's feedback panel and starts a new
 * thread whose body carries an @-mention, which is the only state showing the
 * audience-scoped type-ahead (#627).
 */
export async function openFeedbackMentionComposer(page: Page): Promise<void> {
  await openFeedback(page);
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page.getByPlaceholder("Write your feedback").fill("cc @marcus");
  await page.waitForTimeout(500);
}
