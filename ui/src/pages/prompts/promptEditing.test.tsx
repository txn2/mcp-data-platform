import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactElement } from "react";
import type { Prompt } from "@/api/admin/types";
import { getResponse } from "msw";
import { handlers } from "@/mocks/handlers";
import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { useAuthStore } from "@/stores/auth";
import { AdminPromptDialog } from "./admin/AdminPromptDialog";
import { PromptViewerPage } from "./PromptViewerPage";

// Editing a prompt's tags and arguments (#3546), and the arguments an
// administrator's prompt gets from its text (#3547), read off the requests the
// pages send.

vi.mock("@/components/MarkdownEditor", () => ({
  MarkdownEditor: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => (
    <textarea aria-label="Content" value={value} onChange={(e) => onChange(e.target.value)} />
  ),
}));

const ME = "owner@example.com";
const stored = (over: Partial<Prompt> = {}): Prompt =>
  ({
    id: "p1", name: "weekly-report", display_name: "Weekly report", description: "Sales", content: "Report on {{store}}.",
    arguments: [{ name: "store", description: "Store number", required: true }], category: "workflow", scope: "personal",
    personas: [], tags: ["sales"], owner_email: ME, source: "operator", enabled: true, status: "draft",
    created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", ...over,
  }) as Prompt;

let writes: { method: string; url: string; body: Record<string, unknown> }[];
let mine: Prompt;

beforeEach(() => {
  writes = [];
  mine = stored();
  useAuthStore.setState({ user: { email: ME, is_admin: true } as never });
  vi.stubGlobal("fetch", vi.fn(async (url: string, init?: RequestInit) => {
    let body: unknown;
    if (url.includes("/prompts") && init?.method && init.method !== "GET") {
      const sent = JSON.parse((init.body as string) ?? "{}") as Record<string, unknown>;
      writes.push({ method: init.method, url, body: sent });
      mine = { ...mine, ...sent } as Prompt;
      body = mine;
    } else if (/\/prompts(\?|$)/.test(url)) {
      body = { personal: [mine], available: [] };
    } else {
      const res = await getResponse(handlers, new Request(new URL(url, window.location.origin), init));
      return res ?? new Response("{}", { status: 404 });
    }
    return new Response(JSON.stringify(body), { headers: { "Content-Type": "application/json" } });
  }));
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useAuthStore.setState({ user: null });
});

const show = (ui: ReactElement) =>
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);

const type = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });

describe("editing a prompt (#3546)", () => {
  async function edit() {
    show(<PromptViewerPage promptId="p1" onNavigate={vi.fn()} onBack={vi.fn()} />);
    fireEvent.click(await screen.findByRole("button", { name: "Edit" }));
    const save = screen.getByRole("button", { name: "Save" });
    expect(save).toBeDisabled();
    expect(hasUnsavedChanges()).toBe(false);
    return save;
  }

  it.each<[string, () => void, Record<string, unknown>]>([
    ["a tag", () => type("Tags", "sales, stores"), { tags: ["sales", "stores"] }],
    ["an argument's description", () => type("Description for store", "Store name"), { arguments: [{ name: "store", description: "Store name", required: true }] }],
    ["an argument's required mark", () => fireEvent.click(screen.getByRole("checkbox")), { arguments: [{ name: "store", description: "Store number", required: false }] }],
  ])("turns Save on and asks before leaving when only %s changed", async (_what, change, sent) => {
    const save = await edit();
    change();
    expect(save).toBeEnabled();
    expect(hasUnsavedChanges()).toBe(true);
    fireEvent.click(save);
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]!.body).toMatchObject(sent);
    await waitFor(() => expect(hasUnsavedChanges()).toBe(false));
  });

  it("shows an argument for a placeholder stored with none, and leaves the stored list alone until it or the text changes", async () => {
    mine = stored({ arguments: [] });
    const save = await edit();
    expect(screen.getByLabelText("Description for store")).toBeInTheDocument();
    type("Tags", "stores");
    fireEvent.click(save);
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]!.body).not.toHaveProperty("arguments");
  });
});

describe("the administrator's prompt dialog (#3547)", () => {
  it("creates a prompt with the arguments its text names, each described and marked", async () => {
    const onClose = vi.fn();
    show(<AdminPromptDialog onClose={onClose} />);
    expect(screen.getByText(/^No arguments\. Write/)).toHaveTextContent("No arguments. Write {{name}} in the content to add one.");
    fireEvent.change(screen.getByPlaceholderText("my-prompt"), { target: { value: "store-report" } });
    type("Content", "Sales for {{store}} in {{week}}, against {{compare_to}}.");
    type("Description for store", "Store number or name");
    fireEvent.click(screen.getAllByRole("checkbox")[2]!);
    // The rows follow the text: what was written about store survives the edit.
    type("Content", "Sales for {{store}}, against {{compare_to}}.");
    expect(screen.queryByLabelText("Description for week")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Create" }));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    expect(writes[0]).toMatchObject({
      method: "POST",
      body: {
        arguments: [
          { name: "store", description: "Store number or name", required: true },
          { name: "compare_to", description: "", required: false },
        ],
      },
    });
  });

  it("reads the placeholders of a stored prompt, and sends arguments only when they or the text changed", async () => {
    show(<AdminPromptDialog prompt={stored({ arguments: [] })} onClose={vi.fn()} />);
    expect(screen.getByLabelText("Description for store")).toHaveValue("");
    type("Category", "reports");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(writes).toHaveLength(1));
    expect(writes[0]!.body).toMatchObject({ category: "reports" });
    expect(writes[0]!.body).not.toHaveProperty("arguments");
    cleanup();

    show(<AdminPromptDialog prompt={stored({ arguments: [] })} onClose={vi.fn()} />);
    type("Description for store", "Store number");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(writes).toHaveLength(2));
    expect(writes[1]!.body).toMatchObject({ arguments: [{ name: "store", description: "Store number", required: true }] });
  });
});
