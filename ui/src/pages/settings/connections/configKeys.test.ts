import { describe, expect, it } from "vitest";
import { missingKeys, nearestKey, unknownKeys } from "./configKeys";

describe("configKeys", () => {
  it("reads each missing key a refusal names", () => {
    const detail =
      "invalid connection config: validating mcp config: gateway: endpoint is required; oauth_token_url is required; oauth_client_id is required. GET /api/v1/admin/connection-kinds/mcp lists every key this kind's config takes.";
    expect(missingKeys(detail)).toEqual(["endpoint", "oauth_token_url", "oauth_client_id"]);
    expect(missingKeys("failed to save connection instance")).toEqual([]);
  });

  it("lists the keys the kind does not read, and the key meant", () => {
    const props = ["endpoint", "auth_mode", "credential"];
    expect(unknownKeys({ endpoint: "x", end_point: "y", zeta: 1 }, props)).toEqual(["end_point", "zeta"]);
    expect(unknownKeys({ end_point: "y" }, undefined)).toEqual([]);
    expect(nearestKey("end_point", props)).toBe("endpoint");
    expect(nearestKey("zeta", props)).toBe("");
  });
});
