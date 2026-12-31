import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { detailOf } from "@/mocks/data/automations/details";
import { runs } from "@/mocks/data/automations/store";
import { press, said, sentTo, type } from "@/test/doing";
import { asAnalyst, dialog, here, open, startWithMocks } from "../testAutomations";

// One run: what became of it, in words that somebody who did not write it can act on (#3417).

startWithMocks();

const at = (kind: string) => `/automations/au-region/runs/au-region-${kind}`;
const happened = () => screen.findByRole("region", { name: "What happened" });
const inDialog = async (name: string | RegExp, button: string | RegExp) => fireEvent.click(within(await dialog(name)).getByRole("button", { name: button }));

describe("a run that failed", () => {
  it("says what failed and where, and goes to that line", async () => {
    open(at("mistake"));
    const said = await happened();
    await waitFor(() => expect(said).toHaveTextContent("The code stopped at line 29."));
    expect(within(said).getByRole("region", { name: "Error message" })).toHaveTextContent("region");
    fireEvent.click(within(said).getByRole("link", { name: /^Go to line 29/ }));
    expect(here()).toMatch(/line=29/);
  });

  it("is marked as looked at, with the reason", async () => {
    const sent = open(at("mistake"));
    await press("Mark as looked at…");
    await inDialog("Mark as looked at", "Mark as looked at");
    expect(await screen.findByText("Write the reason.")).toBeInTheDocument();
    await type(/^Why did it fail/, "The sales of one region were missing.");
    await inDialog("Mark as looked at", "Mark as looked at");
    await waitFor(() => expect(said()).toBe("The run is marked as looked at"));
    expect(sentTo(sent, "PUT", /looked/)[0]!.body).toEqual({ note: "The sales of one region were missing." });
    await waitFor(async () => expect(await happened()).toHaveTextContent("The sales of one region were missing."));
  });

  it.each([
    ["service", "A service did not respond."],
    ["memory", "It needed more memory than it may use."],
    ["refused", "It did not run: the owner has no access to the connection “finance”."],
  ])("gives the reason of %s in plain words", async (kind, reason) => {
    open(at(kind));
    await waitFor(async () => expect(await happened()).toHaveTextContent(reason));
  });
});

describe("a run that did not do its work", () => {
  it.each([
    ["skipped", "It did not run, because the previous run was still active."],
    ["stopped", "stopped it. Data that it had already written is kept."],
    ["declined", "It was declined. Nothing was sent."],
    ["expired", "No decision was made in time. Nothing was sent."],
    ["withdrawn", "The request was withdrawn. Nothing was sent."],
    ["queued", "It has not started yet."],
    ["silent", "It has stopped answering."],
    ["stopping", "It is stopping."],
  ])("says so: %s", async (kind, words) => {
    open(at(kind));
    expect(await happened()).toHaveTextContent(words);
  });

  it("says when the item no longer exists", async () => {
    open("/automations/au-region/runs/long-gone");
    expect(await screen.findByText("This run no longer exists")).toBeInTheDocument();
    fireEvent.click(screen.getAllByRole("button", { name: "All runs" })[0]!);
    expect(here()).toBe("/automations/au-region/runs");
  });
});

it("says that the reader started it, inside of the sentence", async () => {
  open(at("ok"));
  expect(await screen.findByText(/^By hand, you$/)).toBeInTheDocument();
});

it("stops a run that is going, after it was asked", async () => {
  const sent = open(at("running"));
  await press("Stop…");
  await inDialog(/^Stop this run of/, "Stop the run");
  await waitFor(() => expect(said()).toBe("The run stops now"));
  expect(sentTo(sent, "POST", /cancel$/)).toHaveLength(1);
});

it("shows neither values nor printed text to who may not see them", async () => {
  asAnalyst();
  open(at("ok"));
  expect(await screen.findByText("You can see the result of this run, but not its values, printed text and files")).toBeInTheDocument();
  expect(screen.queryByText("Values it was given")).not.toBeInTheDocument();
  expect(screen.queryByText("Printed text")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Run again…" })).not.toBeInTheDocument();
});

describe("running again", () => {
  it("shows the values of the earlier run and never a secret: that one is typed again", async () => {
    const sent = open("/automations/au-late/runs?f.result=failed");
    fireEvent.keyDown((await screen.findAllByRole("button", { name: /^Actions for/ }))[0]!, { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: "Run again…" }));
    // The window shows that it loads first, and then is another one.
    expect(await screen.findByText(/These are the values of the run from/)).toBeInTheDocument();
    const sheet = await dialog("Run again");
    expect(within(sheet).getByText(/This value is secret and is not copied from the earlier run/)).toBeInTheDocument();
    const field = await within(sheet).findByLabelText(/^Text for the first page/, { selector: "input" });
    expect(field).toHaveValue("");
    fireEvent.click(within(sheet).getByRole("button", { name: "Run now" }));
    expect(sentTo(sent, "POST", /again/)).toHaveLength(0);
  });
});

describe("a run that something in a project started", () => {
  const started = (project_event: object) => {
    const run = runs.find((r) => r.id === "au-region-ok")!;
    open(at("ok"), http.get("*/portal/scripts/au-region/runs/au-region-ok", () => HttpResponse.json({ ...detailOf(run), trigger: "project", requested_by: undefined, continues_run_id: undefined, data: undefined, project_event })));
  };

  it("leads to the project", async () => {
    started({ changes: 1, project: { id: "prj_web", name: "Northwind website" } });
    const link = await screen.findByRole("link", { name: "Northwind website" });
    expect(link).toHaveAttribute("href", expect.stringContaining("/projects/prj_web"));
    expect(link.closest("dd")).toHaveTextContent("Project event in Northwind website");
  });

  it("says how many changes it was, also across projects", async () => {
    started({ changes: 50 });
    expect(await screen.findByText("50 changes in several projects")).toBeInTheDocument();
  });
});
