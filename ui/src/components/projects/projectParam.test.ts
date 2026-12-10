import { afterEach, describe, expect, it } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { readProjectParam, useProjectParam, withProjectParam } from "./projectParam";

// The Project filter lives in the address (#2990): a reload reads it back,
// Back restores the filter the earlier address held, and every other
// parameter is kept.
describe("projectParam", () => {
  afterEach(() => window.history.replaceState(null, "", "/"));

  it("reads a project, its sub-projects included unless sub=0", () => {
    expect(readProjectParam("")).toEqual({ project: "", sub: true });
    expect(readProjectParam("?project=prj_1")).toEqual({ project: "prj_1", sub: true });
    expect(readProjectParam("?project=prj_1&sub=0")).toEqual({ project: "prj_1", sub: false });
    expect(readProjectParam("?project=none")).toEqual({ project: "none", sub: true });
  });

  it("writes the filter and keeps the address's other parameters", () => {
    expect(withProjectParam("?q=logo", { project: "prj_1", sub: false })).toBe("?q=logo&project=prj_1&sub=0");
    expect(withProjectParam("?q=logo&project=prj_1&sub=0", { project: "", sub: false })).toBe("?q=logo");
    expect(withProjectParam("", { project: "prj_1", sub: true })).toBe("?project=prj_1");
  });

  it("survives a reload: a page opened on a filtered address starts filtered", () => {
    window.history.replaceState(null, "", "/assets?project=prj_1&sub=0");
    const { result } = renderHook(() => useProjectParam());
    expect(result.current[0]).toEqual({ project: "prj_1", sub: false });
  });

  it("puts the choice in the address, and Back restores the earlier one", () => {
    window.history.replaceState(null, "", "/assets?project=prj_1");
    const { result } = renderHook(() => useProjectParam());
    act(() => result.current[1]({ project: "prj_2", sub: true }));
    expect(window.location.search).toBe("?project=prj_2");
    expect(result.current[0].project).toBe("prj_2");

    act(() => {
      window.history.replaceState(null, "", "/assets?project=prj_1");
      window.dispatchEvent(new PopStateEvent("popstate"));
    });
    expect(result.current[0]).toEqual({ project: "prj_1", sub: true });
  });
});
