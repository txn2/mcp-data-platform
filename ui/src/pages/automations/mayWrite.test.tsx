import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { findAutomation } from "@/mocks/data/automations/store";
import { asAnalyst, open, row, startWithMocks } from "./testAutomations";

// Creating and changing automations is a right of the persona. Without it a
// person reads, runs, describes, turns off, shares and deletes their own, and
// is not offered what the server refuses.

vi.mock("@/components/SourceEditor", () => ({ SourceEditor: ({ content, readOnly }: { content: string; readOnly?: boolean }) => <textarea aria-label="Code" readOnly={readOnly} value={content} onChange={() => undefined} /> }));

startWithMocks();

/** The reader owns "Sales by region". */
function ownerWho(writes: boolean): void {
  asAnalyst({ writes });
  findAutomation("au-region")!.owner = "lisa.chang@example.com";
}

const LIMITS: [path: string, waits: string | RegExp, button: string | RegExp][] = [
  ["/automations?q=region", "Sales by region", "New automation"],
  ["/automations/schedules", "Automations", "New schedule"],
  ["/automations/au-region/handlers", "Sales by region", "Add handler…"],
  ["/automations/au-region/source", "Sales by region", "Edit"],
  ["/automations/au-region/tests", "Sales by region", "Run the tests"],
  ["/automations/au-region/versions?version=2", "Sales by region", "Restore this version…"],
  ["/automations/au-region/libraries", "Sales by region", /^Use (version|a newer version)/],
  ["/automations/templates/stripe-api-2025-01/refund_report", "refund_report", "Use this template…"],
];

describe.each(LIMITS)("%s", (path, title, button) => {
  it("offers it with the right, and not without", async () => {
    ownerWho(true);
    open(path);
    expect(await screen.findByRole("button", { name: button })).toBeInTheDocument();
  });

  it("does not offer it without the right", async () => {
    ownerWho(false);
    open(path);
    if (path.includes("?q=")) await row(title);
    else expect(await screen.findByRole("heading", { level: 1, name: title })).toBeInTheDocument();
    await screen.findAllByText(/./);
    expect(screen.queryByRole("button", { name: button })).not.toBeInTheDocument();
  });
});

it("still runs, turns off and deletes one's own, and says why the code cannot be changed", async () => {
  ownerWho(false);
  open("/automations/au-region/source");
  expect(await screen.findByText(/Your persona does not let you write automations\./)).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Run now" })).toBeEnabled();
  fireEvent.keyDown(screen.getByRole("button", { name: "More actions for this automation" }), { key: "Enter" });
  const names = (await within(await screen.findByRole("menu")).findAllByRole("menuitem")).map((m) => m.textContent);
  expect(names).toEqual(expect.arrayContaining([expect.stringContaining("Turn off…"), expect.stringContaining("Delete…")]));
  expect(names.join()).not.toMatch(/Rename|Make a copy/);
});
