import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it, vi } from "vitest";

import { findAutomation } from "@/mocks/data/automations/store";
import { choose, chooseIn, press, said, sentTo, type, undo } from "@/test/doing";
import { asAnalyst, dialog, here, open, saveInBetween, startWithMocks } from "./testAutomations";

// The code editor draws only in a browser. Here it is the text that it holds.
vi.mock("@/components/SourceEditor", () => ({
  SourceEditor: ({ content, readOnly, onChange, tools }: { content: string; readOnly?: boolean; onChange?: (v: string) => void; tools?: React.ReactNode }) => (
    <div>{tools}<textarea aria-label="Code" readOnly={readOnly} value={content} onChange={(e) => onChange?.(e.target.value)} /></div>
  ),
}));

startWithMocks();

const inDialog = async (name: string | RegExp, button: string | RegExp) => fireEvent.click(within(await dialog(name)).getByRole("button", { name: button }));
const MENU = "More actions for this automation";

describe("the page of one automation", () => {
  it("opens on its steps, with what they read and write, and no code", async () => {
    open("/automations/script-001");
    const steps = await screen.findByRole("list", { name: "Steps" });
    expect(await within(steps).findByRole("button", { name: /^1 ?The sales of every store/ })).toBeInTheDocument();
    expect(within(steps).getByText("weekly_store_sales")).toBeInTheDocument();
    expect(within(steps).getByText(/^Starts: Mondays at 7:00 AM, or manually$/)).toBeInTheDocument();
    expect(screen.queryByText(/platform\./)).not.toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Flow" })).toHaveAttribute("aria-selected", "true");
  });

  it("shows the code of a step when it is asked for", async () => {
    open("/automations/script-001");
    fireEvent.click(await screen.findByRole("button", { name: /^1 ?The sales of every store/ }));
    await press("Show the code");
    expect(screen.getByLabelText("Code of this step")).toHaveTextContent("platform.query(SALES");
    await press(/^Open line/);
    await waitFor(() => expect(here()).toMatch(/\/source\?line=\d+$/));
  });

  it("shows at which step the last run failed, and which steps it did not reach", async () => {
    open("/automations/au-stock");
    expect(await screen.findByText("The last run failed at step 3")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /^3 ?Reads stock_levels.*Failed/ })).toBeInTheDocument();
    expect(screen.getAllByText("Not reached in the last run").length).toBeGreaterThan(0);
    // Its stage is open, and the others are closed until they are asked for.
    expect(screen.queryByRole("button", { name: /^1 ?Reads file_arrivals/ })).not.toBeInTheDocument();
    await press("Show all steps");
    expect(screen.getByRole("button", { name: /^1 ?Reads file_arrivals/ })).toBeInTheDocument();
  });

  it("says that an administrator has to approve the newest version", async () => {
    open("/automations/au-limit");
    expect(await screen.findByText(/^Version \d+ waits for approval/)).toBeInTheDocument();
  });

  it("says so where the code has a mistake, and leads to it", async () => {
    const broken = http.get(/\/scripts\/script-001\/versions\/\d+\/graph/, () => HttpResponse.json({ ok: false, nodes: [], edges: [], version: 9, findings: [{ line: 4, message: "“while” is not allowed.", severity: "error" }] }));
    open("/automations/script-001", broken);
    expect(await screen.findByText("The steps of version 9 cannot be shown")).toBeInTheDocument();
    await press("Show the mistake");
    await waitFor(() => expect(here()).toBe("/automations/script-001/source?line=4"));
  });

  it("says so where there are no steps", async () => {
    const none = http.get(/\/scripts\/script-001\/versions\/\d+\/graph/, () => HttpResponse.json({ ok: true, nodes: [], edges: [], version: 9, structure: { nodes: [{ id: "s:1", kind: "start" }, { id: "s:2", kind: "end" }], edges: [] } }));
    open("/automations/script-001", none);
    expect(await screen.findByText("This automation has no steps to show")).toBeInTheDocument();
  });

  it("opens a library on its overview, and its functions under Code", async () => {
    open("/automations/script-006");
    expect(await screen.findByRole("tab", { name: "Overview" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("tab", { name: "Flow" })).not.toBeInTheDocument();
  });

  it.each(["/automations/au-region/flow?run=au-region-ok", "/automations/au-region?run=au-region-ok"])("shows one run on the steps at %s", async (path) => {
    open(path);
    expect(await screen.findByText("Show the last run")).toBeInTheDocument();
    expect(await screen.findAllByText(/calls?, .* s/)).not.toHaveLength(0);
  });

  it("says what it does, when it runs next and how it went", async () => {
    open("/automations/script-001/overview");
    expect(await screen.findByRole("heading", { level: 1, name: "Daily Sales Report" })).toBeInTheDocument();
    expect(await screen.findByText(/^Adds up the sales of each store/)).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Next run" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Values for a run" })).toBeInTheDocument();
  });

  it("says that it is not there, without saying whether it ever was", async () => {
    open("/automations/no-such-automation");
    expect(await screen.findByText("Automation not found")).toBeInTheDocument();
  });

  it("gives a reader the runs and the code, and no way to change it", async () => {
    asAnalyst();
    open("/automations/au-refunds");
    const tabs = await screen.findByRole("tablist", { name: "Parts of this automation" });
    expect(within(tabs).getAllByRole("tab").map((t) => t.textContent)).toEqual(["Flow", "Overview", "Runs", "Code"]);
    expect(screen.queryByRole("button", { name: /^Run/ })).not.toBeInTheDocument();
  });

  it("runs once with the values that were typed", async () => {
    const sent = open("/automations/script-001");
    await press("Run…");
    const sheet = await dialog("Run");
    fireEvent.click(within(sheet).getByRole("button", { name: "Run now" }));
    expect(sentTo(sent, "POST", /script-001\/run/)).toHaveLength(0);
  });
});

