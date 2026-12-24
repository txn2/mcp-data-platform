import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useAuthStore, type UserProfile } from "@/stores/auth";
import { UploadModal } from "./UploadModal";
import type { ScopeTarget } from "../scopes";

// The dialog reports each fan-out target by name. It used to report it by
// scope id, so a failed upload to the caller's own library was announced by
// their subject identifier, which names nobody to the person reading it
// (#1525).

const SUBJECT = "eb4af2b1-1a6c-4e25-b692-da2e9b174ef7";
const REFUSED = "The storage backend did not accept the file. Nothing was saved.";

function signIn(overrides: Partial<UserProfile> = {}) {
  useAuthStore.setState({
    user: {
      user_id: SUBJECT,
      email: "analyst@example.com",
      roles: ["dp_analyst"],
      is_admin: false,
      persona: "ops",
      ...overrides,
    },
  });
}

// stubApi refuses every upload the way the resource handler refuses one blob
// storage would not take: a 5xx whose body carries the message the reader sees.
function stubApi() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (init?.method === "POST") {
        return new Response(JSON.stringify({ error: REFUSED }), { status: 503 });
      }
      if (url.includes("/personas")) {
        return new Response(JSON.stringify({ personas: [{ name: "finance" }] }), { status: 200 });
      }
      return new Response("{}", { status: 200 });
    }),
  );
}

function renderModal(admin: boolean, destination: ScopeTarget | null) {
  stubApi();
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <UploadModal
        admin={admin}
        personaNames={["finance", "ops"]}
        destination={destination}
        folder="samples"
        folders={["samples", "data/media-manager"]}
        onClose={() => {}}
      />
    </QueryClientProvider>,
  );
}

// fillDraft supplies the three fields rejectDraft requires, so the submit
// reaches the upload rather than stopping at local validation.
function fillDraft(container: HTMLElement) {
  fireEvent.change(screen.getByLabelText("Display Name"), { target: { value: "Q4 export" } });
  fireEvent.change(screen.getByLabelText("Description"), { target: { value: "the export" } });
  const fileInput = container.querySelector('input[type="file"]') as HTMLInputElement;
  fireEvent.change(fileInput, {
    target: { files: [new File(["a,b\n1,2\n"], "export.csv", { type: "text/csv" })] },
  });
}

async function submitAndReadAlert(container: HTMLElement): Promise<string> {
  fillDraft(container);
  fireEvent.click(screen.getByRole("button", { name: "Upload" }));
  const alert = await screen.findByRole("alert");
  await waitFor(() => expect(alert.textContent).toContain(REFUSED));
  return alert.textContent ?? "";
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useAuthStore.setState({ user: null });
});

describe("how the upload dialog names the library it failed to write to", () => {
  it("names the caller's own library, not their subject identifier", async () => {
    signIn();
    const { container } = renderModal(false, { scope: "user", scope_id: SUBJECT });

    const text = await submitAndReadAlert(container);

    expect(text).toContain("My Resources");
    // The defect: the identifier reached the dialog and stood in for the
    // library's name.
    expect(text).not.toContain(SUBJECT);
  });

  it("names the global library by its name", async () => {
    signIn({ is_admin: true, roles: ["admin"] });
    const { container } = renderModal(true, null);

    const text = await submitAndReadAlert(container);

    expect(text).toContain("Global");
  });

  it("names each addressed library on the administrator's fan-out", async () => {
    signIn({ is_admin: true, roles: ["admin"] });
    const { container } = renderModal(true, null);

    fireEvent.click(screen.getByRole("combobox", { name: "Scope" }));
    fireEvent.click(await screen.findByRole("option", { name: "User" }));
    fireEvent.change(screen.getByLabelText("User emails (comma-separated)"), {
      target: { value: "one@example.com, two@example.com" },
    });

    const text = await submitAndReadAlert(container);

    // Both halves of a fan-out are reported, so both have to be identifiable.
    expect(text).toContain("one@example.com's resources");
    expect(text).toContain("two@example.com's resources");
  });

  it("names a persona library the caller was sent to", async () => {
    signIn({ persona: "finance", write_persona_folders: ["finance"] });
    const { container } = renderModal(false, { scope: "persona", scope_id: "finance" });

    const text = await submitAndReadAlert(container);

    expect(text).toContain("finance");
    expect(text).not.toContain(SUBJECT);
  });
});

// #1866, #2899: on the All view a persona folder the caller reads and does not
// write is named with the setting that decides it.
describe("the persona folder the dialog does not offer", () => {
  it("is named with the persona's Resources setting", () => {
    signIn();
    renderModal(false, null);
    const note = screen.getByTestId("upload-withheld-persona");
    expect(note).toHaveTextContent("The ops persona folder is not offered");
    expect(note).toHaveTextContent("your persona's Resources setting lets you read it, not add to it");
  });

  it("is offered, and not named, to a caller who writes it", () => {
    signIn({ write_persona_folders: ["ops"] });
    renderModal(false, null);
    expect(screen.queryByTestId("upload-withheld-persona")).not.toBeInTheDocument();
  });

  it("is not named to a caller who may upload into it as an administrator", () => {
    signIn({ is_admin: true });
    renderModal(false, null);
    expect(screen.queryByTestId("upload-withheld-persona")).not.toBeInTheDocument();
  });
});

