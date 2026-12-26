import { afterEach, describe, expect, it } from "vitest";

import type { ApplicationDetail, Part } from "@/api/applications/types";
import { detailOf, findApp, resetMockApps } from "@/mocks/data/apps";
import { pathOf, rowsOf, shownOf } from "./partRows";

afterEach(resetMockApps);
const shop = (): ApplicationDetail => structuredClone(detailOf(findApp("shop")!));
const part = (more: Partial<Part>): Part => ({ kind: "script", id: "s1", name: "Save an order", state: "ok", latest_version: 1, ...more }) as Part;
const only = (more: Partial<Part>, detail = shop()) => rowsOf({ ...detail, parts: [part(more)] })[0]!;

describe("a part of an application", () => {
  it("never shows an identifier for one that is gone or closed", () => {
    expect(only({ state: "deleted", name: "" })).toMatchObject({ name: "An automation that was deleted", under: "Somebody deleted this part. Remove it from the application." });
    expect(only({ state: "closed", kind: "site", id: "secret-web/dev" })).toMatchObject({ name: "A site that you cannot open", under: "Ask its owner for access." });
  });

  it("is paused when each of its schedules is off", () => {
    const schedule = (enabled: boolean) => ({ cron_spec: "0 7 * * 1", timezone: "UTC", enabled });
    expect(only({ schedules: [schedule(false)] } as never).paused).toBe(true);
    expect(only({ schedules: [schedule(false), schedule(true)] } as never).paused).toBe(false);
    expect(only({ schedules: [] }).paused).toBe(false);
  });

  it("names an environment that its site calls and the application lacks", () => {
    expect(only({ kind: "site", id: "shop-web/preview" }).missing).toBe("preview");
    expect(only({ kind: "site", id: "shop-web/dev" }).missing).toBeUndefined();
  });

  it("says when a site does not work with the interface version", () => {
    const detail = shop();
    detail.application.contract_version = 4;
    detail.site_parts = [{ part_id: "shop-web/dev", release_mode: "linked", serves: 1, step: 1, contract: ">=2 <4", compatible: false }];
    expect(only({ kind: "site", id: "shop-web/dev" }, detail).under).toBe("Uses dev. The site works with interface version 2 to 3, and the application has 4");
  });
});

describe("the list of parts", () => {
  const all = { text: "", kind: "all", changed: false } as const;
  it("narrows by text, kind and what is not released", () => {
    const rows = rowsOf(shop());
    const [first] = rows;
    expect(shownOf(rows, all)).toHaveLength(rows.length);
    expect(shownOf(rows, { ...all, text: ` ${first!.name.toUpperCase()} ` }).map((r) => r.name)).toContain(first!.name);
    expect(shownOf(rows, { ...all, kind: "site" }).every((r) => r.part.kind === "site")).toBe(true);
    const changed = shownOf(rows, { ...all, changed: true });
    expect(changed.length).toBeGreaterThan(0);
    expect(changed.length).toBeLessThan(rows.length);
    expect(changed.every((r) => r.change)).toBe(true);
  });
});

it("opens only what the reader can see", () => {
  expect(pathOf(part({ kind: "site", id: "shop-web/dev" }), "", false)).toBe("/sites/shop-web");
  expect(pathOf(part({ kind: "source", id: "a b" }), "", false)).toBe("");
  expect(pathOf(part({ kind: "source", id: "a b" }), "", true)).toBe("/admin/webhooks/a%20b");
  expect(pathOf(part({ kind: "schema" }), "acme-shop", true)).toBe("/admin/connections/appdb/acme-shop/migrations");
  expect(pathOf(part({ state: "deleted" }), "", true)).toBe("");
});
