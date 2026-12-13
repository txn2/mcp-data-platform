import { afterEach, describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import { goBack, useBackLabel, useNamedPage } from "./goBack";

// Every source file of the portal, read as text, for the rule below.
const sources = import.meta.glob(["/src/**/*.tsx", "!/src/**/*.test.tsx"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;

afterEach(() => {
  window.history.replaceState(null, "", "/");
  vi.restoreAllMocks();
});

describe("goBack (#2992)", () => {
  it("returns to the page the reader came from", () => {
    window.history.replaceState({ appNav: true, fromName: "Acme website" }, "", "/collections/c1");
    const back = vi.spyOn(window.history, "back").mockImplementation(() => {});
    const navigate = vi.fn();
    goBack(navigate, "/collections");
    expect(back).toHaveBeenCalledOnce();
    expect(navigate).not.toHaveBeenCalled();
  });

  it("falls back to the section for a page opened cold", () => {
    window.history.replaceState(null, "", "/collections/c1");
    const back = vi.spyOn(window.history, "back").mockImplementation(() => {});
    const navigate = vi.fn();
    goBack(navigate, "/collections");
    expect(back).not.toHaveBeenCalled();
    expect(navigate).toHaveBeenCalledWith("/collections");
  });

  it("says where the back arrow goes", () => {
    window.history.replaceState({ appNav: true, fromName: "Acme website" }, "", "/collections/c1");
    expect(renderHook(() => useBackLabel("Collections")).result.current).toBe("Back to Acme website");
    window.history.replaceState(null, "", "/collections/c1");
    expect(renderHook(() => useBackLabel("Collections")).result.current).toBe("Back to Collections");
  });

  it("records a page's own name for the page opened from it", () => {
    window.history.replaceState({ appNav: true }, "", "/projects/p1");
    renderHook(() => useNamedPage("Projects", { name: "Acme website" }));
    expect((window.history.state as { placeName?: string }).placeName).toBe("Acme website");
    expect((window.history.state as { appNav?: boolean }).appNav).toBe(true);
  });

  it("names every entry a page that stays open is shown at (#3048)", () => {
    const named = () => (window.history.state as { placeName?: string }).placeName;
    window.history.replaceState({ appNav: true }, "", "/projects/p1/knowledge");
    const page = renderHook(() => useNamedPage("Projects", { name: "Acme website" }));
    window.history.pushState({ appNav: true }, "", "/projects/p1/knowledge/positioning");
    expect(named()).toBeUndefined();
    page.rerender();
    expect(named()).toBe("Acme website");
  });

  it("no page sends its back arrow to a fixed path", () => {
    const fixed = /onBack=\{\(\) => (?:on)?[nN]avigate\(|const back = \(\) => (?:on)?[nN]avigate\(/;
    const offenders = Object.entries(sources)
      .filter(([, text]) => fixed.test(text))
      .map(([path]) => path);
    expect(Object.keys(sources).length).toBeGreaterThan(100);
    expect(offenders).toEqual([]);
  });

  it("no page drops the history entry's state when it rewrites the address", () => {
    const offenders = Object.entries(sources)
      .filter(([, text]) => text.includes("replaceState(null"))
      .map(([path]) => path);
    expect(offenders).toEqual([]);
  });
});
