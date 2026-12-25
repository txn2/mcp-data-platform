import { describe, expect, it } from "vitest";

import { linkEnd, openUntil, printedLine } from "./linkEnd";

const now = new Date(2026, 11, 22, 16, 10);
const at = (hours: number, minutes = 0) => new Date(2026, 11, 22, 16 + hours, 10 + minutes);

describe("when a link ends", () => {
  it("names the day, and the time on the last one", () => {
    expect(openUntil(new Date(2027, 0, 5), now)).toBe("Open until January 5");
    expect(openUntil(new Date(2028, 0, 5), now)).toBe("Open until January 5, 2028");
    expect(openUntil(at(3), now)).toBe("Open until 7:10 PM today");
  });

  it("warns in the last hour, and says when it is over", () => {
    expect(linkEnd(undefined, now)).toEqual({ over: false, line: "" });
    expect(linkEnd(at(2).toISOString(), now).minutes).toBeUndefined();
    expect(linkEnd(at(0, 40).toISOString(), now)).toMatchObject({ over: false, minutes: 40, at: "4:50 PM" });
    expect(linkEnd(new Date(now.getTime() + 5_000).toISOString(), now).minutes).toBe(1);
    expect(linkEnd(now.toISOString(), now)).toEqual({ over: true, line: "" });
  });

  it("says on paper where a page came from", () => {
    expect(printedLine("Priya Shah", new Date(2026, 11, 20), now)).toBe("Shared by Priya Shah. Changed December 20, 2026. Printed December 22, 2026, 4:10 PM.");
    expect(printedLine(undefined, new Date(2026, 11, 20), now)).toMatch(/^Changed December 20/);
  });
});