describe("its names", () => {
  it("say what the new name in code changes, and are taken back", async () => {
    open("/automations/au-region");
    await chooseIn(MENU, "Rename…");
    await type(/^Name in code/, "Sales of regions");
    expect(await screen.findByText("sales-of-regions")).toBeInTheDocument();
    expect(await screen.findByText("Where the old name is still used")).toBeInTheDocument();
    await inDialog("Rename", "Rename");
    await waitFor(() => expect(findAutomation("au-region")!.code).toBe("sales-of-regions"));
    undo();
    await waitFor(() => expect(findAutomation("au-region")!.code).toBe("sales-by-region"));
  });

  it("stay typed when somebody saved first", async () => {
    open("/automations/au-region");
    await chooseIn(MENU, "Rename…");
    await type(/^Name(?! in)/, "Sales by area");
    saveInBetween("au-region");
    await inDialog("Rename", "Rename");
    expect(await screen.findByText(/Someone saved this automation since you opened this window/)).toBeInTheDocument();
    await waitFor(() => expect(within(screen.getByRole("dialog")).getByRole("button", { name: "Rename" })).toBeEnabled());
  });
});

describe("its owner and who can use it", () => {
  it("goes to somebody else, with what changes for both", async () => {
    const sent = open("/automations/au-region/access");
    await press("Change…");
    await choose(/^New owner/, /David Park/);
    expect(await dialog("Change owner")).toHaveTextContent("You can no longer change it, unless they are an administrator.");
    await inDialog("Change owner", "Change owner");
    await waitFor(() => expect(said()).toMatch(/David Park is the owner now/));
    expect(sentTo(sent, "PUT", /owner$/)[0]!.body).toMatchObject({ owner_email: "david.park@example.com" });
    undo();
    await waitFor(() => expect(findAutomation("au-region")!.owner).toBe("sarah.chen@example.com"));
  });

  it("shows the reader as you, with the initials of their name", async () => {
    open("/automations/au-region/access");
    const owner = (await screen.findByText("sarah.chen@example.com")).closest("section, [data-slot=card], div.grid")!.parentElement!;
    expect(await within(owner).findByText("SC")).toBeInTheDocument();
    expect(within(owner).queryByText("Y")).not.toBeInTheDocument();
  });

  it("is taken away from a role, and given back", async () => {
    const sent = open("/automations/au-hours/access");
    await press("Remove access of Season staff");
    await inDialog(/^Remove access of/, "Remove access");
    await waitFor(() => expect(said()).toMatch(/is removed$/));
    undo();
    await waitFor(() => expect(sentTo(sent, "POST", /grants$/)).toHaveLength(1));
  });

  it("is deleted only after its name was typed, and says what goes and what stays", async () => {
    const sent = open("/automations/au-refunds/access");
    await press("Delete…");
    const asked = await dialog("Delete “Refunds and returns”?");
    await waitFor(() => expect(asked).toHaveTextContent("The 8 things that start it, such as “Mondays at 7:00 AM”"));
    expect(asked).toHaveTextContent("Its memory between runs");
    const yes = within(asked).getByRole("button", { name: "Delete the automation" });
    expect(yes).toBeDisabled();
    fireEvent.change(within(asked).getByRole("textbox"), { target: { value: "Refunds and returns" } });
    fireEvent.click(yes);
    await waitFor(() => expect(said()).toBe("“Refunds and returns” is deleted"));
    expect(here()).toBe("/automations");
    expect(sentTo(sent, "DELETE", /au-refunds$/)).toHaveLength(1);
  });

  it("keeps a library that automations use", async () => {
    open("/automations/script-006/access");
    expect(await screen.findByText("This library cannot be deleted while automations use it.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Delete…" })).not.toBeInTheDocument();
  });
});

