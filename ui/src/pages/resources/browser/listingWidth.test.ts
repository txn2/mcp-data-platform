import { describe, expect, it } from "vitest";
import { COLUMN_WIDTH } from "@/components/attributes/ListedAttributes";
import { widthFor } from "./Listing";

// A fixed table gives its Name column what the others leave, which beside
// attribute columns was nothing at all (#3157).

describe("widthFor", () => {
  it("leaves a listing with no attributes its own width", () => {
    expect(widthFor(0, true, true)).toBeUndefined();
  });

  it.each([
    [1, false, false, 42],
    [1, true, true, 64],
    [3, true, false, 52],
  ])("leaves the name 180px beside %i columns (flat %s, admin %s)", (attributes, flat, admin, shares) => {
    const { minWidth } = widthFor(attributes, flat, admin)!;
    expect(minWidth * (1 - shares / 100) - attributes * COLUMN_WIDTH - 34).toBeGreaterThanOrEqual(179.9);
  });

  it("leaves the name its room beside the On sites column", () => {
    const { minWidth } = widthFor(1, false, false, true)!;
    expect(minWidth * (1 - 62 / 100) - COLUMN_WIDTH - 34).toBeGreaterThanOrEqual(179.9);
  });
});
