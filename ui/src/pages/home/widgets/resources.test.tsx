import { cleanup, screen } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { MOCK_ME as ME } from "@/mocks/data/accessPeople";
import { signIn } from "@/test/applicationHarness";
import { asked, show } from "./testSections";
import { resources } from "./resources";

beforeEach(() => signIn(ME, false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const at = new Date(Date.now() - 4 * 60_000).toISOString();
const row = (more: object) => ({ id: "f1", name: "price-list.xlsx", library: "project:p1", library_name: "Harbor Street", path: "prices", group: "tables", size_bytes: 57_344, changed_by: ME, updated_at: at, ...more });
const only = (...items: object[]) => http.get("*/resources/list", () => HttpResponse.json({ items, total: items.length }));

it("asks for what each setting says, one row an upload in the order of time", async () => {
  for (const [settings, query] of [
    [{}, "group=uploads&sort=-changed&per_page=5"],
    [{ show: "mine", type: "tables", sort: "name", n: 3 }, "only=rows&library=mine&f.group=tables&sort=name&per_page=3"],
    [{ show: "shared", project: "p1", sort: "size" }, "only=rows&library=shared&f.project=p1&sort=-size&per_page=5"],
  ] as const) {
    const sent = show("resources", resources, settings, only(row({})));
    await screen.findAllByRole("listitem");
    expect(asked(sent, "/resources/list")).toEqual([query]);
    cleanup();
  }
});

it("reads the mock portal in every order", async () => {
  for (const sort of ["changed", "name", "size"]) {
    show("resources", resources, { sort, n: 3 });
    expect((await screen.findAllByRole("listitem")).length).toBeLessThanOrEqual(3);
    cleanup();
  }
});

it("says where each file is, its size and who changed it", async () => {
  show("resources", resources, {}, only(row({}), row({ id: "f2", name: "contacts.pdf", library: "shared", library_name: undefined, path: undefined, group: "documents", changed_by: "marcus.johnson@example.com" })));
  expect(await screen.findByText("Shared with you · 56 KB · Marcus Johnson")).toBeInTheDocument();
  expect(screen.getByText("Harbor Street · 56 KB · changed by you")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: /price-list/ })).toHaveAttribute("href", expect.stringMatching(/\/resources\/f1$/));
});

it("says an upload in one row that opens its folder", async () => {
  show("resources", resources, {}, only(row({ path: "store/photos", upload: { files: 42 } }), row({ id: "f2", library: "mine", library_name: undefined, path: undefined, upload: { files: 300 } })));
  const photos = await screen.findByRole("link", { name: /42 files in photos/ });
  expect(photos).toHaveTextContent("Harbor Street · changed by you");
  expect(photos).toHaveAttribute("href", expect.stringMatching(/\/resources\/lib\/project%3Ap1\/store\/photos$/));
  const top = screen.getByRole("link", { name: /300 files in My Resources/ });
  expect(top).toHaveAttribute("href", expect.stringMatching(/\/resources$/));
});

it("says what belongs in it, or that the settings leave nothing", async () => {
  for (const [settings, says] of [[{}, "No files yet. Upload one in Resources."], [{ show: "mine" }, "No file matches these settings."], [{ type: "tables" }, "No file matches these settings."], [{ project: "p1" }, "No file matches these settings."]] as const) {
    show("resources", resources, settings, only());
    expect(await screen.findByText(says)).toBeInTheDocument();
    cleanup();
  }
});
