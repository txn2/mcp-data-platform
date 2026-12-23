import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useAuthStore, type UserProfile } from "@/stores/auth";
import type { Resource } from "@/api/resources/types";
import { EditModal } from "./EditModal";

// A resource's resources used to be chosen once, on the upload form, and never
// again (#1502). It is now a field on the edit dialog, offering the libraries
// this caller may move to and nothing else -- so the form never asks for a move
// the server will refuse.

const RESOURCE: Resource = {
  id: "res-1",
  scope: "user",
  scope_id: "analyst@example.com",
  path: "templates",
  filename: "report.docx",
  display_name: "Report",
  description: "the template",
  mime_type: "text/plain",
  size_bytes: 12,
  s3_key: "resources/user/analyst@example.com/res-1/report.docx",
  uri: "mcp://user/analyst@example.com/templates/report.docx",
  tags: [],
  uploader_sub: "analyst@example.com",
  uploader_email: "analyst@example.com",
  created_at: "2026-08-01T00:00:00Z",
  updated_at: "2026-08-01T00:00:00Z",
};

function signIn(overrides: Partial<UserProfile> = {}) {
  useAuthStore.setState({
    user: {
      user_id: "analyst@example.com",
      email: "analyst@example.com",
      roles: ["dp_analyst"],
      is_admin: false,
      persona: "ops",
      ...overrides,
    },
  });
}

let patched: Record<string, unknown> | null = null;

function stubApi() {
  patched = null;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (init?.method === "PATCH") {
        patched = JSON.parse(String(init.body)) as Record<string, unknown>;
        return new Response(JSON.stringify(RESOURCE), { status: 200 });
      }
      if (url.includes("/personas")) {
        return new Response(JSON.stringify({ personas: [{ name: "finance" }] }), { status: 200 });
      }
      return new Response("{}", { status: 200 });
    }),
  );
}

function renderModal(resource: Resource = RESOURCE, canModify = true) {
  stubApi();
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <EditModal resource={resource} canModify={canModify} onClose={() => {}} />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useAuthStore.setState({ user: null });
});

async function openLibraryPicker() {
  fireEvent.click(screen.getByRole("combobox", { name: "Top-level folder" }));
  await waitFor(() => expect(screen.getByRole("listbox")).toBeTruthy());
}

async function pickLibrary(name: string) {
  await openLibraryPicker();
  fireEvent.click(await screen.findByRole("option", { name }));
}

describe("the library field on the edit dialog", () => {
  it("moves the file into a persona folder the owner writes (#2899)", async () => {
    signIn({ write_persona_folders: ["ops"] });
    renderModal();

    await pickLibrary("ops persona");
    fireEvent.click(screen.getByText("Save"));

    await waitFor(() => expect(patched).not.toBeNull());
    expect(patched).toEqual({ scope: "persona", scope_id: "ops" });
  });

  it("says who will see the file and that its address changes", async () => {
    signIn({ write_persona_folders: ["ops"] });
    renderModal();

    await pickLibrary("ops persona");
    const note = screen.getByTestId("library-move-note").textContent ?? "";
    expect(note).toContain("Everyone in the ops persona shares this folder");
    // The URI change is the part nobody expects, so the note says outright that
    // the address already written down keeps working.
    expect(note).toContain("URI changes");
    expect(note).toContain("the URI it is leaving keeps resolving");
  });

  it("says nothing about a move while the file stays where it is", () => {
    signIn();
    renderModal();
    expect(screen.queryByTestId("library-move-note")).toBeNull();
  });

  it("sends no scope when only the metadata changed", async () => {
    signIn();
    renderModal();

    fireEvent.change(screen.getByLabelText("Display Name"), { target: { value: "Renamed" } });
    fireEvent.click(screen.getByText("Save"));

    await waitFor(() => expect(patched).not.toBeNull());
    // Echoing the current library back would read, in the audit trail, as
    // somebody having refiled the file.
    expect(patched).toEqual({ display_name: "Renamed" });
  });

  it("is absent when there is nowhere to move the file", () => {
    signIn({ persona: undefined, roles: [] });
    renderModal();
    expect(screen.queryByRole("combobox", { name: "Top-level folder" })).toBeNull();
  });

  it("asks an administrator for the address when they pick a person's resources", async () => {
    signIn({ is_admin: true });
    renderModal();

    await pickLibrary("A person's folder...");
    fireEvent.click(screen.getByText("Save"));
    // Nothing is sent until the person is named.
    expect(patched).toBeNull();
    expect(screen.getByText(/Name the person/)).toBeTruthy();

    fireEvent.change(screen.getByLabelText("Person's email"), {
      target: { value: " her@example.com " },
    });
    fireEvent.click(screen.getByText("Save"));

    await waitFor(() => expect(patched).not.toBeNull());
    expect(patched).toEqual({ scope: "user", scope_id: "her@example.com" });
  });

  // The dialog opens from the resource's own page, on the portal and in the
  // administrator's section alike, and the same identity is offered the same
  // targets on both. Withholding Global from the person the server grants it to
  // was the defect (#1527).
  it("offers an administrator the global library and every persona", async () => {
    signIn({ is_admin: true });
    renderModal();

    await openLibraryPicker();
    expect(screen.getByRole("option", { name: "Global" })).toBeTruthy();
    // Their own claims name the persona they belong to; the deployment's list is
    // fetched for them, so the personas they administer nothing of arrive too.
    expect(screen.getByRole("option", { name: "ops persona" })).toBeTruthy();
    expect(await screen.findByRole("option", { name: "finance persona" })).toBeTruthy();
  });

  it("is absent for a person who only reads their persona's folder, as the upload is (#2899)", () => {
    signIn();
    renderModal();
    expect(screen.queryByRole("combobox", { name: "Top-level folder" })).toBeNull();
  });

  it("offers a reader neither the global library nor a persona they have no claim on", async () => {
    signIn({ write_persona_folders: ["ops"] });
    renderModal();

    await openLibraryPicker();
    expect(screen.getByRole("option", { name: "ops persona" })).toBeTruthy();
    expect(screen.queryByRole("option", { name: "Global" })).toBeNull();
    expect(screen.queryByRole("option", { name: "finance persona" })).toBeNull();
  });
});

