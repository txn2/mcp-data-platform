import { describe, expect, it } from "vitest";
import type { EffectiveConnection } from "@/api/admin/types";
import { connectionAddresses, mayUse, scopeRows } from "./connectionScope";

const connection = (over: Partial<EffectiveConnection>): EffectiveConnection => ({
  kind: "api",
  name: "ship",
  connection: "ship",
  source: "database",
  tools: [],
  config: {},
  ...over,
});

describe("where a secret's value goes (#3199)", () => {
  it.each([
    ["api", { base_url: "https://api.example.com" }, ["https://api.example.com"]],
    // The connection's sign-in is sent to its additional hosts too (#3130).
    ["api", { base_url: "https://api.example.com", additional_hosts: ["files.example.com", ""] }, ["https://api.example.com", "https://files.example.com"]],
    ["graphql", { endpoint_url: "https://q.example.com/graphql" }, ["https://q.example.com/graphql"]],
    ["mcp", { endpoint: "https://mcp.example.com" }, ["https://mcp.example.com"]],
    ["trino", { host: "trino.example.com", port: 443 }, ["trino.example.com:443"]],
    ["appdb", { host: "db.example.com", port: "5432" }, ["db.example.com:5432"]],
    ["appdb", { host: "db.example.com" }, ["db.example.com"]],
    ["s3", { endpoint: "https://s3.example.com" }, ["https://s3.example.com"]],
    ["s3", { region: "us-west-2" }, ["Amazon S3"]],
    ["other", { host: "x" }, []],
  ])("reads a %s connection's address from %o", (kind, config, want) => {
    expect(connectionAddresses({ kind, config })).toEqual(want);
  });

  it("knows nothing of a connection listed without its configuration", () => {
    expect(connectionAddresses({ kind: "s3", config: undefined })).toEqual([]);
  });

  it("matches a connection by the name its secrets are allowed under", () => {
    const crm = connection({ kind: "mcp", name: "crm-gateway", config: { endpoint: "https://crm.example.com", connection_name: "crm" }, waiting_for: ["key"] });
    expect(scopeRows("key", ["crm"], [crm])).toEqual([
      { name: "crm", connection: { kind: "mcp", name: "crm-gateway" }, addresses: ["https://crm.example.com"], waits: true },
    ]);
    expect(scopeRows("key", ["crm-gateway"], [crm])).toEqual([{ name: "crm-gateway", addresses: [], waits: false }]);
    // Two kinds under one name are two connections.
    expect(scopeRows("key", ["ship"], [connection({}), connection({ kind: "trino" })])).toHaveLength(2);
  });

  it("counts them in words", () => {
    const rows = (n: number, use?: string) => Array.from({ length: n }, (_, i) => ({ name: String(i), addresses: [], waits: false, use }));
    expect(mayUse(rows(1), false)).toMatch(/^One connection may use this value .* Check it first/);
    expect(mayUse(rows(3), true)).toMatch(/^Three connections may use this seed's codes .* Check them first/);
    expect(mayUse(rows(12), false)).toMatch(/^12 connections /);
    expect(mayUse(rows(1, "Bot checks"), false)).toMatch(/^One platform use /);
  });
});
