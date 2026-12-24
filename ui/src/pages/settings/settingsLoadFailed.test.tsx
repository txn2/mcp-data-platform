import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AdminSettingsPage } from "./AdminSettingsPage";
import { EmbedHostsSettingsCard } from "./EmbedHostsSettingsCard";
import { SETTINGS_SECTIONS, settingsSectionPath } from "./settingsSections";

// A section whose saved value did not load shows no form and no Save, so
// nothing can be saved over a value nobody has seen (#3541). Every section is
// checked here, over the real queries and a server that fails, so a section
// added later is checked too.

const respond = vi.fn<(url: string, init?: RequestInit) => Response>();

function page(node: React.ReactElement) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

beforeEach(() => {
  respond.mockReset();
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => respond(String(url), init)));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("a settings section that failed to load (#3541)", () => {
  it.each(SETTINGS_SECTIONS.map((s) => s.id))("%s says so, offers to try again and cannot be saved", async (id) => {
    respond.mockImplementation(() => json({ detail: "the database is away" }, 503));
    page(<AdminSettingsPage route={settingsSectionPath(id)} onNavigate={() => {}} />);
    await screen.findByRole("button", { name: "Try again" });
    expect(screen.getByRole("alert")).toBeInTheDocument();
    for (const save of screen.queryAllByRole("button", { name: /save/i })) expect(save).toBeDisabled();
    expect(screen.queryByText("Loading...")).toBeNull();
    const before = respond.mock.calls.length;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(respond.mock.calls.length).toBeGreaterThan(before));
    expect(respond.mock.calls.every(([, init]) => !init?.method || init.method === "GET")).toBe(true);
  });

  it.each(["api-changes", "run-failures"] as const)("%s shows no list and no Save until the people load", async (id) => {
    respond.mockImplementation(() => json({ detail: "away" }, 503));
    page(<AdminSettingsPage route={settingsSectionPath(id)} onNavigate={() => {}} />);
    expect(await screen.findByText("The people to tell could not be loaded")).toBeInTheDocument();
    expect(screen.getByText("Nothing here can be changed until they are.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /save/i })).toBeNull();
    expect(screen.queryByRole("combobox")?.getAttribute("aria-label") ?? "").not.toMatch(/person|people/i);
  });
});

describe("Embed hosts with nothing saved (#3542)", () => {
  it("opens the form over an empty list, and again after an empty list is saved and read back", async () => {
    let hosts = [] as string[];
    respond.mockImplementation((_url, init) => {
      if (init?.method === "PUT") hosts = (JSON.parse(String(init.body)) as { hosts: string[] }).hosts;
      return json({ hosts, configured: [] });
    });
    page(<EmbedHostsSettingsCard isReadOnly={false} />);
    const area = await screen.findByLabelText("Hosts, one per line");
    expect(area).toHaveValue("");
    fireEvent.change(area, { target: { value: "https://video.example.com" } });
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    await waitFor(() => expect(hosts).toEqual(["https://video.example.com"]));
    await waitFor(() => expect(screen.queryByText("You have unsaved changes")).toBeNull());
    fireEvent.change(screen.getByLabelText("Hosts, one per line"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: /save/i }));
    await waitFor(() => expect(hosts).toEqual([]));
    cleanup();
    page(<EmbedHostsSettingsCard isReadOnly={false} />);
    expect(await screen.findByLabelText("Hosts, one per line")).toHaveValue("");
  });
});
