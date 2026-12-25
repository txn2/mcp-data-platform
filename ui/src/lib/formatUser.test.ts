import { describe, it, expect } from "vitest";
import { formatUser, parsePrincipal } from "./formatUser";

const OWNER = "analyst@example.com";

describe("reading a principal off a user id", () => {
  it("separates the automations from the person by the prefix the platform mints", () => {
    expect(parsePrincipal("script:acme-revenue-pulse", OWNER)).toEqual({
      kind: "script",
      name: "acme-revenue-pulse",
      email: OWNER,
    });
    expect(parsePrincipal("apikey:nightly-load", "ops@example.com")).toEqual({
      kind: "apikey",
      name: "nightly-load",
      email: "ops@example.com",
    });
    expect(parsePrincipal("a233eaf7-fd39-4e53-8086-b264c1f82d2a", OWNER).kind).toBe("user");
  });

  it("drops the synthetic address a key with no mailbox authenticates as", () => {
    expect(parsePrincipal("apikey:nightly-load", "nightly-load@apikey.local").email).toBeUndefined();
  });
});

describe("labelling a principal", () => {
  it("names a person by their address", () => {
    expect(formatUser("a233eaf7-fd39-4e53-8086-b264c1f82d2a", OWNER)).toBe(OWNER);
  });

  it("truncates the subject of a person the record carries no address for", () => {
    expect(formatUser("a233eaf7-fd39-4e53-8086-b264c1f82d2a")).toBe("a233eaf7…");
    expect(formatUser("someone")).toBe("someone");
  });

  it("names an automation by its kind and name, then whoever it acts for", () => {
    expect(formatUser("script:acme-revenue-pulse", OWNER)).toBe(
      `script: acme-revenue-pulse - ${OWNER}`,
    );
    expect(formatUser("apikey:nightly-load", "nightly-load@apikey.local")).toBe(
      "apikey: nightly-load",
    );
  });
});
