import { describe, expect, it } from "vitest";
import { adminNavItems, portalNavItems } from "./nav/navItems";
import { ofOneThing, pageTitleFor, titleOf } from "./pageTitles";

describe("the name of a page (#3290)", () => {
  it("is the name of its section in the bar and the panel", () => {
    for (const i of [...portalNavItems, ...adminNavItems]) expect(pageTitleFor(i.path), i.path).toBe(i.label);
  });

  it("says when there is no page, or none for this person", () => {
    expect(titleOf({ route: "/nope", notFound: true, noAccess: false })).toBe("Page not found");
    expect(titleOf({ route: "/admin/keys", notFound: false, noAccess: true })).not.toBe("Keys");
  });

  it("is the kind of thing on the page of one thing, which draws the thing's own name", () => {
    expect([titleOf({ route: "/assets/a1", notFound: false, noAccess: false }), ofOneThing("/assets/a1")]).toEqual(["Asset", true]);
    expect(ofOneThing("/assets")).toBe(false);
    expect(ofOneThing("/search")).toBe(false);
  });
});
