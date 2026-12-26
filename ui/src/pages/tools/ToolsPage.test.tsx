import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { mockToolRows } from "@/mocks/data/toolStore";
import { problem, stale } from "@/mocks/handlers/answers";
import { signIn } from "@/test/applicationHarness";
import { ADMIN, openTools, press, where } from "./testTools";

beforeEach(() => signIn("sarah.chen@example.com", true));
afterEach(() => {
  cleanup();
  hushToast();
  localStorage.removeItem("mock-persona");
  vi.unstubAllGlobals();
});

const toast = () => useToastState.getState().shown;

it("lists the tools by the names people read, and opens one", async () => {
  openTools();
  await press("link", /About the platform/);
  expect(where()).toBe("/admin/tools/platform_info");
});

it("groups the tools by connection, and shows one group alone", async () => {
  openTools("/admin/tools?by=conn");
  expect(await screen.findByRole("heading", { name: /calendar/ })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "List" }));
  await waitFor(() => expect(where()).toBe("/admin/tools"));
});

it("asks before it hides tools, says they are not blocked, and brings them back", async () => {
  const sent = openTools("/admin/tools?q=trino_export");
  fireEvent.click(await screen.findByRole("checkbox", { name: /Export a query/ }));
  await press("button", "Hide…");
  const question = await screen.findByRole("dialog", { name: "Hide “Export a query” from assistants?" });
  expect(within(question).getByText("Hiding does not block it.")).toBeInTheDocument();
  fireEvent.click(within(question).getByRole("button", { name: "Hide" }));
  await waitFor(() => expect(toast()?.text).toBe("“Export a query” is hidden from assistants"));
  expect(sent.find((r) => r.path.endsWith("/tools/bulk"))?.body).toMatchObject({ action: "hide", ids: ["trino_export"] });
  toast()!.undo!();
  await waitFor(() => expect(mockToolRows(false).find((t) => t.name === "trino_export")?.hidden).toBeUndefined());
});

it("says that the configuration file decides, and that calls are not counted", async () => {
  localStorage.setItem("mock-persona", "no-database");
  openTools();
  expect(await screen.findByText(/Hidden tools are set in the configuration file of the server/)).toBeInTheDocument();
  expect(screen.getByText("Call counts are not available.")).toBeInTheDocument();
  expect(screen.queryByRole("checkbox")).toBeNull();
});

const RULES = "/admin/tools?rules=open";
const rulesSheet = () => screen.findByRole("dialog", { name: "Hidden tool rules" });

it("adds a rule after saying which tools it hides, and removes it again", async () => {
  const sent = openTools(RULES);
  const sheet = within(await rulesSheet());
  fireEvent.change(await sheet.findByLabelText(/Tool name or pattern/), { target: { value: "shop__*" } });
  expect(await sheet.findByText(/^Hides 2 tools: /)).toBeInTheDocument();
  fireEvent.click(sheet.getByRole("button", { name: "Add" }));
  fireEvent.click(sheet.getByRole("button", { name: "Save" }));
  await waitFor(() => expect(toast()?.text).toBe("The rules were saved"));
  const saved = JSON.parse((sent.find((r) => r.method === "PUT")!.body as { value: string }).value) as string[];
  expect(saved).toContain("shop__*");
  toast()!.undo!();
  await waitFor(() => expect(sent.filter((r) => r.method === "PUT")).toHaveLength(2));
});

it("keeps what was added when somebody else changed the rules meanwhile", async () => {
  openTools(RULES, http.put(`${ADMIN}/config/entries/:key`, ({ request }) => stale(request, "newer", "marcus.johnson@example.com")));
  const sheet = within(await rulesSheet());
  fireEvent.change(await sheet.findByLabelText(/Tool name or pattern/), { target: { value: "fetch" } });
  fireEvent.click(sheet.getByRole("button", { name: "Add" }));
  fireEvent.click(sheet.getByRole("button", { name: "Save" }));
  expect(await sheet.findByText("Another person also changed the rules.")).toBeInTheDocument();
  expect(sheet.getByRole("button", { name: "Remove fetch" })).toBeInTheDocument();
});

it("says why the rules were not saved", async () => {
  openTools(RULES, http.put(`${ADMIN}/config/entries/:key`, () => problem(500, "The database did not answer")));
  const sheet = within(await rulesSheet());
  fireEvent.click((await sheet.findAllByRole("button", { name: /^Remove / }))[0]!);
  fireEvent.click(sheet.getByRole("button", { name: "Save" }));
  expect(await sheet.findByText("The rules could not be saved.")).toBeInTheDocument();
});

it("only shows the rules of a configuration file", async () => {
  localStorage.setItem("mock-persona", "no-database");
  openTools(RULES);
  const sheet = within(await rulesSheet());
  expect(await sheet.findByText("Only these tools are visible")).toBeInTheDocument();
  expect(sheet.queryByRole("button", { name: "Save" })).toBeNull();
});
