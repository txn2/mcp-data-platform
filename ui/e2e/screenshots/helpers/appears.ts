import { type Locator } from "@playwright/test";

/**
 * Whether something a step presses is there, once it has had time to come.
 * `isVisible()` answers at once: on a slow runner the button was not there yet,
 * the step was left out without a word, and another page was read in its place.
 */
export const appears = (what: Locator): Promise<boolean> =>
  what.waitFor({ state: "visible", timeout: 10_000 }).then(() => true, () => false);
