import { describe, expect, it } from "vitest";
import { canZoom, fitScale, nextZoom, startScale, svgSize } from "./fileZoom";

const svg = (attrs: string) => new DOMParser().parseFromString(`<svg xmlns="http://www.w3.org/2000/svg" ${attrs}/>`, "image/svg+xml").documentElement;

describe("fileZoom", () => {
  it("goes to the next step from a size between two", () => {
    expect(nextZoom(0.68, 1)).toBe(0.75);
    expect(nextZoom(0.68, -1)).toBe(0.5);
    expect(nextZoom(1, 1)).toBe(1.5);
  });

  it("stops at both ends", () => {
    expect(canZoom(8, 1)).toBe(false);
    expect(canZoom(0.25, -1)).toBe(false);
    expect(nextZoom(8, 1)).toBe(8);
    // Fitted smaller than the smallest step, it can still be made larger, never smaller.
    expect(nextZoom(0.1, 1)).toBe(0.25);
  });

  it("fits without making a small picture larger", () => {
    expect(fitScale({ width: 1200, height: 800 }, { width: 600, height: 600 })).toBe(0.5);
    expect(fitScale({ width: 20, height: 20 }, { width: 600, height: 600 })).toBe(1);
    expect(fitScale({ width: 20, height: 20 }, { width: 0, height: 0 })).toBe(1);
  });

  it("starts a very wide diagram where its words can be read", () => {
    expect(startScale(0.3)).toBe(0.75);
    expect(startScale(0.8)).toBeNull();
  });

  it("reads a drawing's own size, in points too, or its view box", () => {
    expect(svgSize(svg('width="72pt" height="36pt"'))).toEqual({ width: 96, height: 48 });
    expect(svgSize(svg('width="100%" viewBox="0 0 300 150"'))).toEqual({ width: 300, height: 150 });
    expect(svgSize(svg(""))).toBeNull();
  });
});