// How search indexes the file is editable afterwards (#2111), and sent only
// when it changed: the server records a policy it is sent as chosen.
describe("the search field on the edit dialog", () => {
  async function pickSearch(name: string) {
    fireEvent.click(screen.getByRole("combobox", { name: "Search" }));
    await waitFor(() => expect(screen.getByRole("listbox")).toBeTruthy());
    fireEvent.click(await screen.findByRole("option", { name }));
  }

  it("takes a file out of search", async () => {
    signIn();
    renderModal();
    expect(screen.getByRole("combobox", { name: "Search" }).textContent).toContain("Contents");
    await pickSearch("Not indexed");
    expect(screen.getByText(/still listed in its folder/)).toBeTruthy();
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(patched).not.toBeNull());
    expect(patched).toEqual({ index: "none" });
  });

  it("sends nothing about search when it did not change", async () => {
    signIn();
    renderModal();
    fireEvent.change(screen.getByLabelText("Display Name"), { target: { value: "Renamed" } });
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(patched).not.toBeNull());
    expect(patched).toEqual({ display_name: "Renamed" });
  });
});

// When a site shows the page it makes from a file (#3253). The fields read and
// write the clock of the person using them; the server is sent an instant.
describe("On sites", () => {
  const onSite: Resource = { ...RESOURCE, on_sites: { names: ["autumn-fair"], others: false } };
  const field = (label: string) => screen.getByLabelText<HTMLInputElement>(label);
  const save = () => fireEvent.click(screen.getByRole("button", { name: "Save" }));

  it("is not offered for a file no site makes a page from, or to someone who may not change the file", () => {
    renderModal();
    expect(screen.queryByText("On sites")).toBeNull();
    cleanup();
    renderModal(onSite, false);
    expect(screen.queryByText("On sites")).toBeNull();
  });

  it("names the site and sends each time that was set", async () => {
    renderModal(onSite);
    expect(screen.getByText(/The site autumn-fair makes a page from this file/)).toBeTruthy();
    expect(screen.getByText("Now")).toBeTruthy();
    expect(screen.getByText("No end")).toBeTruthy();
    fireEvent.change(field("Show from"), { target: { value: "2027-03-01T08:00" } });
    save();
    await waitFor(() => expect(patched).toEqual({ visible_from: new Date("2027-03-01T08:00").toISOString() }));
  });

  it("clears a time, and leaves one that did not change alone", async () => {
    renderModal({ ...RESOURCE, visible_from: "2027-03-01T16:00:30Z", visible_until: "2027-04-01T16:00:00Z" });
    fireEvent.click(screen.getByRole("button", { name: "Clear Show until" }));
    expect(field("Show until").value).toBe("");
    save();
    await waitFor(() => expect(patched).toEqual({ visible_until: "" }));
  });

  it("does not save an end before the start", () => {
    renderModal(onSite);
    fireEvent.change(field("Show from"), { target: { value: "2027-03-01T08:00" } });
    fireEvent.change(field("Show until"), { target: { value: "2027-02-01T08:00" } });
    expect(screen.getByText("This is before Show from. Pick a later time.")).toBeTruthy();
    save();
    expect(screen.getByText("Correct the times under On sites, then save.")).toBeTruthy();
    expect(patched).toBeNull();
  });
});
