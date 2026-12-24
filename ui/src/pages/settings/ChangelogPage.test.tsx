import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { ConfigChangelogEntry } from "@/api/admin/types";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { ChangelogPage } from "./ChangelogPage";

const entry = (over: Partial<ConfigChangelogEntry>): ConfigChangelogEntry => ({
  id: 1,
  kind: "setting",
  key: "smtp",
  action: "update",
  fields: ["host", "password"],
  changed_by: "ana@example.com",
  changed_at: "2026-12-23T10:00:00Z",
  ...over,
});

let asked: string[] = [];
let entries: ConfigChangelogEntry[] = [];

beforeEach(() => {
  asked = [];
  entries = [];
  signIn("admin@example.com", true);
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      asked.push(url);
      const kind = new URL(url, "http://portal").searchParams.get("kind");
      const found = entries.filter((e) => !kind || e.kind === kind);
      return new Response(JSON.stringify({ entries: found, total: found.length }), {
        headers: { "Content-Type": "application/json" },
      });
    }),
  );
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("the Change Log (#3553, #3563)", () => {
  it("says what it records and what it does not, with or without entries", async () => {
    renderWithQuery(<ChangelogPage />);
    expect(await screen.findByText("No changes recorded yet")).toBeInTheDocument();
    expect(screen.getByText(/Who changed settings, connections, personas and platform text, and when\./)).toBeInTheDocument();
    expect(screen.getByText(/name the changed fields, never their values/)).toBeInTheDocument();
    expect(screen.getByText(/Attributes are not recorded here\./)).toBeInTheDocument();
  });

  it("shows what changed, how, by whom and in which fields", async () => {
    entries = [
      entry({}),
      entry({ id: 2, kind: "connection", key: "trino/warehouse", action: "create", fields: ["host", "other fields"] }),
      entry({ id: 3, kind: "persona", key: "analyst", action: "delete", fields: ["roles"] }),
      entry({ id: 4, key: "portal_embeds", fields: [] }),
      entry({ id: 5, kind: "platform", key: "server.description", action: "set", fields: [], value: "ACME data" }),
    ];
    renderWithQuery(<ChangelogPage />);
    const row = async (key: string) => (await screen.findByText(key)).closest<HTMLElement>(".px-5")!;
    expect(await row("smtp")).toHaveTextContent(/Setting.*smtp.*Updated.*ana@example\.com.*Fields: host, password/);
    expect(await row("trino/warehouse")).toHaveTextContent(/Connection.*Created.*Fields: host, other fields/);
    expect(await row("analyst")).toHaveTextContent(/Persona.*Deleted.*Fields: roles/);
    expect(await row("portal_embeds")).toHaveTextContent("No field changed");
    expect(within(await row("smtp")).queryByRole("button")).toBeNull();

    const text = await row("server.description");
    expect(text).not.toHaveTextContent("No field changed");
    fireEvent.click(within(text).getByRole("button", { name: "Show value" }));
    expect(text).toHaveTextContent("ACME data");
  });

  it("filters by kind", async () => {
    entries = [entry({}), entry({ id: 2, kind: "persona", key: "analyst" })];
    renderWithQuery(<ChangelogPage />);
    await screen.findByText("smtp");
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Filter by what changed" }), { key: "ArrowDown" });
    expect((await screen.findAllByRole("option")).map((o) => o.textContent)).toEqual([
      "All changes", "Settings", "Connections", "Personas", "Instructions and tools",
    ]);
    fireEvent.click(screen.getByRole("option", { name: "Personas" }));
    await waitFor(() => expect(screen.queryByText("smtp")).toBeNull());
    expect(await screen.findByText("analyst")).toBeInTheDocument();
    expect(asked[asked.length - 1]).toContain("kind=persona");
  });
});
