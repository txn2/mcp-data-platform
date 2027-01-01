import { describe, expect, it } from "vitest";

import { canDraw, endingOf, fileKind, nameParts, numbered } from "./file";

describe("fileKind", () => {
  it("says what a file is in a word", () => {
    expect(fileKind("returns-policy.pdf").word).toBe("PDF");
    expect(fileKind("store-list.CSV")).toEqual({ picture: "table", word: "Table" });
    expect(fileKind("IMG_4012.heic")).toEqual({ picture: "picture", word: "Image" });
    expect(fileKind("Makefile").word).toBe("File");
  });

  it("knows a photo the browser cannot draw", () => {
    expect(canDraw("a.jpg")).toBe(true);
    expect(canDraw("a.heic")).toBe(false);
    expect(canDraw("a.pdf")).toBe(false);
  });

  it("goes by the type of a file where it has one", () => {
    expect(canDraw("Shelf plan", "image/png")).toBe(true);
    expect(canDraw("a.png", "text/html; charset=utf-8")).toBe(false);
    expect(canDraw("photo", "image/heic")).toBe(false);
    expect(canDraw("a.png", "application/octet-stream")).toBe(true);
  });
});

describe("nameParts", () => {
  it("keeps the ending of a long name whole", () => {
    expect(nameParts("quarterly-regional-sales-and-returns.xlsx")).toEqual(["quarterly-regional-sales-and-ret", "urns.xlsx"]);
  });
  it("leaves a short name, and one without an ending, in one piece", () => {
    expect(nameParts("short.csv")).toEqual(["short.csv", ""]);
    expect(nameParts("a-very-long-name-without-any-ending-at-all")[1]).toBe("");
  });
});

describe("numbered", () => {
  it("puts the number before the ending", () => {
    expect(numbered("img/photo.jpg", 2)).toBe("img/photo (2).jpg");
    expect(numbered("README", 3, (n) => `-${n}`)).toBe("README-3");
  });
  it("reads no ending from a dot in a folder", () => {
    expect(endingOf("v1.2/readme")).toBe("");
  });
});
