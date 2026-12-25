import { describe, expect, it } from "vitest";

import { SITES_PLAN, deletesMore, sitesRisks, unknownWords } from "./sitesPlan";

const was = SITES_PLAN.read({ pages_domain: "pages.example.net", releases_keep: 50, releases_mode: "delete", traffic_minute_hours: 24, crawl_max_bytes: 7 });
const facts = { sites: 9, applications: 4, largest_files: 1, largest_bytes: 1 };

describe("the settings of sites", () => {
  it("send back what has no field, and 0 for keeping every release", () => {
    expect(was.traffic_minute_hours).toBe(86_400);
    expect(SITES_PLAN.write(was, was)).toMatchObject({ crawl_max_bytes: 7, releases_keep: 50, traffic_minute_hours: 24 });
    expect(SITES_PLAN.write({ ...was, all: true }, was)).toMatchObject({ releases_keep: 0 });
    expect(SITES_PLAN.read({ releases_keep: 0 })).toMatchObject({ all: true, releases_keep: 50 });
  });

  it("ask before every site moves, with how many", () => {
    const [risk] = sitesRisks(was, { ...was, pages_domain: "new.example.net" }, facts, undefined);
    expect(risk?.text).toContain("9 sites and 4 applications move from pages.example.net to new.example.net");
    expect(sitesRisks(was, { ...was, pages_domain: "" }, { ...facts, sites: 1, applications: 0 }, undefined)[0]?.text).toContain("1 site loses its address");
    expect(sitesRisks({ ...was, pages_domain: "" }, was, facts, undefined)).toEqual([]);
  });

  it("ask before a cleanup deletes more than it does today", () => {
    expect(deletesMore(was, { ...was, releases_keep: 10 })).toBe(10);
    expect(deletesMore(was, { ...was, releases_keep: 60 })).toBeNull();
    expect(deletesMore({ ...was, releases_mode: "report" }, was)).toBe(50);
    expect(deletesMore(was, { ...was, releases_keep: 10, all: true })).toBeNull();
    const less = { ...was, releases_keep: 10 };
    expect(sitesRisks(was, less, facts, { releases: 3, sites: 2 } as Parameters<typeof sitesRisks>[3])[0]?.text).toContain("about 3 releases of 2 sites");
    expect(sitesRisks(was, less, facts, { releases: 0, sites: 0 } as Parameters<typeof sitesRisks>[3])).toEqual([]);
    expect(sitesRisks(was, less, facts, undefined)[0]?.text).toContain("every release that is older");
  });

  it("notice a word in double braces that nothing is filled in for", () => {
    expect(unknownWords("{{domain}} {{ zone }} {{nmae}} {{nmae}}")).toEqual(["nmae"]);
  });
});
