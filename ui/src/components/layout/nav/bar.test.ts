import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { BAR_HOLDS, inBar, useBar } from "./bar";
import { portalNavItems } from "./navItems";

beforeEach(() => localStorage.clear());
afterEach(() => localStorage.clear());

describe("the bar on the left (#3290)", () => {
  it("keeps what the reader puts in it and takes out, for the next visit", () => {
    const { result } = renderHook(() => useBar());
    act(() => result.current.toggle("/sites"));
    act(() => result.current.toggle("/resources"));
    const again = renderHook(() => useBar()).result.current.paths;
    expect(again).toContain("/sites");
    expect(again).not.toContain("/resources");
  });

  it("takes no more than it holds, and says that it is full", () => {
    const { result } = renderHook(() => useBar());
    for (const s of portalNavItems) if (!result.current.paths.includes(s.path)) act(() => result.current.toggle(s.path));
    expect(result.current.paths).toHaveLength(BAR_HOLDS);
    expect(result.current.full).toBe(true);
  });

  it.each(["nonsense", "{}", '["/gone", 4, "/sites"]'])("reads %s in storage without failing", (kept) => {
    localStorage.setItem("portal-bar", kept);
    const { paths } = renderHook(() => useBar()).result.current;
    for (const p of paths) expect(portalNavItems.map((s) => s.path)).toContain(p);
    if (kept.startsWith("[")) expect(paths).toEqual(["/sites"]);
  });

  it("always shows Home and the section the reader is in, in the sections' own order", () => {
    expect(inBar(portalNavItems, ["/projects"], "/sites").map((s) => s.path)).toEqual(["/", "/projects", "/sites"]);
    // A section the persona hides is not brought back by having been chosen.
    expect(inBar(portalNavItems.filter((s) => s.path !== "/projects"), ["/projects"], undefined).map((s) => s.path)).toEqual(["/"]);
  });
});
