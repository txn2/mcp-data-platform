import { describe, expect, it } from "vitest";
import { retryRead } from "./retryRead";

describe("retryRead", () => {
  it.each([400, 401, 403, 404, 410])("takes %i as the answer", (status) => {
    expect(retryRead(0, { status })).toBe(false);
  });

  it.each([{ status: 500 }, { status: 429 }, new TypeError("Failed to fetch"), null])("asks once more after %o", (error) => {
    expect(retryRead(0, error)).toBe(true);
    expect(retryRead(1, error)).toBe(false);
  });
});
