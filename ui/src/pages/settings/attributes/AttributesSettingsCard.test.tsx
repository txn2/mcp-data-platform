import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { lastSent, serveAttributes } from "@/test/attributeHarness";
import { AttributesSettingsCard } from "./AttributesSettingsCard";
import { goesWith } from "./DeleteGroup";
import { appliesWords, counted, moved, optionWords } from "./catalogWords";

// Settings > Attributes (#3156, #3157) against the admin mock routes. The
// groups made in one test are there in the next, as in the portal.

beforeEach(() => signIn("admin@example.com", true));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const type = (box: HTMLElement, value: string) => fireEvent.change(box, { target: { value } });
const group = (name: string) => screen.findByRole("region", { name });
const editAttribute = async (label: string) => {
  fireEvent.click((await screen.findAllByRole("button", { name: `Edit ${label}` }))[0]!);
  return screen.findByRole("dialog", { name: `Edit ${label}` });
};

describe("the groups", () => {
  it("shows each group with its attributes, who sees them and how many items hold one", async () => {
    serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    const client = await group("Client project");
    expect(client).toHaveTextContent("On every project");
    const row = within(client).getByText("Billing code").closest("tr")!;
    expect(row).toHaveTextContent("Required");
    expect(row).toHaveTextContent("Readers");
    expect(row).toHaveTextContent("2 projects");
    const rate = within(client).getByText("Rate").closest("tr")!;
    expect(within(rate).getByRole("img", { name: "Managers only" })).toBeInTheDocument();
    expect(client).toHaveTextContent("Standard, Priority, Retainer · 1 retired");
    expect(client).toHaveTextContent("Phone, several");
    expect(await group("Client deliverable")).toHaveTextContent("On sites, applications, assets, resources and resource folders that add it");
  });

  it("has nothing to change when the deployment's settings are read-only", async () => {
    serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly />);
    await group("Client project");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("says so when there are none", async () => {
    serveAttributes(http.get("/api/v1/admin/attribute-groups", () => HttpResponse.json({ groups: [] })));
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    expect(await screen.findByText(/No groups yet/)).toBeInTheDocument();
  });

  it("makes a group for the kinds chosen, and warns about kinds everyone reads", async () => {
    const sent = serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    await group("Client project");
    fireEvent.click(screen.getByRole("button", { name: "New group" }));
    const dialog = await screen.findByRole("dialog", { name: "New group" });
    type(within(dialog).getByLabelText("Name"), "Support");
    expect(within(dialog).queryByText(/Everyone signed in reads an application/)).toBeNull();
    fireEvent.click(within(dialog).getByLabelText("Applications"));
    expect(within(dialog).getByText(/Everyone signed in reads an application/)).toBeInTheDocument();
    fireEvent.click(within(dialog).getByLabelText("Projects"));
    expect(within(dialog).queryByLabelText(/On every project/)).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));
    expect(await group("Support")).toHaveTextContent("On applications that add it");
    expect(lastSent(sent, "POST", "/admin/attribute-groups")?.body).toEqual({ label: "Support", description: "", visibility: "readers", kinds: ["application"], on_every_project: false });
  });

  it("asks whether a group is one of the ones alike, and opens the one chosen", async () => {
    serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    await group("Review");
    fireEvent.click(screen.getByRole("button", { name: "New group" }));
    const dialog = await screen.findByRole("dialog", { name: "New group" });
    type(within(dialog).getByLabelText("Name"), "Reviews");
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));
    const alike = await screen.findByRole("dialog", { name: "Is it one of these?" });
    expect(alike).toHaveTextContent("You are adding “Reviews”.");
    fireEvent.click(within(alike).getByRole("button", { name: "Use this one" }));
    expect(await screen.findByRole("dialog", { name: "Edit group: Review" })).toBeInTheDocument();
  });

  it("warns that items of a kind taken off keep their values", async () => {
    serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    fireEvent.click(await screen.findByRole("button", { name: "Edit group Client deliverable" }));
    const dialog = await screen.findByRole("dialog", { name: "Edit group: Client deliverable" });
    fireEvent.click(within(dialog).getByLabelText("Sites"));
    expect(within(dialog).getByText("2 sites hold values")).toBeInTheDocument();
    expect(within(dialog).getByText("They keep them, and the group no longer shows on sites.")).toBeInTheDocument();
  });

  it("moves a group with the arrow keys' grip on each row", async () => {
    serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    await group("Client project");
    expect(screen.getByRole("button", { name: "Move Client project" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Move Delivered on" })).toBeInTheDocument();
  });
});

describe("deleting a group (#3206)", () => {
  const ask = async (label: string) => {
    fireEvent.click(await screen.findByRole("button", { name: `Delete group ${label}` }));
    return screen.findByRole("dialog", { name: `Delete ${label}?` });
  };
  const launch = {
    id: "agr_launch", key: "launch-checks", label: "Launch checks", description: "", visibility: "readers" as const, kinds: ["site" as const], on_every_project: false,
    attributes: [],
  };

  it("deletes a group nothing uses once confirmed, and says where it is gone from", async () => {
    const sent = serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    await group("Client project");
    fireEvent.click(screen.getByRole("button", { name: "New group" }));
    const dialog = await screen.findByRole("dialog", { name: "New group" });
    type(within(dialog).getByLabelText("Name"), "Launch checks");
    fireEvent.click(within(dialog).getByRole("button", { name: "Create" }));
    await group("Launch checks");

    let asked = await ask("Launch checks");
    expect(asked).toHaveTextContent("It has no attributes. This cannot be undone.");
    fireEvent.click(within(asked).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(lastSent(sent, "DELETE")).toBeUndefined();

    asked = await ask("Launch checks");
    fireEvent.click(within(asked).getByRole("button", { name: "Delete group" }));
    expect((await screen.findByText("Launch checks was deleted.")).closest('[role="status"]')).toHaveTextContent("Launch checks was deleted.It is gone from this page, from Add attribute group on every kind of work, and from the filters.");
    await waitFor(() => expect(screen.queryByRole("region", { name: "Launch checks" })).toBeNull());
    expect(lastSent(sent, "DELETE")?.path).toBe("/api/v1/admin/attribute-groups/launch-checks");
    fireEvent.click(screen.getByRole("button", { name: "New group" }));
    expect(screen.queryByText("Launch checks was deleted.")).toBeNull();
  });

  it("keeps a group in use and says in its panel what uses it", async () => {
    serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    const asked = await ask("Client project");
    expect(asked).not.toHaveTextContent("No work holds a value");
    fireEvent.click(within(asked).getByRole("button", { name: "Delete group" }));
    const client = await group("Client project");
    const refusal = await within(client).findByRole("alert");
    expect(refusal).toHaveTextContent("Client project was not deleted");
    expect(refusal).toHaveTextContent(/items use it: .*Clear them first, or retire its attributes/);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("says what goes with it", () => {
    const named = (...labels: [string, number?][]) => ({
      ...launch,
      attributes: labels.map(([label, uses]) => ({ key: label, label, type: "text" as const, uses })) as never,
    });
    expect(goesWith(named(["Reviewer"]))).toBe("Its attribute, Reviewer, is deleted with it. No work holds a value of it.");
    expect(goesWith(named(["Reviewer", 0], ["Review date", 0]))).toBe("Its 2 attributes, Reviewer and Review date, are deleted with it. No work holds a value of either.");
    expect(goesWith(named(["A"], ["B"], ["C"]))).toBe("Its 3 attributes, A, B and C, are deleted with it. No work holds a value of any of them.");
    expect(goesWith(named(["A", 2], ["B"]))).toBe("Its 2 attributes, A and B, are deleted with it.");
  });
});

describe("an attribute", () => {
  it("is added with what its type asks", async () => {
    const sent = serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    const client = await group("Client project");
    fireEvent.click(within(client).getByRole("button", { name: "Add attribute" }));
    const dialog = await screen.findByRole("dialog", { name: "New attribute" });
    type(within(dialog).getByLabelText("Label"), "Headcount");
    type(within(dialog).getByLabelText("Type"), "whole_number");
    type(within(dialog).getByLabelText("Unit"), "people");
    fireEvent.click(within(dialog).getByLabelText("Show in lists"));
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(within(client).getByText("Headcount")).toBeInTheDocument());
    expect(lastSent(sent, "POST", "attributes")?.body).toMatchObject({ label: "Headcount", type: "whole_number", unit: "people", show_in_lists: true, visibility: "readers", options: [] });
  });

  it("is created under a name alike only when it is none of those", async () => {
    const sent = serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    const details = await group("Project details");
    fireEvent.click(within(details).getByRole("button", { name: "Add attribute" }));
    const dialog = await screen.findByRole("dialog", { name: "New attribute" });
    type(within(dialog).getByLabelText("Label"), "Billing");
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    const alike = await screen.findByRole("dialog", { name: "Is it one of these?" });
    expect(alike).toHaveTextContent("Client project · Text · 2 items");
    fireEvent.click(within(alike).getByRole("button", { name: "None of these: create it" }));
    expect(await within(details).findByText("Billing")).toBeInTheDocument();
    expect(lastSent(sent, "POST", "attributes")?.body).toMatchObject({ label: "Billing", new: true });
  });

  it("keeps its type while something holds a value, and is retired", async () => {
    const sent = serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    const dialog = await editAttribute("Phase");
    expect(within(dialog).getByLabelText("Type")).toBeDisabled();
    expect(dialog).toHaveTextContent("1 project holds a value, so the type stays.");
    fireEvent.click(within(dialog).getByRole("button", { name: "Retire attribute" }));
    const details = await group("Project details");
    expect(await within(details).findByText("Retired")).toBeInTheDocument();
    expect(lastSent(sent, "PUT")?.body).toMatchObject({ label: "Phase", retired: true });
    const again = await editAttribute("Phase");
    fireEvent.click(within(again).getByRole("button", { name: "Restore attribute" }));
    await waitFor(() => expect(within(details).queryByText("Retired")).toBeNull());
  });
});

describe("the options of a choice", () => {
  it("are added with their other spellings, and retired with who keeps them said", async () => {
    const sent = serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    const dialog = await editAttribute("Service level");
    expect(dialog).toHaveTextContent("Also Basic");
    fireEvent.click(within(dialog).getByRole("button", { name: "Add option" }));
    type(within(dialog).getByLabelText("Option name"), "On call");
    type(within(dialog).getByLabelText("Other spellings of On call"), "24x7, Always on");
    fireEvent.click(within(dialog).getByRole("button", { name: "Retire Standard" }));
    const retire = await screen.findByRole("dialog", { name: "Retire Standard?" });
    expect(retire).toHaveTextContent("1 project keeps it. Nobody can choose it once you save.");
    fireEvent.click(within(retire).getByRole("button", { name: "Retire" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    await waitFor(() => expect(lastSent(sent, "PUT")).toBeDefined());
    const { options } = lastSent(sent, "PUT")!.body as { options: unknown[] };
    expect(options).toContainEqual({ label: "On call", aliases: ["24x7", "Always on"], retired: false });
    expect(options).toContainEqual({ key: "standard", label: "Standard", aliases: ["Basic"], retired: true });
  });

  it("merge one into another, which then goes by both names", async () => {
    const sent = serveAttributes();
    renderWithQuery(<AttributesSettingsCard isReadOnly={false} />);
    const dialog = await editAttribute("Service level");
    fireEvent.click(within(dialog).getByRole("button", { name: "Merge Retainer" }));
    const merge = await screen.findByRole("dialog", { name: "Merge Retainer" });
    type(within(merge).getByLabelText("Into"), "priority");
    expect(merge).toHaveTextContent("1 project changes from Retainer to Priority.");
    fireEvent.click(within(merge).getByRole("button", { name: "Merge" }));
    await waitFor(() => expect(within(dialog).queryByRole("button", { name: "Merge Retainer" })).toBeNull());
    expect(dialog).toHaveTextContent("Also Retainer, Monthly");
    expect(lastSent(sent, "POST", "merge")?.body).toEqual({ from: "retainer", into: "priority" });
  });
});

describe("the catalog's words", () => {
  it("counts by the kind when there is one, and lists where a group goes", () => {
    expect(counted(1, ["site"])).toBe("1 site");
    expect(counted(1200, ["site", "asset"])).toBe("1,200 items");
    expect(appliesWords({ kinds: ["project", "site"], on_every_project: true })).toBe("On every project, and on sites that add it");
    expect(appliesWords({ kinds: ["site", "knowledge_page"], on_every_project: false })).toBe("On sites and knowledge pages that add it");
    expect(optionWords({ options: [] })).toBe("");
  });

  it("puts one where another was dropped", () => {
    expect(moved(["a", "b", "c"], "c", "a")).toEqual(["c", "a", "b"]);
    expect(moved(["a", "b", "c"], "a", "c")).toEqual(["b", "c", "a"]);
    expect(moved(["a", "b"], "x", "a")).toEqual(["a", "b"]);
  });
});
