import { describe, expect, it } from "vitest";

import { readOwn, sayOwn, writeOwn } from "./webhookLevels";

describe("the own levels of one webhook source", () => {
  it("go back as they came, with what the page has no field for", () => {
    const rules = { unauthorized_percent: { warning: 20, critical: 40 }, refusal_minutes: 30, silent_after_minutes: 120 };
    const own = readOwn("orders", rules);
    expect(own).toMatchObject({ source: "orders", quiet: 7200, own: { unauthorized_percent: { warn: 20, critical: 40 } } });
    expect(writeOwn(own)).toEqual(rules);
    expect(writeOwn({ ...own, quiet: null })).not.toHaveProperty("silent_after_minutes");
  });

  it("keep a level that is turned off for this source alone", () => {
    const own = readOwn("orders", { ack_p99_ms: { warning: 0, critical: 0 } });
    expect(sayOwn(own)).toBe("Slow answers: off");
    expect(writeOwn(own)).toEqual({ ack_p99_ms: { warning: 0, critical: 0 } });
  });

  it("read as sentences", () => {
    expect(sayOwn(readOwn("orders", { unauthorized_percent: { warning: 20, critical: 40 }, silent_after_minutes: 120 }))).toBe("Told after 2 hours without an event. Refused as not signed in: warn at 20%, critical at 40%");
  });
});
