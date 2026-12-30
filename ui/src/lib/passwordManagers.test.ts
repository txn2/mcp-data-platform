import fs from "fs";
import path from "path";
import { expect, it } from "vitest";

// 1Password opened its menu over the Share form and others that ask for a
// person or an email address. It skips every field of a page whose body has
// this attribute.
it("the page of the portal tells 1Password to leave its fields alone", () => {
  const page = new DOMParser().parseFromString(fs.readFileSync(path.resolve(__dirname, "../../index.html"), "utf8"), "text/html");
  expect(page.body.hasAttribute("data-1p-ignore")).toBe(true);
});
