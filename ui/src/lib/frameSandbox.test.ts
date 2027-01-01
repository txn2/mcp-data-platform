import { describe, expect, it } from "vitest";

// A frame that runs people's scripts at the portal's origin could use the
// reader's session, and in Plexara Desktop what the app gives the page (#3720).
const sources = import.meta.glob(["/src/**/*.{ts,tsx}", "!/src/**/*.test.{ts,tsx}"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;

/** The value of each sandbox a file writes down, comments left out. */
const sandboxes = (text: string) =>
  [...text.matchAll(/(?:sandbox=\{?|"sandbox",\s*|SANDBOX\s*=\s*)["'`]([^"'`]*)["'`]/g)].map((m) => m[1]!);

const files = (is: (sandbox: string) => boolean) => Object.keys(sources).filter((file) => sandboxes(sources[file]!).some(is)).sort();
const shares = (sandbox: string) => sandbox.includes("allow-same-origin");

describe("a frame with people's content", () => {
  it("runs scripts at the page's origin only in the page a tile is drawn from", () => {
    expect(files((s) => shares(s) && s.includes("allow-scripts"))).toEqual(["/src/components/thumbnail/Tile.tsx"]);
    // The renderer opens that page at a host of its own, and signs in to nothing.
    const using = Object.keys(sources).filter((file) => /from "[^"]*components\/thumbnail\/Tile"/.test(sources[file]!));
    expect(using).toEqual(["/src/tile-entry.tsx"]);
    expect(Object.keys(sources).filter((file) => /["'][^"']*tile-entry["']/.test(sources[file]!))).toEqual([]);
  });

  it("shares the origin without scripts only where the portal reads a page's text", () => {
    expect(files((s) => shares(s) && !s.includes("allow-scripts"))).toEqual(["/src/lib/htmlRenderCheck.ts"]);
  });

  it("is found by this test", () => {
    expect(files((s) => !shares(s))).toEqual(expect.arrayContaining(["/src/components/renderers/assetFrame.ts", "/src/pages/sites/file/FilePreview.tsx"]));
    expect((Object.values(sources).join("\n").match(/<iframe\b/g) ?? []).length).toBeGreaterThan(2);
  });
});
