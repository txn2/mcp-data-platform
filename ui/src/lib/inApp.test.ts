import { describe, expect, it } from "vitest";

import { inApp } from "./inApp";

const here = window.location.origin;

describe("an address the server gave, as a page of the portal", () => {
  it.each([
    ["a path with the portal's base", "/portal/projects/p1", "/projects/p1"],
    ["a path of the shell", "/projects/p1?tab=work", "/projects/p1?tab=work"],
    ["a full address of this portal (#3715)", `${here}/portal/projects/p1/work?item=OPS-1#c4`, "/projects/p1/work?item=OPS-1#c4"],
    ["a full address with a name that is escaped", `${here}/portal/sites/a%20b`, "/sites/a%20b"],
  ])("opens %s", (_, address, path) => expect(inApp(address)).toBe(path));

  it.each([
    ["another host", "https://elsewhere.example/portal/projects/p1"],
    ["another port of this host", `${new URL(here).protocol}//${new URL(here).hostname}:9/portal/projects/p1`],
    ["another host without a scheme", "//elsewhere.example/portal/projects/p1"],
    ["what is no page of the portal", `${here}/api/v1/portal/assets/a1`],
    ["a script", "javascript:alert(1)"],
    ["a file inside the address", `data:text/html,<a href="/portal/">`],
    ["nothing", ""],
    ["what is no address", "projects/p1"],
  ])("opens nothing for %s", (_, address) => expect(inApp(address)).toBe(""));
});
