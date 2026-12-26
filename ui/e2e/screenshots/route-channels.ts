import type { ScreenshotRoute } from "./route-types";

// The Share dialog's channel destination (#2241). Kept apart from
// route-manifest.ts for its size.
export const channelRoutes: ScreenshotRoute[] = [
  {
    // Post to a channel (#2241, #2291): the dialog's channel view with one
    // of the bot's chat channels chosen and the preview of what it will see.
    slug: "asset-share-to-channel",
    path: "/portal/assets/ast-001",
    category: "user",
    beforeCapture: async (page) => {
      await page.getByRole("button", { name: "Share", exact: true }).click();
      await page.getByRole("button", { name: "Post to a channel" }).click();
      await page.getByRole("combobox", { name: "Channel" }).click();
      await page.getByRole("option", { name: /#town-square/ }).click();
      await page.getByLabel("Message above the link").fill("This week's numbers are in.");
      await page.waitForTimeout(300);
    },
  },
];
