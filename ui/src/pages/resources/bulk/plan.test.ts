import { describe, expect, it } from "vitest";
import { isIgnored, targetPath } from "./plan";

describe("isIgnored", () => {
  it("skips operating-system litter only", () => {
    expect(isIgnored(".DS_Store")).toBe(true);
    expect(isIgnored("brand/.git/config")).toBe(true);
    expect(isIgnored("__MACOSX/brand/logo.png")).toBe(true);
    expect(isIgnored("brand/Thumbs.db")).toBe(true);
    expect(isIgnored("brand/logo.png")).toBe(false);
  });
});

describe("targetPath", () => {
  it("joins the base folder and the item's folders", () => {
    expect(targetPath("brand", "")).toBe("brand");
    expect(targetPath("brand", "logos")).toBe("brand/logos");
    expect(targetPath("", "logos")).toBe("logos");
  });
});
