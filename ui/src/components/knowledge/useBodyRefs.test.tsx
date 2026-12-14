import { describe, expect, it, vi } from "vitest";
import { renderHook } from "@testing-library/react";
import type { ResolvedRef } from "@/lib/entityRefs";

const answered = vi.hoisted(() => ({ data: undefined as Map<string, unknown> | undefined }));
vi.mock("@/api/portal/hooks", () => ({ useResolveRefs: () => answered }));

import { useBodyRefs } from "./useBodyRefs";

const labels = (m: Map<string, ResolvedRef>) => [...m].map(([urn, r]) => `${urn}=${r.label}`);

describe("useBodyRefs (#3048)", () => {
  it("reads as the kind's word until the server names the item, and never as its id", () => {
    const body = "mcp:asset:a1, mcp:resource:r1, mcp:script:s1 and mcp:connection:(trino,warehouse)";
    const { result, rerender } = renderHook(() => useBodyRefs(body));
    expect(labels(result.current)).toEqual(["mcp:asset:a1=Asset", "mcp:resource:r1=Resource", "mcp:script:s1=Automation", "mcp:connection:(trino,warehouse)=warehouse (trino)"]);
    answered.data = new Map([["mcp:asset:a1", { urn: "mcp:asset:a1", type: "asset", label: "Plan", exists: true, accessible: true }]]);
    rerender();
    expect(labels(result.current)[0]).toBe("mcp:asset:a1=Plan");
  });

  it("has nothing for a page with no body yet", () => {
    expect(renderHook(() => useBodyRefs(undefined)).result.current.size).toBe(0);
  });
});
