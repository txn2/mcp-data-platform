import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";

import { handlers } from "@/mocks/handlers";
import { renderAt, serve, type SentRequest } from "@/test/serve";
import { SettingsPage } from "../SettingsPage";

const WAIT = { timeout: 5000 };
const USED = "Client project";
let sent: SentRequest[];
const changes = () => sent.filter((r) => r.method !== "GET" && r.path.includes("/attribute-groups"));

beforeEach(async () => {
  sent = serve(...handlers);
  renderAt("/admin/settings/attributes", (at) => <SettingsPage route={at.currentPath} onNavigate={at.onNavigate} />);
  await screen.findByRole("region", { name: USED }, WAIT);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

async function choose(more: string, item: string) {
  const button = screen.getByRole("button", { name: more });
  button.focus();
  fireEvent.keyDown(button, { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
}

describe("a group of attributes", () => {
  it("that is in use cannot be deleted, and the page says where it is used", async () => {
    await choose(`More actions for ${USED}`, "Delete…");
    const said = await screen.findByRole("dialog", { name: `${USED} is in use` });
    expect(said.textContent).toContain("filled in on");
    expect(within(said).queryByRole("button", { name: "Delete group" })).toBeNull();
    expect(changes()).toEqual([]);
  });

  it("that nobody uses is deleted after a question", async () => {
    fireEvent.click(screen.getAllByRole("button", { name: "Add group" })[0]!);
    const sheet = await screen.findByRole("dialog", { name: "Add group" });
    fireEvent.change(within(sheet).getByRole("textbox", { name: /^Name/ }), { target: { value: "Trade fair" } });
    fireEvent.click(within(sheet).getByRole("button", { name: "Add" }));
    await screen.findByRole("region", { name: "Trade fair" }, WAIT);

    await choose("More actions for Trade fair", "Delete…");
    fireEvent.click(within(await screen.findByRole("dialog", { name: "Delete Trade fair?" })).getByRole("button", { name: "Delete group" }));
    await waitFor(() => expect(screen.queryByRole("region", { name: "Trade fair" })).toBeNull(), WAIT);
    expect(changes().map((r) => r.method)).toEqual(["POST", "DELETE"]);
  });
});