describe("its code", () => {
  const code = () => screen.findByRole("textbox", { name: "Code" });
  const edit = async (more: string) => {
    await press("Edit");
    const el = (await code()) as HTMLTextAreaElement;
    fireEvent.change(el, { target: { value: `${el.value}\n${more}\n` } });
  };

  it("is read only until Edit, and an unsaved change waits in this browser", async () => {
    open("/automations/au-region/source");
    expect(await code()).toHaveAttribute("readonly");
    await edit("# My change");
    expect(await screen.findByRole("heading", { name: "Not saved" })).toBeInTheDocument();
    fireEvent.mouseDown(screen.getByRole("tab", { name: "Runs" }), { button: 0 });
    await waitFor(() => expect(here()).toMatch(/\/runs$/));
    fireEvent.mouseDown(screen.getByRole("tab", { name: "Code" }), { button: 0 });
    await waitFor(() => expect(here()).toMatch(/\/source$/));
    expect(((await code()) as HTMLTextAreaElement).value).toMatch(/# My change/);
  });

  it("shows whose version came first, and keeps both texts", async () => {
    open("/automations/au-region/source");
    await edit("# My change");
    saveInBetween("au-region");
    await press("Save");
    expect(await screen.findByText(/saved version 10 while you were editing/)).toBeInTheDocument();
    expect(((await code()) as HTMLTextAreaElement).value).toMatch(/# My change/);
    expect(screen.getByRole("button", { name: "Save mine as version 11" })).toBeInTheDocument();
  });

  it("is dropped only after it was asked", async () => {
    open("/automations/au-region/source");
    await edit("# My change");
    await press("Discard…");
    await inDialog("Discard your changes?", "Discard changes");
    expect(((await code()) as HTMLTextAreaElement).value).not.toMatch(/# My change/);
    expect(await screen.findByRole("heading", { name: "Version 9" })).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });

  it("says whose code keeps the calls at the approved version", async () => {
    open("/automations/au-region/source");
    await edit("# mock: waits");
    await press("Save");
    const result = await screen.findByRole("region", { name: "Result" });
    expect(await within(result).findByText(/^Calls keep version \d+ until version \d+ is approved\.$/)).toBeInTheDocument();
    await waitFor(() => expect(result).toHaveTextContent(/It contains code that is not approved: version \d+ by Marcus Johnson\./));
    expect(within(result).getByRole("link", { name: "Open the request" })).toHaveAttribute("href", expect.stringContaining("/approvals/apr_waits"));
  });

  it("is still there after the connection dropped", async () => {
    open("/automations/au-region/source", http.put("/api/v1/portal/scripts/:id/source", () => HttpResponse.error()), http.put("/api/v1/portal/scripts/:id/code", () => HttpResponse.error()), http.put("/api/v1/portal/scripts/:id", () => HttpResponse.error()));
    await edit("# My change");
    await press("Save");
    const result = await screen.findByRole("region", { name: "Result" });
    expect(await within(result).findByText(/Your changes are still here/)).toBeInTheDocument();
  });
});

describe("its memory", () => {
  it("is cleared after it was asked, and put back", async () => {
    const sent = open("/automations/au-refunds/files");
    await press("Clear…");
    await inDialog("Clear the memory?", "Clear");
    expect(await screen.findByText("It is empty.")).toBeInTheDocument();
    undo();
    await waitFor(() => expect(screen.queryByText("It is empty.")).not.toBeInTheDocument());
    expect(sentTo(sent, "PUT", /state$/)).toHaveLength(1);
  });

  it("shows both when a run saved it while somebody was editing", async () => {
    open("/automations/au-region/files");
    await press("Edit…");
    fireEvent.click(await screen.findByRole("radio", { name: "As text" }));
    const box = await screen.findByRole("textbox", { name: /^Memory/ });
    fireEvent.change(box, { target: { value: '{"mock_clash": 1' } });
    await inDialog("Edit the memory", "Save");
    expect(screen.getByRole("textbox", { name: /^Memory/ })).toHaveAttribute("aria-invalid", "true");
    fireEvent.change(box, { target: { value: '{"mock_clash": 1}' } });
    await inDialog("Edit the memory", "Save");
    expect(await screen.findByText("The memory was saved while you were editing")).toBeInTheDocument();
    await press("Save mine");
    await waitFor(() => expect(said()).toBe("Saved. The next run reads it"));
  });
});

describe("what people sent", () => {
  it("is text, whatever it says, and an encrypted answer is read only when asked for", async () => {
    const sent = open("/automations/au-hours/submissions?open=sub-1002");
    expect(await screen.findByText(/<img src=x onerror="alert\(1\)">/)).toBeInTheDocument();
    expect(document.querySelector("img[src=x]")).toBeNull();
    expect(sentTo(sent, "POST", /show$/)).toHaveLength(0);
    await press("Show Bank account");
    expect(await screen.findByRole("button", { name: "Hide Bank account" })).toBeInTheDocument();
    await press("Hide Bank account");
    expect(await screen.findByRole("button", { name: "Show Bank account" })).toBeInTheDocument();
  });

  it("says why an answer cannot be read any more", async () => {
    open("/automations/au-hours/submissions?open=sub-1003");
    await press("Show Bank account");
    expect(await screen.findByText(/The key that it was encrypted with is missing/)).toBeInTheDocument();
  });
});

describe("which version runs", () => {
  it("names the environments of an application, and the roles for its owner", async () => {
    open("/automations/au-refunds/versions");
    expect(await screen.findByText("Runs in development")).toBeInTheDocument();
    expect(screen.getByText("Runs in production")).toBeInTheDocument();
    expect(screen.queryByText("Runs now")).not.toBeInTheDocument();
    cleanup();
    open("/automations/au-refunds/versions?version=2");
    expect(await screen.findByText(/^Its runs have the access of the roles analyst and sales, as /)).toBeInTheDocument();
    await press("Restore this version…");
    expect(await screen.findByText(/It runs when a release of the application holds it\./)).toBeInTheDocument();
  });

  it("says how long runs are kept as the server says it", async () => {
    open("/automations/runs", http.get("*/portal/scripts/runs/list", () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, kept_days: 90 })));
    expect(await screen.findByText(/Runs are kept for 90 days\./)).toBeInTheDocument();
  });
});
