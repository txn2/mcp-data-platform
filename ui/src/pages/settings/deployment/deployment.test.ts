import { describe, expect, it } from "vitest";

import type { Integration, IntegrationItem } from "@/api/admin/hooks/integrations";
import { addressProblem as refusedProblem, sayAddresses } from "./refused";
import { addressesFound, sayEvery, sayFor, sayStates, standingOf } from "./routing";
import { PLAN, addressProblem, risksOf, tidyAddress } from "./scanner";

describe("the file scanner", () => {
  const was = PLAN.read({ enabled: true, address: "clamd:3310", timeout_seconds: 15, max_bytes: 100 });

  it("reads what people paste as a name and a port", () => {
    expect(tidyAddress("tcp://clamd")).toBe("clamd:3310");
    expect(addressProblem("clamd:99999")).not.toBe("");
    expect(addressProblem("[::1]:3310")).toBe("");
    expect(PLAN.write({ ...was, address: " clamd ", max_bytes: null }, was)).toMatchObject({ address: "clamd:3310", max_bytes: 100 });
  });

  it("asks before files go unchecked or are all refused", () => {
    expect(risksOf(was, { ...was, enabled: false }, 1, undefined)[0]?.text).toContain("This affects 1 form or automation");
    expect(risksOf(was, { ...was, address: "other:3310" }, 0, "other:3310").map((r) => r.act)).toEqual(["Save anyway"]);
    expect(risksOf(was, was, 3, undefined)).toEqual([]);
  });
});

describe("site routing", () => {
  const item = (key: string, status: IntegrationItem["status"], entry: object = { site: "shop", kind: "site_address" }) => ({ key, status, entry }) as IntegrationItem;
  const items = [item("b.example.com", "ready"), item("a.example.com", "ready"), item("z.example.com", "failed"), item("w.example.com", "pending")];

  it("lists the addresses with a problem first", () => {
    expect(addressesFound(items, "", false).map((i) => i.key[0])).toEqual(["z", "w", "a", "b"]);
    expect(addressesFound(items, "", true)).toHaveLength(1);
    expect(addressesFound(items, "shop", false)).toHaveLength(4);
    expect(sayStates(items)).toBe("2 ready, 1 waiting, 1 failed");
    const late = { ...item("y.example.com", "pending"), pending_since: "2026-12-01T09:00:00Z", overdue: true };
    expect(addressesFound([...items, late], "", false).map((i) => i.key[0])).toEqual(["y", "z", "w", "a", "b"]);
  });

  it("says what an address belongs to", () => {
    expect(sayFor(item("x", "ready", { application: "visits" }))).toBe("Application visits");
    expect(sayFor(item("x", "ready", { site: "shop", environment: "prod", kind: "domain", redirects_to: "www.example.com" }))).toBe("Site shop, environment prod, redirects to www.example.com");
    expect(sayEvery(900)).toBe("every 15 minutes");
    expect(sayEvery(3600)).toBe("every hour");
  });

  it("says how the automation is doing", () => {
    const of = (binding: object | undefined, running_version = 3) => standingOf({ operation: "site_routing", label: "", items: [], running_version, binding } as unknown as Integration);
    expect(of(undefined)).toBe("none");
    expect(of({}, 0)).toBe("cannot");
    expect(of({})).toBe("new");
    expect(of({ current_run_id: "r" })).toBe("running");
    expect(of({ last_status: "failed" })).toBe("failed");
    expect(of({ last_status: "succeeded" })).toBe("works");
  });
});

describe("refused addresses", () => {
  it("counts a range, and asks for one address", () => {
    expect(sayAddresses(1)).toBe("1 address");
    expect(sayAddresses(2 ** 80)).toBe("more than 1 billion addresses");
    expect(refusedProblem("10.0.0.0/8")).toContain("not a range");
    expect(refusedProblem("https://www.example.com/a/24")).toBe("");
  });
});
