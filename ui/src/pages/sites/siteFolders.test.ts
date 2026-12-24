import { describe, expect, it } from "vitest";
import type { SiteEnvironment } from "@/api/portal/hooks/sites";
import { folderReaders, libraryLabel } from "./siteFolders";

const env = (name: string, more: Partial<SiteEnvironment> = {}) => ({ name, public_domains: [], internal_view: false, ...more }) as SiteEnvironment;

describe("folderReaders (#3567)", () => {
  it("puts the environments with one audience together, and names each public domain", () => {
    const got = folderReaders([
      env("dev"),
      env("stage"),
      env("intranet", { internal_view: true }),
      env("shop", { access: "application" }),
      env("prod", { public_domains: ["www.example.com", "example.com"] }),
    ]);
    expect(got.map((g) => g.environments)).toEqual([["dev", "stage"], ["intranet"], ["shop"], ["prod"]]);
    expect(got[0]?.readers).toContain("whoever it is shared with");
    expect(got[1]?.readers).toContain("everyone signed in to the platform");
    expect(got[2]?.readers).toBe("everyone the application signs in");
    expect(got[3]?.readers).toContain("anyone at www.example.com and example.com, and at its other addresses administrators");
  });
});

describe("libraryLabel", () => {
  it("names a project the reader is on, and only says it is one otherwise", () => {
    const m = { scope: "project" as const, scope_id: "prj_1", folder: "plans" };
    expect(libraryLabel(m, [{ id: "prj_1", name: "Warehouse move" }])).toBe("Project Warehouse move: plans");
    expect(libraryLabel(m)).toBe("Project: plans");
  });
});
