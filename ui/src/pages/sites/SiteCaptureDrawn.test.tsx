import { describe, it, expect, vi, afterEach, beforeEach } from "vitest";
import { screen, fireEvent, within } from "@testing-library/react";
import { resetSitesMock } from "@/mocks/handlers/sites";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { SiteDetailPage } from "./SiteDetailPage";
import { unsettledNote } from "./SiteCapture";
import { serveSites } from "./siteTestServer";

// Where a capture drew the page (#3126), a page drawn before it settled
// (#3112), and a capture on dev that lets the page's saves through (#3113).

afterEach(() => vi.unstubAllGlobals());
beforeEach(() => resetSitesMock());

async function open(env: string, path: string) {
  const sent = serveSites();
  signIn("admin@example.com", true);
  renderWithQuery(<SiteDetailPage site="marketing" tab="environments" onNavigate={vi.fn()} />);
  fireEvent.click(within(await screen.findByTestId(`env-${env}`)).getByRole("button", { name: "Capture" }));
  const dialog = await screen.findByRole("dialog", { name: `Capture a page of ${env}` });
  fireEvent.change(within(dialog).getByLabelText("Path"), { target: { value: path } });
  return { sent, dialog };
}

const captured = (sent: { path: string; body?: unknown }[]) => sent.find((r) => r.path.endsWith("/capture"))?.body as Record<string, unknown> | undefined;

describe("Allow writes (#3113)", () => {
  it("is offered on dev with what it does, and lists the writes the page made", async () => {
    const { sent, dialog } = await open("dev", "/account");
    expect(within(dialog).getByText(/Saves the page makes go to this environment's own endpoints, as you\. Forms that post to the platform's address are sent as a visitor\./)).toHaveTextContent("What they store is real, so use values you can find and remove.");
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Allow writes" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    const writes = await within(dialog).findByTestId("capture-writes");
    expect(captured(sent)?.allow_writes).toBe(true);
    expect(writes).toHaveTextContent("POST /endpoints/save-preferences 200");
  });

  it("lists a form's submission to the platform's address beside the page's own saves (#3186)", async () => {
    const { dialog } = await open("dev", "/account/signup");
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Allow writes" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    const writes = await within(dialog).findByTestId("capture-writes");
    expect(within(writes).getAllByRole("listitem").map((w) => w.textContent)).toEqual(["POST /endpoints/save-preferences 200", "POST /endpoints/join-list 201"]);
  });

  it("says when the page made no write", async () => {
    const { dialog } = await open("dev", "/pricing");
    fireEvent.click(within(dialog).getByRole("checkbox", { name: "Allow writes" }));
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    expect(await within(dialog).findByTestId("capture-writes")).toHaveTextContent("The page made no write.");
  });

  it("is not offered on another environment, and a capture there sends none", async () => {
    const { sent, dialog } = await open("prod", "/pricing");
    expect(within(dialog).queryByRole("checkbox", { name: "Allow writes" })).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    await within(dialog).findByTestId("captured");
    expect(captured(sent)).not.toHaveProperty("allow_writes");
    expect(within(dialog).queryByTestId("capture-writes")).toBeNull();
  });
});

describe("where the page was drawn (#3126)", () => {
  it("shows the environment's own address", async () => {
    const { dialog } = await open("prod", "/pricing");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    expect(await within(dialog).findByTestId("capture-drawn-at")).toHaveTextContent("Drawn at https://marketing.pages.example.net/pricing");
  });
});

describe("a page that never settled (#3112)", () => {
  it("shows the note the answer carries", async () => {
    const { dialog } = await open("prod", "/animated");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    expect(await within(dialog).findByTestId("capture-unsettled")).toHaveTextContent("The page had not settled after 45 seconds");
  });

  it("shows nothing for a page that settled", async () => {
    const { dialog } = await open("prod", "/pricing");
    fireEvent.click(within(dialog).getByRole("button", { name: "Capture" }));
    await within(dialog).findByTestId("captured");
    expect(within(dialog).queryByTestId("capture-unsettled")).toBeNull();
  });

  it("reads the note, or says it plainly when there is none", () => {
    expect(unsettledNote({ settled: true, notes: [] })).toBe("");
    expect(unsettledNote({ notes: [] })).toBe("");
    expect(unsettledNote({ settled: false, notes: ["phone: The page had not settled after 45 seconds."] })).toBe("phone: The page had not settled after 45 seconds.");
    expect(unsettledNote({ settled: false, notes: [] })).toBe("The page had not settled: this picture is the page as it stood.");
  });
});
