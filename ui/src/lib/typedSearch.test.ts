import { describe, it, expect } from "vitest";
import { searchTooShort } from "./typedSearch";

describe("searchTooShort", () => {
  it("waits for two letters or digits", () => {
    expect(searchTooShort("")).toBe(false);
    expect(searchTooShort("q")).toBe(true);
    expect(searchTooShort(' "q" ')).toBe(true);
    expect(searchTooShort(":*&|")).toBe(true);
    expect(searchTooShort("qu")).toBe(false);
    expect(searchTooShort("é1")).toBe(false);
  });
});
