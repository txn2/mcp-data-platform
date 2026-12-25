import { expect, it } from "vitest";

import { saySiteRefusal, siteRefusal } from "./siteRefusal";

const type = (code: string) => `urn:mcp-data-platform:problem:${code}`;
const contract = { type: type("site-contract"), can_force: true, sites: [{ part_id: "store-web/dev", release: 22, works_with: ">=2 <4", contract: 5 }] };

it("goes by the code of a refusal and never by its words", () => {
  expect(siteRefusal(contract)).toEqual({ sites: ["store-web/dev"], mayForce: true });
  expect(siteRefusal({ type: "about:blank", detail: "move the part in this release, or release with force" })).toBeNull();
  expect(siteRefusal({})).toBeNull();
});

it("says which versions the site works with, and what still runs", () => {
  const said = saySiteRefusal(contract, "dev still runs release 14.");
  expect(said.text).toContain("Release 22 of “store-web, dev” works with interface version 2 to 3, and this application has version 5.");
  expect(said).toMatchObject({ title: "A site does not work with this release", still: "dev still runs release 14.", todo: expect.stringContaining("release anyway") });
});

it("offers no release over a site that has nothing to use", () => {
  const refusal = { type: type("site-not-ready"), can_force: false, sites: [{ part_id: "a/dev" }, { part_id: "b/dev" }] };
  expect(siteRefusal(refusal)?.mayForce).toBe(false);
  expect(saySiteRefusal(refusal, "")).toMatchObject({ title: "Some sites have no release", todo: "Publish a release of the sites, then release again." });
});
