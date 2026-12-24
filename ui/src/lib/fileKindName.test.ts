import { describe, expect, it } from "vitest";
import { RUNTIME_PATH } from "./deck";
import { fileKindName } from "./fileKindName";

describe("fileKindName", () => {
  it.each([
    ["text/csv", "a.csv", "Table (CSV)"],
    ["text/tab-separated-values", "a.tsv", "Table (TSV)"],
    ["application/x-ndjson", "a.ndjson", "Records (NDJSON)"],
    ["application/sql", "a.sql", "Code (SQL)"],
    ["text/css", "a.css", "Code (CSS)"],
    ["application/yaml", "a.yaml", "Code (YAML)"],
    ["text/plain", "a.txt", "Plain text"],
    ["image/png", "a.png", "Picture"],
    ["image/svg+xml", "a.svg", "Drawing (SVG)"],
    ["application/zip", "a.zip", "ZIP archive"],
    ["application/octet-stream", "a.bin", "File"],
    ["", "", "File"],
  ])("calls %s %s", (contentType, fileName, name) => {
    expect(fileKindName({ contentType, fileName })).toBe(name);
  });

  it("tells slides from a web page by what is in it", () => {
    expect(fileKindName({ contentType: "text/html", content: "<h1>Sales</h1>" })).toBe("Web page");
    expect(fileKindName({ contentType: "text/html", content: `<script src="${RUNTIME_PATH}"></script>` })).toBe("Slides");
  });
});
