import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { BAR_HOLDS, inBar, useBar } from "./bar";
import { portalNavItems } from "./navItems";

// Chat (#3602) was told of already, except where a test is about it.
beforeEach(() => {
  localStorage.clear();
  localStorage.setItem("portal-bar-chat", "1");
});
afterEach(() => localStorage.clear());

describe("the bar on the left (#3290)", () => {
  it("starts with seven sections, in their own order (#3641, #3709, #3602)", () => {
    const { paths } = renderHook(() => useBar()).result.current;
    expect(inBar(portalNavItems, paths, "/").map((s) => s.label)).toEqual(["Home", "Inbox", "Chat", "Work", "Projects", "Assets", "Resources"]);
  });

  it("keeps a choice made before, with Work where My work was (#3709)", () => {
    localStorage.setItem("portal-bar", '["/", "/feedback", "/my-work", "/projects", "/knowledge", "/sites"]');
    const { result } = renderHook(() => useBar());
    expect(result.current.paths).toEqual(["/", "/feedback", "/work", "/projects", "/knowledge", "/sites"]);
  });

  it("adds Work once to a bar chosen before it was a section, and leaves it out when it is taken out (#3709)", () => {
    localStorage.setItem("portal-bar", '["/", "/feedback", "/projects"]');
    const { result } = renderHook(() => useBar());
    expect(result.current.paths).toEqual(["/", "/feedback", "/projects", "/work"]);
    act(() => result.current.toggle("/work"));
    expect(renderHook(() => useBar()).result.current.paths).toEqual(["/", "/feedback", "/projects"]);
  });

  it("adds Chat once in the same way, also beside Work (#3602)", () => {
    localStorage.removeItem("portal-bar-chat");
    localStorage.setItem("portal-bar", '["/", "/feedback", "/projects"]');
    const { result } = renderHook(() => useBar());
    expect(result.current.paths).toEqual(["/", "/feedback", "/projects", "/work", "/chat"]);
    act(() => result.current.toggle("/chat"));
    expect(renderHook(() => useBar()).result.current.paths).not.toContain("/chat");
  });

  it("does not push a section out of a full bar for them", () => {
    localStorage.removeItem("portal-bar-chat");
    const full = portalNavItems.map((s) => s.path).filter((p) => !["/work", "/chat"].includes(p)).slice(0, BAR_HOLDS);
    localStorage.setItem("portal-bar", JSON.stringify(full));
    expect(renderHook(() => useBar()).result.current.paths).toEqual(full);
  });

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
    if (kept.startsWith("[")) expect(paths).toEqual(["/sites", "/work"]);
  });

  it("always shows Home and the section the reader is in, in the sections' own order", () => {
    expect(inBar(portalNavItems, ["/projects"], "/sites").map((s) => s.path)).toEqual(["/", "/projects", "/sites"]);
    // A section the persona hides is not brought back by having been chosen.
    expect(inBar(portalNavItems.filter((s) => s.path !== "/projects"), ["/projects"], undefined).map((s) => s.path)).toEqual(["/"]);
  });
});
