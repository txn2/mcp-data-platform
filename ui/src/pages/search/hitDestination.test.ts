import { describe, expect, it } from "vitest";

import { hitDestination } from "./hitDestination";

const to = (source: string, ref: string, isAdmin = false) => hitDestination({ source, ref }, isAdmin);

describe("where a search result opens", () => {
  it("opens each kind on its own page", () => {
    expect(to("assets", "ast-001")).toBe("/assets/ast-001");
    expect(to("prompts", "prompt-001")).toBe("/prompts/prompt-001");
    expect(to("knowledge_pages", "kp-seed-1")).toBe("/knowledge/pages/kp-seed-1");
    expect(to("sessions", "dps_9f2c")).toBe("/activity/sessions/dps_9f2c");
    expect(to("calls", "evt-1")).toBe("/activity/calls/evt-1");
    expect(to("memory", "mem-1")).toBe("/knowledge/memory/mem-1");
    expect(to("insights", "ins-1")).toBe("/knowledge/insights/ins-1");
  });

  it("opens a table and a tag in the catalog", () => {
    const table = "mcp:dataset:(trino,acme,sales.orders)";
    expect(to("catalog", table)).toBe(`/knowledge/catalog?ref=${encodeURIComponent(table)}`);
    expect(to("governance", "mcp:tag:pii")).toBe("/knowledge/catalog?ref=mcp%3Atag%3Apii");
    expect(to("catalog", "not-a-reference")).toBeNull();
  });

  it("opens tools and connections for administrators only", () => {
    expect(to("tools", "trino_query", true)).toBe("/admin/tools?selected=trino_query");
    expect(to("connections", "trino/warehouse", true)).toBe("/admin/connections");
    expect(to("tools", "trino_query")).toBeNull();
  });

  it("opens nothing for what has no page, or an id that would leave the page", () => {
    expect(to("endpoints", "GET /orders")).toBeNull();
    expect(to("knowledge_pages", "../../admin")).toBeNull();
  });

  it("follows the address the server gave", () => {
    expect(hitDestination({ source: "assets", ref: "x", portal_url: "/assets/ast-9" })).toBe("/assets/ast-9");
  });

  it("opens a full address of this portal on its page (#3715)", () => {
    const at = (path: string) => `${window.location.origin}/portal${path}`;
    expect(hitDestination({ source: "projects", ref: "p1", portal_url: at("/projects/p1") })).toBe("/projects/p1");
    expect(hitDestination({ source: "work", ref: "w1", portal_url: at("/projects/p1/work/OPS-1") })).toBe("/projects/p1/work/OPS-1");
  });

  it("never opens another host as a page of the portal, and opens the item by what it is", () => {
    expect(hitDestination({ source: "projects", ref: "p1", portal_url: "https://elsewhere.example/portal/projects/p1" })).toBe("/projects/p1");
    expect(hitDestination({ source: "work", ref: "w1", portal_url: "https://elsewhere.example/portal/projects/p1/work/OPS-1" })).toBeNull();
    expect(hitDestination({ source: "work", ref: "w1", portal_url: "javascript:alert(1)" })).toBeNull();
  });
});