// Issue #1628: the dialog held its own copy of the 100 MB constant, in the
// label, in the refusal, and in the check behind it. A deployment that raised
// resources.managed.max_upload_bytes had a file chooser still announcing the
// old number and refusing files the server would have taken.
describe("the size ceiling the upload dialog states and enforces", () => {
  // pickFile puts a file of the given size in the chooser without allocating
  // it: only the reported size is read.
  function pickFile(container: HTMLElement, size: number) {
    const file = new File(["x"], "big.csv", { type: "text/csv" });
    Object.defineProperty(file, "size", { value: size });
    const input = container.querySelector('input[type="file"]') as HTMLInputElement;
    fireEvent.change(input, { target: { files: [file] } });
  }

  it("states the deployment's own ceiling in the file chooser", () => {
    signIn({ max_upload_bytes: 262144000 });
    renderModal(false, { scope: "user", scope_id: SUBJECT });

    expect(screen.getByText("Choose file (max 250 MB)")).toBeTruthy();
  });

  it("falls back to the shipped default when the server reports no ceiling", () => {
    signIn();
    renderModal(false, { scope: "user", scope_id: SUBJECT });

    expect(screen.getByText("Choose file (max 1 GB)")).toBeTruthy();
  });

  it("accepts a file the raised ceiling admits, which the old constant refused", async () => {
    signIn({ max_upload_bytes: 262144000 });
    const { container } = renderModal(false, { scope: "user", scope_id: SUBJECT });

    fireEvent.change(screen.getByLabelText("Display Name"), { target: { value: "Q4 export" } });
    fireEvent.change(screen.getByLabelText("Description"), { target: { value: "the export" } });
    pickFile(container, 200 * 1024 * 1024);
    fireEvent.click(screen.getByRole("button", { name: "Upload" }));

    // It reaches the server, which is what the stubbed API refuses. A local
    // size rejection would never get that far.
    const alert = await screen.findByRole("alert");
    await waitFor(() => expect(alert.textContent).toContain(REFUSED));
  });

  it("refuses past the raised ceiling by naming that deployment's number", async () => {
    signIn({ max_upload_bytes: 262144000 });
    const { container } = renderModal(false, { scope: "user", scope_id: SUBJECT });

    fireEvent.change(screen.getByLabelText("Display Name"), { target: { value: "Q4 export" } });
    fireEvent.change(screen.getByLabelText("Description"), { target: { value: "the export" } });
    pickFile(container, 262144000 + 1);
    fireEvent.click(screen.getByRole("button", { name: "Upload" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("File exceeds 250 MB limit, which an administrator changes in Admin > Settings > Resources");
    expect(alert.textContent).not.toContain("100 MB");
  });

  // A limit saved while this page was open applies to the dialog opened after
  // it (#3572): the session's number is only what it starts from.
  it("states the limit in force when it opens, not the one the session started with", async () => {
    signIn({ max_upload_bytes: 262144000 });
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ max_upload_bytes: 20 * 1024 * 1024 }), { status: 200 })));
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <UploadModal admin={false} personaNames={[]} destination={{ scope: "user", scope_id: SUBJECT }} folder="samples" folders={[]} onClose={() => {}} />
      </QueryClientProvider>,
    );
    expect(await screen.findByText(/max 20 MB/)).toBeInTheDocument();
  });
});

// The uploader may say how search indexes the file (#2111). Left at Default,
// the form names no index and the deployment's rules decide; a choice is sent
// before the file part, which the server reads last.
describe("the search field on the upload dialog", () => {
  function captureForm(): { form: () => FormData | null } {
    let sent: FormData | null = null;
    vi.stubGlobal(
      "fetch",
      vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "POST") {
          sent = init.body as FormData;
          return new Response(JSON.stringify({ id: "r1" }), { status: 201 });
        }
        return new Response("{}", { status: 200 });
      }),
    );
    return { form: () => sent };
  }

  function render2() {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
      <QueryClientProvider client={qc}>
        <UploadModal admin={false} personaNames={[]} destination={{ scope: "user", scope_id: SUBJECT }}
          folder="samples" folders={[]} onClose={() => {}} />
      </QueryClientProvider>,
    );
  }

  it("leaves the choice to the deployment by default", async () => {
    signIn();
    const sent = captureForm();
    const { container } = render2();
    expect(screen.getByRole("combobox", { name: "Search" }).textContent).toContain("Default");
    fillDraft(container);
    fireEvent.click(screen.getByRole("button", { name: "Upload" }));
    await waitFor(() => expect(sent.form()).not.toBeNull());
    expect(sent.form()!.get("index")).toBeNull();
  });

  it("sends the uploader's choice ahead of the file", async () => {
    signIn();
    const sent = captureForm();
    const { container } = render2();
    fireEvent.click(screen.getByRole("combobox", { name: "Search" }));
    fireEvent.click(await screen.findByRole("option", { name: "Not indexed" }));
    fillDraft(container);
    fireEvent.click(screen.getByRole("button", { name: "Upload" }));
    await waitFor(() => expect(sent.form()).not.toBeNull());
    const keys = [...sent.form()!.keys()];
    expect(sent.form()!.get("index")).toBe("none");
    expect(keys.indexOf("index")).toBeLessThan(keys.indexOf("file"));
  });
});
