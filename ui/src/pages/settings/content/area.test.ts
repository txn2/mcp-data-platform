import { describe, expect, it } from "vitest";

import { boundsOf, closer, drawn, farther, idOf, NO_EDGES, sayDetail, WORLD } from "./area";

describe("the area of a region", () => {
  it("is an area only when the four edges enclose one", () => {
    expect(boundsOf(NO_EDGES)).toBeNull();
    expect(boundsOf({ west: 10, east: 5, south: 1, north: 2 })).toBeNull();
    expect(boundsOf({ west: -10.7, east: 0, south: 49.8, north: 60.9 })).toEqual({ min_lon: -10.7, max_lon: 0, min_lat: 49.8, max_lat: 60.9 });
    expect(boundsOf({ west: -10, east: 0, south: 49, north: 90 })).toBeNull();
  });

  it("can be drawn from any corner, and a press alone draws nothing", () => {
    const edges = { west: -20.1, east: 30, south: -10, north: 40.3 };
    expect(drawn({ east: -20.12, south: -40.28 }, { east: 30, south: 10 }, WORLD)).toEqual(edges);
    expect(drawn({ east: 30, south: 10 }, { east: -20.12, south: -40.28 }, WORLD)).toEqual(edges);
    expect(drawn({ east: 30, south: 10 }, { east: 30.5, south: 10.5 }, WORLD)).toBeNull();
  });

  it("stays on the map when it is drawn over its edge", () => {
    expect(drawn({ east: -200, south: -100 }, { east: 0, south: 0 }, WORLD)).toEqual({ west: -180, east: 0, south: 0, north: 85 });
  });

  it("is seen from closer and from farther away, and never leaves the world", () => {
    const area = { min_lon: -88.6, max_lon: -87.1, min_lat: 41.4, max_lat: 43.3 };
    const near = closer(WORLD, area);
    expect(near.width).toBe(12);
    expect(near.x).toBeLessThan(area.min_lon);
    expect(near.x + near.width).toBeGreaterThan(area.max_lon);
    expect(farther({ ...near, width: 200 })).toEqual(WORLD);
    expect(closer({ x: -180, y: -84, width: 360 }, null).width).toBe(180);
  });
});

it("makes the name of a file from what somebody typed", () => {
  expect(idOf("Sales area North ")).toBe("sales-area-north");
  expect(idOf("Zürich & Genève")).toBe("zurich-geneve");
  expect(idOf("?")).toBe("");
});

it("says a detail in words", () => {
  expect(sayDetail(1)).toBe("the world in one picture");
  expect(sayDetail(9)).toBe("main roads between cities");
  expect(sayDetail(15)).toBe("every street and building");
});
