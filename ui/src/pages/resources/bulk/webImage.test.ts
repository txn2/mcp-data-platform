import { expect, it } from "vitest";
import { extensionOf, typeFromName } from "./webImage";

it("reads an untyped picture by its extension", () => {
  expect(typeFromName("Logo.JPG")).toBe("image/jpeg");
  expect(typeFromName("mark.svg")).toBe("image/svg+xml");
  expect(typeFromName("logo.eps")).toBe("");
  expect(typeFromName("README")).toBe("");
  expect(extensionOf("a.tar.gz")).toBe("gz");
});
