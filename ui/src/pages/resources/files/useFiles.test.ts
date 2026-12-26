import { expect, it } from "vitest";

import { partOf } from "./useFiles";

it("shows all folders before the first files where there are few", () => {
  expect(partOf(3, 1)).toEqual({ folders: [0, 3], files: { page: 1, skip: 0, most: 50 } });
  expect(partOf(3, 2)).toEqual({ folders: [0, 0], files: { page: 2, skip: 0, most: 50 } });
});

it("gives thousands of folders pages of their own", () => {
  expect(partOf(5000, 1).folders).toEqual([0, 50]);
  expect(partOf(5000, 100).folders).toEqual([4950, 5000]);
  expect(partOf(5000, 101)).toEqual({ folders: [5000, 5000], files: { page: 1, skip: 0, most: 50 } });
});

it("shows each file once where the folders end within a page", () => {
  const files = Array.from({ length: 130 }, (_, i) => i);
  const seen = [5, 6, 7, 8].flatMap((page) => {
    const { files: { page: at, skip, most } } = partOf(230, page);
    return files.slice((at - 1) * 50, (at + 1) * 50).slice(skip, skip + most);
  });
  expect(seen).toEqual(files);
});
