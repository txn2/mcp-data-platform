import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { MOCK_ME as ME } from "@/mocks/data/accessPeople";
import { signIn } from "@/test/applicationHarness";
import { asked, show } from "./testSections";
import { knowledge } from "./knowledge";

beforeEach(() => signIn(ME, false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const at = new Date(Date.now() - 4 * 60_000).toISOString();
const row = (more: object) => ({ id: "k1", title: "How we count a sale", tags: ["sales", "rules"], from: "here", projects: [], updated_by: ME, updated_at: at, ...more });
const only = (...items: object[]) => http.get("*/knowledge-pages/list", () => HttpResponse.json({ items, total: items.length }));
const WRITTEN = "only=rows&f.from=here&f.from=project";

it("asks for what each setting says, and leaves built-in pages out until they are wanted", async () => {
  for (const [settings, query] of [
    [{}, `${WRITTEN}&sort=-updated&per_page=5`],
    [{ show: "mine", project: "p1", sort: "created", n: 3 }, `${WRITTEN}&f.changed_by=${ME}&f.project=p1&sort=-created&per_page=3`],
    [{ builtin: true, sort: "name" }, "only=rows&sort=title&per_page=5"],
  ] as const) {
    const sent = show("knowledge", knowledge, settings, only(row({})));
    await screen.findAllByRole("listitem");
    expect(asked(sent, "/knowledge-pages/list")).toEqual([query]);
    cleanup();
  }
});

it("lists no built-in page of the mock portal by default", async () => {
  show("knowledge", knowledge, { n: 20 });
  await screen.findAllByRole("listitem");
  expect(screen.queryByText("Built in")).toBeNull();
  cleanup();
  show("knowledge", knowledge, { n: 20, builtin: true, sort: "created" });
  expect((await screen.findAllByText("Built in")).length).toBeGreaterThan(0);
});

it("says the tag, who changed it and when, without an address for the portal", async () => {
  show("knowledge", knowledge, {}, only(
    row({}), row({ id: "k2", updated_by: "marcus.johnson@example.com", tags: [] }), row({ id: "k3", updated_by: "platform" }),
    row({ id: "k4", from: "builtin", updated_by: "" }), row({ id: "k5", from: "vendor:c1", vendor: "Vectorline", updated_by: "" })));
  expect(await screen.findByText("changed by Marcus Johnson")).toBeInTheDocument();
  const lines = screen.getAllByRole("listitem").map((r) => r.textContent!.replace("How we count a sale", "").replace("4 min ago", ""));
  expect(lines).toEqual(["sales · changed by you", "changed by Marcus Johnson", "sales · changed by the portal", "Built in", "Vectorline"]);
  expect(screen.getAllByRole("link")[0]).toHaveAttribute("href", expect.stringMatching(/\/knowledge\/pages\/k1$/));
});

it("says what belongs in it, or that the settings leave nothing", async () => {
  for (const [settings, says] of [[{}, "No knowledge pages yet."], [{ show: "mine" }, "No page matches these settings."], [{ project: "p1" }, "No page matches these settings."]] as const) {
    show("knowledge", knowledge, settings, only());
    expect(await screen.findByText(says)).toBeInTheDocument();
    cleanup();
  }
});
