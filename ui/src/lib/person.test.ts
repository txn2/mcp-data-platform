import { describe, expect, it } from "vitest";

import { isUnconfirmed, sayAddress, sayPerson } from "./person";

const MADE = "dana.example.com-1f2e3d@unverified.local";

describe("somebody whose address is not confirmed", () => {
  it("is named, and never by the address the platform made", () => {
    expect(sayPerson("Dana Reyes", MADE)).toBe("Dana Reyes (address not confirmed)");
    expect(sayPerson("Dana Reyes (address not confirmed)", MADE)).toBe("Dana Reyes (address not confirmed)");
    expect(sayPerson("", MADE)).toBe("Somebody (address not confirmed)");
    expect(sayAddress(MADE)).toBe("Address not confirmed");
  });

  it("leaves everybody else as they are", () => {
    expect(sayPerson("Dana Reyes", "dana@example.com")).toBe("Dana Reyes");
    expect(sayPerson("", "dana@example.com")).toBe("dana@example.com");
    expect(sayAddress("dana@example.com")).toBe("dana@example.com");
    expect(isUnconfirmed(undefined)).toBe(false);
  });
});
