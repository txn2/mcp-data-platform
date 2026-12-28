import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ME } from "@/mocks/data/assetStore";
import { signIn } from "@/test/applicationHarness";
import { asked, settingsOf, show } from "./testSections";
import { assets } from "./assets";

beforeEach(() => signIn(ME, false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const at = new Date(Date.now() - 4 * 60_000).toISOString();
const row = (more: object) => ({ id: "a1", name: "Weekly sales", owner_email: ME, mine: true, content_type: "text/html", status: { value: "published" }, opens: 12, updated_at: at, ...more });
const only = (...items: object[]) => http.get("*/assets/list", () => HttpResponse.json({ items, total: items.length }));
const LEE = "marcus.johnson@example.com";

it("asks for what each setting says", async () => {
  for (const [settings, query] of [
    [{}, "only=rows&f.scope=mine&sort=-updated&per_page=5"],
    [{ show: "all", status: "draft", sort: "created", n: 3 }, "only=rows&f.status=draft&sort=-created&per_page=3"],
    [{ show: "shared", project: "p1", sort: "name" }, "only=rows&f.scope=shared&f.project=p1&sort=name&per_page=5"],
    [{ sort: "opens" }, "only=rows&f.scope=mine&sort=-opens&per_page=5"],
    [{ show: "all", sort: "opens" }, "only=rows&sort=-updated&per_page=5"],
  ] as const) {
    const sent = show("assets", assets, settings, only(row({})));
    await screen.findAllByRole("listitem");
    expect(asked(sent, "/assets/list")).toEqual([query]);
    cleanup();
  }
});

it("offers the order by opens only for the reader's own assets", () => {
  const offers = (more: object, choice?: string) => assets.offers!("sort", choice, settingsOf("assets", more as never), undefined);
  expect([offers({}, "opens"), offers({ show: "shared" }, "opens"), offers({ show: "all" }, "opens"), offers({ show: "all" }, "name"), offers({ show: "all" })]).toEqual([true, false, false, true, true]);
});

it("says whose each is, and a status that is not the usual one", async () => {
  show("assets", assets, { show: "all", sort: "opens" }, only(row({}), row({ id: "a2", name: "Plan", mine: false, owner_email: LEE, status: { value: "deprecated" }, opens: undefined }), row({ id: "a3", name: "New", status: { value: "draft" } }), row({ id: "a4", name: "Plain", status: undefined })));
  const [own, given, draft, plain] = await screen.findAllByRole("listitem");
  expect(own).toHaveTextContent("Weekly salesYours4 min ago");
  expect(await screen.findByText("Marcus Johnson · Outdated")).toBeInTheDocument();
  expect(given).toHaveTextContent("Plan");
  expect(draft).toHaveTextContent("Yours · Draft");
  expect(plain).toHaveTextContent("PlainYours4 min ago");
});

it("says how often it was opened in that order", async () => {
  show("assets", assets, { sort: "opens" }, only(row({}), row({ id: "a2", opens: 1 }), row({ id: "a3", opens: undefined })));
  const rows = await screen.findAllByRole("listitem");
  expect(rows.map((r) => r.querySelector("a")!.textContent)).toEqual(["Weekly salesYours · opened 12 times4 min ago", "Weekly salesYours · opened 1 time4 min ago", "Weekly salesYours · opened 0 times4 min ago"]);
});

it("asks for the pictures of the listed assets alone, and draws a sign for one without", async () => {
  const sent = show("assets", assets, { look: "pics" }, only(row({ thumbnail_s3_key: "k", thumbnail_version: 1, current_version: 1 }), row({ id: "a2", name: "Plain" })));
  const link = await screen.findByRole("link", { name: /Plain/ });
  expect(link).toHaveTextContent("Yours · 4 min ago");
  expect(link.querySelector("svg")).not.toBeNull();
  expect(screen.getAllByRole("listitem")).toHaveLength(2);
  const pictures = [...document.querySelectorAll("img")].map((i) => i.getAttribute("src") ?? "").concat(sent.map((s) => s.path)).filter((p) => p.includes("thumbnail"));
  expect(pictures.length).toBeGreaterThan(0);
  expect(pictures.filter((p) => !p.includes("/a1/"))).toEqual([]);
});

it("says what belongs in it, or that the settings leave nothing", async () => {
  for (const [settings, says] of [[{}, /^You have no assets yet/], [{ show: "all" }, "No asset matches these settings."], [{ status: "draft" }, "No asset matches these settings."], [{ project: "p1" }, "No asset matches these settings."]] as const) {
    show("assets", assets, settings, only());
    expect(await screen.findByText(says)).toBeInTheDocument();
    cleanup();
  }
});
