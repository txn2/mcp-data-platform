import { afterEach, describe, it, expect, vi } from "vitest";
import { attachmentName, bundleNames, fetchApplications } from "./applications";

describe("application helpers", () => {
  it("lists every name a bundle refers to, sorted and once", () => {
    expect(
      bundleNames({
        names: {
          connections: ["orders", "acme-shop"],
          secrets: ["stripe-key"],
          sources: ["orders"],
          bot_checks: [],
        },
      }),
    ).toEqual(["acme-shop", "orders", "stripe-key"]);
  });

  it("reads a bundle with no names as none", () => {
    expect(bundleNames({})).toEqual([]);
  });

  it("reads the filename an attachment names", () => {
    expect(attachmentName('attachment; filename="shop-release-3.json"')).toBe("shop-release-3.json");
    expect(attachmentName("attachment; filename=shop.json")).toBe("shop.json");
    expect(attachmentName(null)).toBeUndefined();
  });
});

describe("fetchApplications", () => {
  afterEach(() => vi.unstubAllGlobals());

  // serve answers the list a page at a time from names, as the route does, and
  // records what was asked.
  function serve(names: string[]) {
    const asked: string[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string) => {
        const q = new URL(input, window.location.origin).searchParams;
        asked.push(q.toString());
        const offset = Number(q.get("offset"));
        const page = names.slice(offset, offset + Number(q.get("limit")));
        return new Response(JSON.stringify({ applications: page.map((n) => ({ id: n, name: n })), total: names.length }), { status: 200 });
      }),
    );
    return asked;
  }

  it("reads every page, in order, so a filter covers them all", async () => {
    const names = Array.from({ length: 230 }, (_, i) => `app-${String(i).padStart(3, "0")}`);
    const asked = serve(names);
    const got = await fetchApplications();
    expect(got.applications.map((a) => a.name)).toEqual(names);
    expect(got.total).toBe(230);
    expect(asked).toEqual(["limit=100&offset=0", "limit=100&offset=100", "limit=100&offset=200"]);
  });

  it("asks once when the first page holds them all", async () => {
    const asked = serve(["shop"]);
    expect((await fetchApplications()).applications).toHaveLength(1);
    expect(asked).toHaveLength(1);
  });

  it("keeps an application once when one made between two pages shifts it onto both", async () => {
    const names = Array.from({ length: 101 }, (_, i) => `app-${String(i).padStart(3, "0")}`);
    names[100] = names[99]!;
    serve(names);
    expect((await fetchApplications()).applications).toHaveLength(100);
  });
});
